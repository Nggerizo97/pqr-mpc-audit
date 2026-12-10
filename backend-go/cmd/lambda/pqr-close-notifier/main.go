// Lambda pqr-close-notifier: invoked asynchronously after a human approves a
// case. It is the only function whose role may kms:Decrypt the PII key, and it
// decrypts remitter/specialist emails only to hand them to Amazon SES.
package main

import (
	"context"
	"log"
	"time"

	"github.com/aws/aws-lambda-go/lambda"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/bootstrap"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/privacy"
)

func main() {
	privacy.InstallLogRedaction() // CloudWatch never receives emails, IDs, phones or account numbers
	d, _, err := bootstrap.Build(context.Background(), bootstrap.Options{})
	if err != nil {
		log.Fatal(err)
	}
	// Operational metadata only: ids, status, counts, duration. Error texts are
	// masked by the redacting logger (SES errors can quote the recipient).
	lambda.Start(func(ctx context.Context, ev bootstrap.WorkerEvent) error {
		start := time.Now()
		if ev.Kind != "" { // receipt, clarification request, withdrawal notice or objection alert
			err := d.SendCaseNotice(ctx, ev.TenantID, ev.CaseID, ev.Kind)
			log.Printf("close-notifier: tenant_id=%s case_id=%s notice=%s duration_ms=%d err=%v", ev.TenantID, ev.CaseID, ev.Kind, time.Since(start).Milliseconds(), err)
			return err
		}
		res, err := d.SendCloseNotifications(ctx, ev.TenantID, ev.CaseID)
		log.Printf("close-notifier: tenant_id=%s case_id=%s status=%s emails=%d errors=%q duration_ms=%d", ev.TenantID, ev.CaseID, res.Status, len(res.Emails), res.Errors, time.Since(start).Milliseconds())
		return err
	})
}
