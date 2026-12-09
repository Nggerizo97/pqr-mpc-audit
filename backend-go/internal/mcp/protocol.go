// Package mcp implements a minimal Model Context Protocol transport (JSON-RPC
// 2.0 over HTTP POST): a reference tool server for real-estate / HOA operators
// and a concurrent client used by the investigation worker.
package mcp

import "encoding/json"

// ProtocolVersion advertised in initialize.
const ProtocolVersion = "2025-06-18"

// Tool names exposed by the reference server.
const (
	ToolEstadoCartera   = "consultar_estado_cartera"
	ToolGarantia        = "verificar_garantia_inmueble"
	ToolAjusteTarifa    = "calcular_ajuste_tarifa"
	ToolDiasHabiles     = "calcular_dias_habiles_co"
	TenantBindingHeader = "X-Tenant-Id"
)

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// ToolDef is an entry of tools/list.
type ToolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	Annotations map[string]any `json:"annotations,omitempty"`
}

// CallParams is the params object of tools/call.
type CallParams struct {
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments"`
}

// Content is one content block of a tool result.
type Content struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// CallResult is the result of tools/call.
type CallResult struct {
	Content           []Content       `json:"content"`
	StructuredContent json.RawMessage `json:"structuredContent,omitempty"`
	IsError           bool            `json:"isError"`
}
