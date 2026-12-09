// Lambda pqr-close-notifier: invoked asynchronously after a human approves a
// case. It is the only function whose role may kms:Decrypt the PII key, and it
// decrypts remitter/specialist emails only to hand them to Amazon SES.
package main

import (
	"context"
	"log"

	"github.com/aws/aws-lambda-go/lambda"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/bootstrap"
)

func main() {
	d, _, err := bootstrap.Build(context.Background(), bootstrap.Options{})
	if err != nil {
		log.Fatal(err)
	}
	lambda.Start(func(ctx context.Context, ev bootstrap.WorkerEvent) error {
		res, err := d.SendCloseNotifications(ctx, ev.TenantID, ev.CaseID)
		log.Printf("close-notifier: case=%s status=%s emails=%d errors=%v", ev.CaseID, res.Status, len(res.Emails), res.Errors)
		return err
	})
}
