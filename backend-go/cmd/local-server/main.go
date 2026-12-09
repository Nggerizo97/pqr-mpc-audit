// Command local-server exposes every Go Lambda as an HTTP route on one port so
// the full Next.js + Go flow can be exercised offline (USE_LOCAL_MOCKS=true).
//
//	POST /v1/pqr/ingest              pqr-ingest-webhook   (X-API-Key)
//	POST /v1/mcp/demo                pqr-mcp-server-demo  (JSON-RPC 2.0)
//	POST /v1/pqr/{id}/approve        pqr-close-notifier   (session token)
//	POST /v1/billing/webhook/simulate billing-webhook-sim (HMAC signature)
//	POST /v1/billing/checkout        billing-webhook-sim  (session token)
//	     /v1/console/*               dashboard API        (session token, local only)
//	POST /v1/dev/login|signup        local auth stand-in for Cognito
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/auth"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/bootstrap"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/httpapi"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/mcp"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/repository"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/service"
)

const demoTenantID = "demo-tenant-0001"

func devSecret(dataDir string) []byte {
	if s := os.Getenv("LOCAL_DEV_SESSION_SECRET"); s != "" {
		return []byte(s)
	}
	p := filepath.Join(dataDir, ".dev-session-secret")
	if b, err := os.ReadFile(p); err == nil && len(b) >= 32 {
		return b
	}
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	s := []byte(hex.EncodeToString(b))
	_ = os.MkdirAll(dataDir, 0o755)
	_ = os.WriteFile(p, s, 0o600)
	return s
}

func main() {
	ctx := context.Background()
	if p := bootstrap.LoadDotEnv(".env.local", "../.env.local"); p != "" {
		log.Printf("loaded %s", p)
	}
	port := bootstrap.Env("PORT", "8080")
	dataDir := bootstrap.Env("LOCAL_DATA_DIR", "local-data")
	if os.Getenv("MCP_DEMO_URL") == "" {
		os.Setenv("MCP_DEMO_URL", "http://localhost:"+port+"/v1/mcp/demo")
	}
	if os.Getenv("MCP_SHARED_TOKEN") == "" {
		os.Setenv("MCP_SHARED_TOKEN", "local-mcp-token")
	}
	if os.Getenv("BILLING_WEBHOOK_SECRET") == "" {
		os.Setenv("BILLING_WEBHOOK_SECRET", "local_dev_webhook_secret_change_me")
		log.Printf("WARNING: BILLING_WEBHOOK_SECRET not set; using the local development default")
	}

	d, err := bootstrap.Build(ctx, bootstrap.Options{Local: true, DataDir: dataDir})
	if err != nil {
		log.Fatal(err)
	}
	d.Dispatcher = service.GoroutineDispatcher{Worker: &service.Worker{Deps: d}}

	// Seed the 1-click judge demo tenant with a known local-only key.
	key := bootstrap.Env("LOCAL_DEMO_API_KEY", "sk_test_localdemo00000000000000000000")
	if _, err := d.Store.GetTenant(ctx, demoTenantID); errors.Is(err, repository.ErrNotFound) {
		if _, err := d.ProvisionTenant(ctx, demoTenantID, "Inmobiliaria Demo Andina S.A.S.", "901.234.567-8", "especialistas@demo.pqr-mcp-audit.dev", key); err != nil {
			log.Fatalf("seed demo tenant: %v", err)
		}
		log.Printf("seeded demo tenant %s (5 trial credits, API key %s…)", demoTenantID, key[:16])
	}

	tokens := auth.DevTokens{Secret: devSecret(dataDir)}
	mux := http.NewServeMux()
	httpapi.RegisterIngest(mux, d)
	latency, _ := time.ParseDuration(bootstrap.Env("MCP_DEMO_LATENCY", "60ms"))
	httpapi.RegisterMCP(mux, &mcp.Server{SharedToken: os.Getenv("MCP_SHARED_TOKEN"), SimulatedLatency: latency})
	httpapi.RegisterApprove(mux, d, tokens)
	httpapi.RegisterBilling(mux, d, tokens)
	httpapi.RegisterConsole(mux, d, tokens)
	httpapi.RegisterDevAuth(mux, d, tokens, demoTenantID, key)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"mode":"local","analyzer":"` + d.Analyzer.Name() + `"}`))
	})

	origins := strings.Split(bootstrap.Env("ALLOWED_ORIGINS", "http://localhost:3000"), ",")
	srv := &http.Server{
		Addr:              bootstrap.Env("LISTEN_ADDR", "127.0.0.1") + ":" + port,
		Handler:           httpapi.Logging(httpapi.CORS(origins, mux)),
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
