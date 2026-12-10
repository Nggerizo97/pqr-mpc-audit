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
		if ev.Kind == bootstrap.WorkerObjectionAudit {
			err := w.AuditObjection(ctx, ev.TenantID, ev.CaseID)
			log.Printf("worker: case=%s objection-audit err=%v", ev.CaseID, err)
			return err
		}
		return w.Process(ctx, ev.TenantID, ev.CaseID)
	})
}
