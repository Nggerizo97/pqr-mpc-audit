// Command local-server exposes every Go Lambda as an HTTP route on one port so
// the full Next.js + Go flow can be exercised offline (USE_LOCAL_MOCKS=true).
//
//	POST /v1/pqr/ingest               pqr-ingest-webhook   (X-API-Key)
//	POST /v1/mcp/demo                 pqr-mcp-server-demo  (JSON-RPC 2.0)
//	POST /v1/billing/webhook/simulate billing-webhook-sim  (HMAC signature)
//	     /v1/auth/*, /v1/console/*,   console-api          (session token, RBAC)
//	POST /v1/pqr/{id}/approve         console-api → pqr-close-notifier
//	POST /v1/pqr/upload-url           console-api (presigned inbox PUT)
//	PUT  /v1/pqr/upload/{token}       S3 presigned-PUT emulation → pqr-doc-extractor
//	POST /v1/internal/ingest          pqr-doc-extractor → pqr-ingest-webhook (HMAC)
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/blob"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/bootstrap"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/httpapi"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/ingest"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/mcp"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/privacy"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/service"
)

func main() {
	privacy.InstallLogRedaction() // CloudWatch never receives emails, IDs, phones or account numbers
	ctx := context.Background()
	if p := bootstrap.LoadDotEnv(".env.local", "../.env.local"); p != "" {
		log.Printf("loaded %s", p)
	}
	port := bootstrap.Env("PORT", "8080")
	dataDir := bootstrap.Env("LOCAL_DATA_DIR", "local-data")
	if os.Getenv("MCP_DEMO_URL") == "" {
		os.Setenv("MCP_DEMO_URL", "http://localhost:"+port+"/v1/mcp/demo")
	}
	if os.Getenv("PUBLIC_INGEST_URL") == "" { // one server locally: ingest shares the console's host
		os.Setenv("PUBLIC_INGEST_URL", bootstrap.Env("PUBLIC_API_BASE_URL", "http://localhost:"+port)+"/v1/pqr/ingest")
	}
	if os.Getenv("MCP_SHARED_TOKEN") == "" {
		os.Setenv("MCP_SHARED_TOKEN", "local-mcp-token")
	}

	d, x, err := bootstrap.Build(ctx, bootstrap.Options{Local: true, DataDir: dataDir})
	if err != nil {
		log.Fatal(err)
	}
	d.Dispatcher = service.GoroutineDispatcher{Worker: &service.Worker{Deps: d}}
	if d.Config.SandboxEnabled {
		if _, e := d.EnsureSandbox(ctx, domain.RoleAdmin); e != nil {
			log.Fatalf("seed sandbox: %v", e)
		}
		log.Printf("sandbox workspace ready (%s / %s)", service.SandboxAdminEmail, service.SandboxSpecialistEmail)
	}

	mux := http.NewServeMux()
	httpapi.RegisterIngest(mux, d)
	httpapi.RegisterInternalIngest(mux, d, x.InternalSecret)
	latency, _ := time.ParseDuration(bootstrap.Env("MCP_DEMO_LATENCY", "60ms"))
	httpapi.RegisterMCP(mux, &mcp.Server{SharedToken: os.Getenv("MCP_SHARED_TOKEN"), SimulatedLatency: latency})
	httpapi.RegisterAuth(mux, d, x.Auth, httpapi.LocalIssuer{Tokens: *x.SessionTokens})
	httpapi.RegisterApprove(mux, d, x.Auth)
	httpapi.RegisterBilling(mux, d, x.Auth)
	httpapi.RegisterConsole(mux, d, x.Auth)
	httpapi.RegisterPublic(mux, d)
	httpapi.RegisterLifecycle(mux, d, x.Auth)

	// Document inbox: the same pqr-doc-extractor pipeline the S3 event runs in
	// AWS, fed by local "presigned" PUTs and POST /v1/pqr/upload. OCR for
	// scanned PDFs needs Bedrock, so it is unavailable locally.
	localBlobs := x.Objects.(blob.Local)
	if n := localBlobs.ExpireInbox(24 * time.Hour); n > 0 {
		log.Printf("expired %d inbox uploads older than 1 day", n)
	}
	pipeline := &ingest.Pipeline{Objects: x.Objects, Extractor: ingest.NewExtractor(nil),
		Forwarder: ingest.HandlerForwarder{Handler: mux, Secret: x.InternalSecret}}
	presigner := &blob.LocalPresigner{BaseURL: bootstrap.Env("PUBLIC_API_BASE_URL", "http://localhost:"+port), Secret: []byte(x.InternalSecret)}
	httpapi.RegisterUploads(mux, d, x.Auth, httpapi.UploadDeps{
		Objects: x.Objects, Presigner: presigner, LocalPresigner: presigner,
		Trigger: func(key string, size int64) {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
				defer cancel()
				if _, err := pipeline.Handle(ctx, ingest.S3EventFor("local-inbox", key, size)); err != nil {
					log.Printf("doc-extractor: %v", err)
				}
			}()
		},
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"mode":"local","analyzer":"` + d.Analyzer.Name() + `"}`))
	})

	origins := strings.Split(bootstrap.Env("ALLOWED_ORIGINS", "http://localhost:3000"), ",")
	srv := &http.Server{
		Addr:              bootstrap.Env("LISTEN_ADDR", "127.0.0.1") + ":" + port,
		Handler:           httpapi.Logging(httpapi.CORS(origins, httpapi.TenantStatusGuard(d, x.Auth, mux))),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
	}
	go func() {
		log.Printf("pqr-mcp-audit local server on http://%s (CORS: %v)", srv.Addr, origins)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	shutdownCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
}
