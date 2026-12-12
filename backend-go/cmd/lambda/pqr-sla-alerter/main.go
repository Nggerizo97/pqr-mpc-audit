// Lambda pqr-sla-alerter: runs on an EventBridge schedule (business-day
// mornings, Bogotá) and claims the SLA reminders that are due. It never
// decrypts anything and cannot send email: pqr-close-notifier, the only PII
// reader, emails the department inbox.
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
	privacy.InstallLogRedaction()
	d, _, err := bootstrap.Build(context.Background(), bootstrap.Options{})
	if err != nil {
		log.Fatal(err)
	}
	lambda.Start(func(ctx context.Context) error {
		start := time.Now()
		r, err := d.RunSlaAlerts(ctx)
		log.Printf("sla-alerter: scanned=%d due=%d claimed=%d already_sent=%d errors=%d holiday=%t duration_ms=%d err=%v",
			r.Scanned, r.Due, r.Claimed, r.AlreadySent, r.Errors, r.SkippedHoliday, time.Since(start).Milliseconds(), err)
		return err
	})
}
