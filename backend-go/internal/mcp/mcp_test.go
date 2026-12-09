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
