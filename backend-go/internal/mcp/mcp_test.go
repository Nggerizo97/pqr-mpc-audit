package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func newTestServer(t *testing.T) (*httptest.Server, *Client) {
	t.Helper()
	srv := httptest.NewServer(&Server{SharedToken: "tok", Now: func() time.Time {
		return time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	}})
	t.Cleanup(srv.Close)
	return srv, &Client{Endpoint: srv.URL, Token: "tok", TenantID: "tenant-a"}
}

func TestListAndCallTools(t *testing.T) {
	_, c := newTestServer(t)
	ctx := context.Background()
	tools, err := c.ListTools(ctx)
	if err != nil || len(tools) != 4 {
		t.Fatalf("tools=%v err=%v", tools, err)
	}
	res := c.CallTool(ctx, Call{Tool: ToolEstadoCartera, Args: map[string]any{"customerId": "APT-1204"}})
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	var out map[string]any
	_ = json.Unmarshal(res.Output, &out)
	if dup, _ := out["cobrosDuplicados"].([]any); len(dup) != 1 {
		t.Fatalf("demo customer should have a duplicate charge: %s", res.Output)
	}
	res = c.CallTool(ctx, Call{Tool: ToolDiasHabiles, Args: map[string]any{"fechaRadicacion": "2026-12-09T10:00:00-05:00", "diasHabiles": 15}})
	if res.Err != nil || !strings.Contains(string(res.Output), "2026-12-31T23:59:59-05:00") || !strings.Contains(string(res.Output), "Navidad") {
		t.Fatalf("dias habiles: %s %v", res.Output, res.Err)
	}
}

func TestTenantIsInjectedNotTrusted(t *testing.T) {
	_, c := newTestServer(t)
	// A tenantId smuggled in the args (e.g. from LLM output) is overwritten.
	res := c.CallTool(context.Background(), Call{Tool: ToolEstadoCartera, Args: map[string]any{"customerId": "APT-1", "tenantId": "tenant-b"}})
	if res.Err != nil || !strings.Contains(string(res.Input), `"tenantId":"tenant-a"`) {
		t.Fatalf("input=%s err=%v", res.Input, res.Err)
	}
}

func TestServerRejectsBadTokenAndBindingMismatch(t *testing.T) {
	srv, _ := newTestServer(t)
	bad := &Client{Endpoint: srv.URL, Token: "wrong", TenantID: "tenant-a"}
	if r := bad.CallTool(context.Background(), Call{Tool: ToolEstadoCartera, Args: map[string]any{"customerId": "x"}}); r.Err == nil {
		t.Fatal("expected 401")
	}
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"consultar_estado_cartera","arguments":{"tenantId":"tenant-b","customerId":"x"}}}`
	req, _ := http.NewRequest(http.MethodPost, srv.URL, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer tok")
	req.Header.Set(TenantBindingHeader, "tenant-a")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var r struct {
		Result CallResult `json:"result"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&r)
	if !r.Result.IsError {
		t.Fatal("binding mismatch must be a tool error")
	}
}

func TestCallConcurrentRunsInParallelAndKeepsOrder(t *testing.T) {
	var inflight, peak atomic.Int64
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := inflight.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
		inflight.Add(-1)
		(&Server{}).ServeHTTP(w, r)
	}))
	defer slow.Close()
	c := &Client{Endpoint: slow.URL, TenantID: "t"}
	start := time.Now()
	res := c.CallConcurrent(context.Background(), []Call{
		{ToolEstadoCartera, map[string]any{"customerId": "a"}},
		{ToolGarantia, map[string]any{"customerId": "a", "componente": "IMPERMEABILIZACION"}},
		{ToolDiasHabiles, map[string]any{"fechaRadicacion": "2026-12-09T10:00:00Z", "diasHabiles": 15}},
		{"herramienta_inexistente", map[string]any{}},
	})
	if el := time.Since(start); el > 350*time.Millisecond {
		t.Fatalf("calls were not concurrent: %s", el)
	}
	if peak.Load() < 2 {
		t.Fatalf("peak concurrency %d", peak.Load())
	}
	if res[0].Tool != ToolEstadoCartera || res[2].Tool != ToolDiasHabiles || res[0].Err != nil || res[3].Err == nil {
		t.Fatalf("unexpected results: %+v", res)
	}
}

