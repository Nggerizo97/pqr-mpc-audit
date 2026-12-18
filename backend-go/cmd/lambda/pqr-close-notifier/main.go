// Lambda pqr-close-notifier: invoked asynchronously after a human approves a
// case. It is the only function whose role may kms:Decrypt the PII key, and it
// decrypts remitter/specialist emails only to hand them to Amazon SES. It also
// receives SES bounce and complaint events (EventBridge) and records them on the case.
package main

import (
	"context"
	"encoding/json"
	"log"
	"time"

	"github.com/aws/aws-lambda-go/lambda"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/bootstrap"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/notify"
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
	lambda.Start(func(ctx context.Context, raw json.RawMessage) (any, error) {
		var probe struct {
			Source  string            `json:"source"`
			Records []json.RawMessage `json:"Records"`
		}
		if json.Unmarshal(raw, &probe) == nil && (probe.Source == "aws.ses" || len(probe.Records) > 0) {
			feedback, err := notify.ParseFeedback(raw)
			if err != nil {
				log.Printf("close-notifier: ses-feedback ignored: %v", err) // not retried: the event will not become valid
				return nil, nil
			}
			for _, f := range feedback {
				if err := d.RecordDeliveryFeedback(ctx, f); err != nil {
					return nil, err // transient storage error: the async invoke retries
				}
			}
			return nil, nil
		}
		var ev bootstrap.WorkerEvent
		if err := json.Unmarshal(raw, &ev); err != nil {
			log.Printf("close-notifier: unreadable event: %v", err)
			return nil, nil
		}
		start := time.Now()
		if ev.Kind == bootstrap.WorkerRevealContact {
			res, err := d.DecryptCaseContact(ctx, ev.TenantID, ev.CaseID, ev.AdminOverride)
			log.Printf("close-notifier: tenant_id=%s case_id=%s op=reveal_contact duration_ms=%d ok=%t", ev.TenantID, ev.CaseID, time.Since(start).Milliseconds(), err == nil)
			return res, err
		}
		if ev.Kind != "" { // receipt, clarification request, withdrawal notice or objection alert
			err := d.SendCaseNotice(ctx, ev.TenantID, ev.CaseID, ev.Kind)
			log.Printf("close-notifier: tenant_id=%s case_id=%s notice=%s duration_ms=%d err=%v", ev.TenantID, ev.CaseID, ev.Kind, time.Since(start).Milliseconds(), err)
			return nil, err
		}
		res, err := d.SendCloseNotifications(ctx, ev.TenantID, ev.CaseID)
		log.Printf("close-notifier: tenant_id=%s case_id=%s status=%s emails=%d errors=%q duration_ms=%d", ev.TenantID, ev.CaseID, res.Status, len(res.Emails), res.Errors, time.Since(start).Milliseconds())
		return nil, err
	})
}
