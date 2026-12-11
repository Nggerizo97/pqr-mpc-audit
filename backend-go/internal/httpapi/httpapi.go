// Package httpapi exposes the services over HTTP. The same handlers run behind
// Lambda Function URLs (via lambdaadapter) and in the local multiplexer.
package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/auth"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/security"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/service"
)

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, e *service.APIError) {
	writeJSON(w, e.Status, map[string]any{"error": e})
}

func bad(status int, code, msg string) *service.APIError {
	return &service.APIError{Status: status, Code: code, Message: msg}
}

// readBody reads at most limit bytes, returning 413 when exceeded.
func readBody(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, *service.APIError) {
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	var mbe *http.MaxBytesError
	if errors.As(err, &mbe) {
		return nil, bad(http.StatusRequestEntityTooLarge, "payload_too_large", "request body exceeds 5 MB")
	}
	if err != nil {
		return nil, bad(400, "bad_request", "could not read body")
	}
	return b, nil
}

func decodeJSON(w http.ResponseWriter, r *http.Request, limit int64, v any) *service.APIError {
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(strings.ToLower(ct), "application/json") {
		return bad(http.StatusUnsupportedMediaType, "unsupported_media_type", "Content-Type must be application/json")
	}
	b, e := readBody(w, r, limit)
	if e != nil {
		return e
	}
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return bad(400, "bad_request", "invalid JSON body: "+err.Error())
	}
	if dec.More() || dec.Decode(&struct{}{}) != io.EOF {
		return bad(400, "bad_request", "invalid JSON body: unexpected trailing data")
	}
	return nil
}

// CORS allows browser calls only from the configured origins. Used by the local
// server; in AWS the Function URL CORS config does this (see SecurityHeaders).
func CORS(allowed []string, next http.Handler) http.Handler {
	set := map[string]bool{}
	for _, o := range allowed {
		if o = strings.TrimSpace(o); o != "" {
			set[o] = true
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if o := r.Header.Get("Origin"); o != "" && set[o] {
			h := w.Header()
			h.Set("Access-Control-Allow-Origin", o)
			h.Set("Vary", "Origin")
			h.Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-API-Key")
			h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
			h.Set("Access-Control-Allow-Credentials", "false")
			h.Set("Access-Control-Max-Age", "600")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		SecurityHeaders(next).ServeHTTP(w, r)
	})
}

// SecurityHeaders sets the response hardening headers without any CORS
// headers. Lambdas behind a Function URL use this alone: the Function URL's
// CORS config answers preflights and adds Access-Control-Allow-Origin itself,
// and a second copy from here makes browsers reject every response.
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		next.ServeHTTP(w, r)
	})
}

// Logging logs one line per request with operational metadata only: method,
// route path (ids and radicados, never the query string, which may carry a
// lookup PIN or follow-up token), HTTP status and duration. Bodies and headers
// are never logged.
func Logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rw := &statusWriter{ResponseWriter: w, status: 200}
		next.ServeHTTP(rw, r)
		log.Printf("http: method=%s path=%s status=%d duration_ms=%d", r.Method, r.URL.Path, rw.status, time.Since(start).Milliseconds())
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (s *statusWriter) WriteHeader(c int) { s.status = c; s.ResponseWriter.WriteHeader(c) }

// RegisterIngest mounts POST /v1/pqr/ingest (pqr-ingest-webhook).
func RegisterIngest(mux *http.ServeMux, d *service.Deps) {
	mux.HandleFunc("POST /v1/pqr/ingest", func(w http.ResponseWriter, r *http.Request) {
		var req domain.IngestRequest
		if e := decodeJSON(w, r, security.MaxPayloadBytes, &req); e != nil {
			writeErr(w, e)
			return
		}
		res, e := d.Ingest(r.Context(), r.Header.Get("X-API-Key"), req)
		if e != nil {
			if e.Status == http.StatusUnprocessableEntity {
				writeJSON(w, e.Status, map[string]any{"error": e, "result": res})
				return
			}
			writeErr(w, e)
			return
		}
		writeJSON(w, http.StatusAccepted, res)
	})
}

// RegisterMCP mounts the reference MCP server (pqr-mcp-server-demo).
func RegisterMCP(mux *http.ServeMux, s http.Handler) {
	mux.Handle("POST /v1/mcp/demo", s)
}

// RegisterBillingWebhook mounts only the HMAC-authenticated payment webhook
// (used by billing-webhook-sim Lambda, which does not expose console routes).
func RegisterBillingWebhook(mux *http.ServeMux, d *service.Deps) {
	mux.HandleFunc("POST /v1/billing/webhook/simulate", func(w http.ResponseWriter, r *http.Request) {
		body, e := readBody(w, r, 64<<10)
		if e != nil {
			writeErr(w, e)
			return
		}
		res, e := d.HandlePaymentWebhook(r.Context(), body, r.Header.Get(service.SignatureHeader))
		if e != nil {
			writeErr(w, e)
			return
		}
		writeJSON(w, 200, res)
	})
}

// RegisterBilling mounts the payment webhook and the authenticated checkout simulator.
func RegisterBilling(mux *http.ServeMux, d *service.Deps, a auth.Authenticator) {
	RegisterBillingWebhook(mux, d)
	mux.HandleFunc("GET /v1/billing/packs", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"packs": service.Packs})
	})
	mux.HandleFunc("POST /v1/billing/checkout", withAdmin(a, func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var in struct {
			Pack string `json:"pack"`
		}
		if e := decodeJSON(w, r, 4<<10, &in); e != nil {
			writeErr(w, e)
			return
		}
		res, e := d.SimulateCheckout(r.Context(), p, in.Pack, clientSource(r, "console"))
		if e != nil {
			writeErr(w, e)
			return
		}
		writeJSON(w, 200, res)
	}))
}

// RegisterApprove mounts POST /v1/pqr/{id}/approve (pqr-close-notifier).
func RegisterApprove(mux *http.ServeMux, d *service.Deps, a auth.Authenticator) {
	mux.HandleFunc("POST /v1/pqr/{id}/approve", withAuth(a, func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var in struct {
			FinalResponse string `json:"finalResponse"`
		}
		if e := decodeJSON(w, r, 64<<10, &in); e != nil {
			writeErr(w, e)
			return
		}
		res, e := d.ApproveAndClose(r.Context(), p, r.PathValue("id"), in.FinalResponse, clientSource(r, "console"))
		if e != nil {
			writeErr(w, e)
			return
		}
		// The masked view only: never ciphertext or internal fields.
		writeJSON(w, 200, map[string]any{"case": caseView(res.Case), "notification": res.Notification})
	}))
}

type authedHandler func(http.ResponseWriter, *http.Request, auth.Principal)

func withAuth(a auth.Authenticator, h authedHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if a == nil {
			writeErr(w, bad(http.StatusUnauthorized, "unauthenticated", "authentication required"))
			return
		}
		p, err := a.Authenticate(r)
		if err != nil {
			writeErr(w, bad(http.StatusUnauthorized, "unauthenticated", "valid session token required"))
			return
		}
		h(w, r, p)
	}
}

// withAdmin restricts a route to the ADMIN role (403 for specialists).
func withAdmin(a auth.Authenticator, h authedHandler) http.HandlerFunc {
	return withAuth(a, func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		if !p.IsAdmin() {
			writeErr(w, bad(http.StatusForbidden, "forbidden", "This section is available to workspace administrators only."))
			return
		}
		h(w, r, p)
	})
}
