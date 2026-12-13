package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"
)

// Client calls a tenant's MCP server. The tenant binding is fixed at
// construction from the authenticated API key record; any tenantId present in
// call arguments is overwritten, so untrusted LLM output can never redirect a
// tool call to another tenant.
type Client struct {
	Endpoint string
	Token    string
	TenantID string
	HTTP     *http.Client
	// MaxConcurrency bounds in-flight tool calls (default 4).
	MaxConcurrency int
	// CallTimeout bounds each tool call (default 8s).
	CallTimeout time.Duration
	nextID      atomic.Int64
}

// Call is one requested tool invocation.
type Call struct {
	Tool string
	Args map[string]any
}

// Result is the outcome of one Call.
type Result struct {
	Tool      string
	Input     json.RawMessage
	Output    json.RawMessage
	Err       error
	LatencyMs int64
	StartedAt time.Time
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 10 * time.Second}
}

func (c *Client) rpc(ctx context.Context, method string, params any, out any) error {
	id := c.nextID.Add(1)
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	var raw []byte
	hc := c.httpClient()
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Endpoint, bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		req.Header.Set(TenantBindingHeader, c.TenantID)
		if c.Token != "" {
			req.Header.Set("Authorization", "Bearer "+c.Token)
		}
		resp, err := hc.Do(req)
		if err != nil {
			return err
		}
		raw, err = io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if err != nil {
			return err
		}
		if resp.StatusCode == http.StatusTooManyRequests && attempt < 5 {
			delay := 100 * time.Millisecond * time.Duration(1<<attempt)
			delay += time.Duration(rand.Int63n(int64(delay)))
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
			continue
		}
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("mcp http %d", resp.StatusCode)
		}
		break
	}
	var r struct {
		Result json.RawMessage `json:"result"`
		Error  *rpcError       `json:"error"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return fmt.Errorf("mcp: bad response: %w", err)
	}
	if r.Error != nil {
		return fmt.Errorf("mcp error %d: %s", r.Error.Code, r.Error.Message)
	}
	return json.Unmarshal(r.Result, out)
}

// ListTools returns the server's tool catalogue.
func (c *Client) ListTools(ctx context.Context) ([]ToolDef, error) {
	var r struct {
		Tools []ToolDef `json:"tools"`
	}
	err := c.rpc(ctx, "tools/list", map[string]any{}, &r)
	return r.Tools, err
}

// CallTool invokes one tool with tenant binding enforced.
func (c *Client) CallTool(ctx context.Context, call Call) Result {
	args := map[string]any{}
	for k, v := range call.Args {
		args[k] = v
	}
	args["tenantId"] = c.TenantID // deterministic injection, never from the LLM
	in, _ := json.Marshal(args)
	res := Result{Tool: call.Tool, Input: in, StartedAt: time.Now().UTC()}

	timeout := c.CallTimeout
	if timeout == 0 {
		timeout = 8 * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var out CallResult
	err := c.rpc(cctx, "tools/call", CallParams{Name: call.Tool, Arguments: args}, &out)
	res.LatencyMs = time.Since(res.StartedAt).Milliseconds()
	switch {
	case err != nil:
		res.Err = err
	case out.IsError:
		msg := "tool error"
		if len(out.Content) > 0 {
			msg = out.Content[0].Text
		}
		res.Err = errors.New(msg)
	case len(out.StructuredContent) > 0:
		res.Output = out.StructuredContent
	case len(out.Content) > 0 && json.Valid([]byte(out.Content[0].Text)):
		res.Output = json.RawMessage(out.Content[0].Text)
	default:
		b, _ := json.Marshal(out.Content)
		res.Output = b
	}
	if res.Err != nil {
		res.Output, _ = json.Marshal(map[string]string{"error": res.Err.Error()})
	}
	return res
}

// CallConcurrent runs calls in parallel goroutines (bounded by MaxConcurrency)
// and returns results in the same order as calls. A failing tool does not
// cancel its siblings: each error is reported in its own Result.
func (c *Client) CallConcurrent(ctx context.Context, calls []Call) []Result {
	results := make([]Result, len(calls))
	g, gctx := errgroup.WithContext(ctx)
	limit := c.MaxConcurrency
	if limit <= 0 {
		limit = 4
	}
	g.SetLimit(limit)
	for i, call := range calls {
		i, call := i, call
		g.Go(func() error {
			results[i] = c.CallTool(gctx, call)
			return nil
		})
	}
	_ = g.Wait()
	return results
}
