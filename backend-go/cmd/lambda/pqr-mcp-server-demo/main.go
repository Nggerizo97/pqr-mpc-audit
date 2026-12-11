// Lambda pqr-mcp-server-demo: reference MCP server (JSON-RPC 2.0 over HTTP).
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/ssm"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/bootstrap"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/httpapi"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/lambdaadapter"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/mcp"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/privacy"
)

func main() {
	privacy.InstallLogRedaction() // CloudWatch never receives emails, IDs, phones or account numbers
	ctx := context.Background()
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		log.Fatal(err)
	}
	// MCP_SHARED_TOKEN is an Amplify secret(): the env var only holds a placeholder
	// until it is fetched from SSM. Without this the server compared tokens against
	// the placeholder and answered 401 to the worker.
	if err := bootstrap.ResolveAmplifySecrets(ctx, ssm.NewFromConfig(cfg)); err != nil {
		log.Fatal(err)
	}
	token := os.Getenv("MCP_SHARED_TOKEN")
	if token == "" {
		// An empty token would disable authentication on a public Function URL.
		log.Fatal("MCP_SHARED_TOKEN is not set; refusing to serve MCP without authentication")
	}
	mux := http.NewServeMux()
	latency, _ := time.ParseDuration(os.Getenv("MCP_DEMO_LATENCY")) // e.g. "60ms"; empty = none
	srv := &mcp.Server{SharedToken: token, SimulatedLatency: latency}
	httpapi.RegisterMCP(mux, srv)
	mux.Handle("POST /", srv) // Function URL root also serves MCP
	lambda.Start(lambdaadapter.Handle(httpapi.Logging(httpapi.SecurityHeaders(mux))))
}
