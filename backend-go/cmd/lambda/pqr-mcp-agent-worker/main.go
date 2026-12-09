// Lambda pqr-mcp-agent-worker: invoked asynchronously by the ingest webhook.
package main

import (
	"context"
	"log"

	"github.com/aws/aws-lambda-go/lambda"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/bootstrap"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/service"
)

func main() {
	d, _, err := bootstrap.Build(context.Background(), bootstrap.Options{})
	if err != nil {
		log.Fatal(err)
	}
	w := &service.Worker{Deps: d}
	lambda.Start(func(ctx context.Context, ev bootstrap.WorkerEvent) error {
		return w.Process(ctx, ev.TenantID, ev.CaseID)
	})
}