func TestMCPBearerPrefixAndColombianSLAEdgeCases(t *testing.T) {
	srv, c := newTestServer(t)
	// Raw token without "Bearer " prefix must be rejected.
	req, _ := http.NewRequest(http.MethodPost, srv.URL, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	req.Header.Set("Authorization", "tok")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("raw token without Bearer prefix got %d, want 401", resp.StatusCode)
	}

	ctx := context.Background()
	// Ley 1755 art. 14 núm. 1: PETICION_DOCUMENTOS => 10 business days.
	rDocs := c.CallTool(ctx, Call{Tool: ToolDiasHabiles, Args: map[string]any{
		"fechaRadicacion": "2026-12-09T23:30:00-05:00",
		"tipoPeticion":    "PETICION_DOCUMENTOS",
	}})
	if rDocs.Err != nil {
		t.Fatalf("PETICION_DOCUMENTOS: %v", rDocs.Err)
	}
	var outDocs map[string]any
	_ = json.Unmarshal(rDocs.Output, &outDocs)
	if int(outDocs["diasHabiles"].(float64)) != 10 || !strings.HasPrefix(outDocs["fechaVencimiento"].(string), "2026-12-23") || int(outDocs["diasCalendario"].(float64)) != 14 {
		t.Fatalf("unexpected PETICION_DOCUMENTOS result: %s", rDocs.Output)
	}

	// Ley 1755 art. 14 núm. 2: CONSULTA => 30 business days.
	rCons := c.CallTool(ctx, Call{Tool: ToolDiasHabiles, Args: map[string]any{
		"fechaRadicacion": "2026-12-09T10:00:00-05:00",
		"tipoPeticion":    "CONSULTA",
	}})
	if rCons.Err != nil || !strings.Contains(string(rCons.Output), `"diasHabiles":30`) {
		t.Fatalf("unexpected CONSULTA result: %s %v", rCons.Output, rCons.Err)
	}

	// Filing on a holiday (8 Dec 2026, Inmaculada Concepción) starts counting on the next business day (9 Dec).
	rHol := c.CallTool(ctx, Call{Tool: ToolDiasHabiles, Args: map[string]any{
		"fechaRadicacion": "2026-12-08T11:00:00-05:00",
		"diasHabiles":     1,
	}})
	if rHol.Err != nil {
		t.Fatalf("holiday filing: %v", rHol.Err)
	}
	var outHol map[string]any
	_ = json.Unmarshal(rHol.Output, &outHol)
	if outHol["radicadoEnDiaHabil"] != false || outHol["primerDiaHabilConteo"] != "2026-12-09" || !strings.Contains(string(rHol.Output), "Inmaculada Concepción") {
		t.Fatalf("holiday filing metadata wrong: %s", rHol.Output)
	}
}

func TestStatutoryTermOverridesExplicitDays(t *testing.T) {
	_, c := newTestServer(t)
	for _, tc := range []struct {
		tipo string
		days int
	}{
		{"CONSULTA", 30}, {"DOCUMENTOS", 10}, {"PETICION_DOCUMENTOS", 10},
		{"PETICION", 15}, {"RECLAMO", 15}, {"QUEJA", 15}, {"RECURSO", 15},
	} {
		t.Run(tc.tipo, func(t *testing.T) {
			r := c.CallTool(context.Background(), Call{Tool: ToolDiasHabiles, Args: map[string]any{
				"fechaRadicacion": "2026-12-09T10:00:00-05:00",
				"tipoPeticion":    tc.tipo,
				"diasHabiles":     15,
			}})
			if r.Err != nil {
				t.Fatal(r.Err)
			}
			var out struct {
				Days int    `json:"diasHabiles"`
				Due  string `json:"fechaVencimiento"`
			}
			if err := json.Unmarshal(r.Output, &out); err != nil || out.Days != tc.days {
				t.Fatalf("output=%s err=%v, want %d days", r.Output, err, tc.days)
			}
			if tc.tipo == "CONSULTA" && out.Due != "2027-01-25T23:59:59-05:00" {
				t.Fatalf("CONSULTA deadline=%s, want 2027-01-25", out.Due)
			}
		})
	}
	r := c.CallTool(context.Background(), Call{Tool: ToolDiasHabiles, Args: map[string]any{
		"fechaRadicacion": "2026-12-09T10:00:00-05:00", "tipoPeticion": "INVALIDO",
	}})
	if r.Err == nil {
		t.Fatal("invalid procedure must return an error")
	}
}

func TestRetriesThrottledMCPCalls(t *testing.T) {
	var attempts atomic.Int64
	demo := &Server{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if attempts.Add(1) <= 2 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		demo.ServeHTTP(w, r)
	}))
	defer srv.Close()
	c := &Client{Endpoint: srv.URL, TenantID: "tenant-a"}
	res := c.CallTool(context.Background(), Call{Tool: ToolEstadoCartera, Args: map[string]any{"customerId": "APT-146"}})
	if res.Err != nil || attempts.Load() != 3 || !strings.Contains(string(res.Output), `"customerId":"APT-146"`) {
		t.Fatalf("attempts=%d output=%s err=%v", attempts.Load(), res.Output, res.Err)
	}
}

func TestMCPRetryRespectsCancellation(t *testing.T) {
	var attempts atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	c := &Client{Endpoint: srv.URL, TenantID: "tenant-a"}
	res := c.CallTool(ctx, Call{Tool: ToolDiasHabiles})
	if res.Err == nil || !strings.Contains(res.Err.Error(), "context deadline exceeded") || attempts.Load() != 1 {
		t.Fatalf("attempts=%d err=%v", attempts.Load(), res.Err)
	}

}

func TestMCPReportsPersistentThrottling(t *testing.T) {
	var attempts atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	c := &Client{Endpoint: srv.URL, TenantID: "tenant-a"}
	res := c.CallTool(context.Background(), Call{Tool: ToolDiasHabiles})
	if res.Err == nil || res.Err.Error() != "mcp http 429" || attempts.Load() != 6 {
		t.Fatalf("attempts=%d err=%v", attempts.Load(), res.Err)
	}
}
