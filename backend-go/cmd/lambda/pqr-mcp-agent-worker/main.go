// Lambda pqr-mcp-agent-worker: invoked asynchronously by the ingest webhook.
package main

import (
	"context"
	"log"
	"time"

	"github.com/aws/aws-lambda-go/lambda"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/bootstrap"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/privacy"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/service"
)

func main() {
	privacy.InstallLogRedaction() // CloudWatch never receives emails, IDs, phones or account numbers
	d, _, err := bootstrap.Build(context.Background(), bootstrap.Options{})
	if err != nil {
		log.Fatal(err)
	}
	w := &service.Worker{Deps: d}
	lambda.Start(func(ctx context.Context, ev bootstrap.WorkerEvent) error {
		start := time.Now()
		task, run := "classify", w.Process
		if ev.Kind == bootstrap.WorkerObjectionAudit {
			task, run = "objection-audit", w.AuditObjection
		}
		err := run(ctx, ev.TenantID, ev.CaseID)
		log.Printf("worker: tenant_id=%s case_id=%s task=%s duration_ms=%d err=%v", ev.TenantID, ev.CaseID, task, time.Since(start).Milliseconds(), err)
		return err
	})
}
