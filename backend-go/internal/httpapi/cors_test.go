package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// Behind a Lambda Function URL, CORS headers come from the URL config; a second
// Access-Control-Allow-Origin from the handler makes browsers reject the response.
func TestSecurityHeadersAddsNoCORS(t *testing.T) {
	h := SecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	req := httptest.NewRequest("GET", "/v1/auth/config", nil)
	req.Header.Set("Origin", "https://pqr-mpc-audit.amplify.app")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if v := rec.Header().Values("Access-Control-Allow-Origin"); len(v) != 0 {
		t.Fatalf("SecurityHeaders must not set Access-Control-Allow-Origin, got %v", v)
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("missing X-Content-Type-Options")
	}
}

// The local server still needs CORS from the handler, exactly once.
func TestCORSSetsOriginOnce(t *testing.T) {
	h := CORS([]string{"http://localhost:3000"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	req := httptest.NewRequest("GET", "/v1/auth/config", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if v := rec.Header().Values("Access-Control-Allow-Origin"); len(v) != 1 || v[0] != "http://localhost:3000" {
		t.Fatalf("want one allowed origin, got %v", v)
	}
}
