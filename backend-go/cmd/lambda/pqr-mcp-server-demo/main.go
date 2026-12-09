// Lambda pqr-mcp-server-demo: reference MCP server (JSON-RPC 2.0 over HTTP).
package main

import (
	"net/http"
	"os"
	"time"

	"github.com/aws/aws-lambda-go/lambda"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/httpapi"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/lambdaadapter"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/mcp"
)

func main() {
	mux := http.NewServeMux()
	latency, _ := time.ParseDuration(os.Getenv("MCP_DEMO_LATENCY")) // e.g. "60ms"; empty = none
	srv := &mcp.Server{SharedToken: os.Getenv("MCP_SHARED_TOKEN"), SimulatedLatency: latency}
	httpapi.RegisterMCP(mux, srv)
	mux.Handle("POST /", srv) // Function URL root also serves MCP
	lambda.Start(lambdaadapter.Handle(mux))
}
