package httpapi

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/aws/smithy-go"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/notify"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/service"
)

func TestUnverifiedSenderIsRecordedOnceAndCanBeResent(t *testing.T) {
	e := newEnv(t)
	admin := e.signup("Conjunto SES", "900.333.444-1", "admin@ses.co")
	e.mail.fail = &smithy.GenericAPIError{Code: "MessageRejected", Message: "Email address is not verified. The following identities failed the check in region US-EAST-1: buzon@ejemplo.co"}

	var ing service.IngestResult
	e.call("POST", "/v1/pqr/ingest", "", mintKey(t, e, admin), multiArea, 202, &ing)
	tenant := mustTenant(t, e, admin)
	// A permanent SES error must not ask the async invoke to retry.
	if err := e.deps.SendCaseNotice(context.Background(), tenant, ing.CaseID, domain.NoticeReceipt); err != nil {
		t.Fatalf("permanent failure returned a retry error: %v", err)
	}
	var cv caseResp
	e.call("GET", "/v1/console/pqr/"+ing.CaseID, admin, "", nil, 200, &cv)
	if n := len(cv.Case.Notices); n < 1 || cv.Case.Notices[0].Status != "FAILED" || !strings.Contains(cv.Case.Notices[0].Detail, "sandbox mode") ||
		strings.Contains(cv.Case.Notices[0].Detail, "buzon@") {
		t.Fatalf("failure not recorded clearly: %+v", cv.Case.Notices)
	}

	// SES fixed: resend delivers it once; a second resend is refused.
	e.mail.fail = nil
	e.call("POST", "/v1/console/pqr/"+ing.CaseID+"/notices/RECEIPT/resend", admin, "", nil, 200, &cv)
	if last := cv.Case.Notices[len(cv.Case.Notices)-1]; last.Status != "SENT" {
		t.Fatalf("resend did not deliver: %+v", cv.Case.Notices)
	}
	e.call("POST", "/v1/console/pqr/"+ing.CaseID+"/notices/RECEIPT/resend", admin, "", nil, 409, nil)
	if n := len(mailsOfKind(e, "REMITTER_RECEIPT")); n != 1 {
		t.Fatalf("receipt delivered %d times", n)
	}
}

func TestFailedCloseEmailsCanBeResent(t *testing.T) {
	e := newEnv(t)
	admin := e.signup("Conjunto Cierre", "900.333.555-2", "admin@cierre.co")
	var ing service.IngestResult
	e.call("POST", "/v1/pqr/ingest", "", mintKey(t, e, admin), multiArea, 202, &ing)
	e.mail.fail = &smithy.GenericAPIError{Code: "MessageRejected", Message: "Email address is not verified."}
	e.call("POST", "/v1/pqr/"+ing.CaseID+"/approve", admin, "", map[string]string{"finalResponse": strings.Repeat("Respuesta aprobada. ", 3)}, 200, nil)
	var cv struct {
		Case struct{ NotificationStatus string }
	}
	e.call("GET", "/v1/console/pqr/"+ing.CaseID, admin, "", nil, 200, &cv)
	if cv.Case.NotificationStatus != "FAILED" {
		t.Fatalf("status %q", cv.Case.NotificationStatus)
	}
	e.mail.fail = nil
	e.call("POST", "/v1/console/pqr/"+ing.CaseID+"/notify/resend", admin, "", nil, 200, &cv)
	if cv.Case.NotificationStatus != "SENT" || len(mailsOfKind(e, "REMITTER_RESPONSE")) != 1 {
		t.Fatalf("close emails not resent: %q", cv.Case.NotificationStatus)
	}
	e.call("POST", "/v1/console/pqr/"+ing.CaseID+"/notify/resend", admin, "", nil, 409, nil)
}

// A case whose close-email result was lost (stuck "QUEUED") can be resent after 2 minutes.
func TestStuckQueuedCloseEmailsCanBeResent(t *testing.T) {
	e := newEnv(t)
	admin := e.signup("Conjunto Atascado", "900.333.666-3", "admin@atascado.co")
	var ing service.IngestResult
	e.call("POST", "/v1/pqr/ingest", "", mintKey(t, e, admin), multiArea, 202, &ing)
	e.call("POST", "/v1/pqr/"+ing.CaseID+"/approve", admin, "", map[string]string{"finalResponse": strings.Repeat("Respuesta aprobada. ", 3)}, 200, nil)

	ctx := context.Background()
	tenant := mustTenant(t, e, admin)
	c, _ := e.store.GetPqrCase(ctx, tenant, ing.CaseID)
	c.NotifiedAt, c.NotificationStatus = nil, "QUEUED" // what the lost update left behind
	if err := e.store.UpdatePqrCase(ctx, &c, domain.StatusProposedResolution); err != nil {
		t.Fatal(err)
	}
	e.call("POST", "/v1/console/pqr/"+ing.CaseID+"/notify/resend", admin, "", nil, 409, nil) // too early: may still be sending

	e.deps.Now = func() time.Time { return time.Now().Add(3 * time.Minute) }
	var cv struct {
		Case struct{ NotificationStatus string }
	}
	e.call("POST", "/v1/console/pqr/"+ing.CaseID+"/notify/resend", admin, "", nil, 200, &cv)
	if cv.Case.NotificationStatus != "SENT" {
		t.Fatalf("status %q", cv.Case.NotificationStatus)
	}
}

// Notices recorded before failure details were cleaned quote the recipient in
// the raw SES error; the console must never show it.
func TestLegacyNoticeDetailsAreMaskedOnRead(t *testing.T) {
	e := newEnv(t)
	admin := e.signup("Conjunto Legado", "900.555.666-2", "admin@legado.co")
	var ing service.IngestResult
	e.call("POST", "/v1/pqr/ingest", "", mintKey(t, e, admin), multiArea, 202, &ing)
	tenant := mustTenant(t, e, admin)
	ctx := context.Background()
	c, _ := e.store.GetPqrCase(ctx, tenant, ing.CaseID)
	c.Notices = append(c.Notices,
		domain.CaseNotice{Kind: domain.NoticeReceipt, Status: "FAILED", At: c.CreatedAt, Detail: "operation error SESv2: SendEmail, https response error StatusCode: 400, " +
			"RequestID: 1, MessageRejected: Email address is not verified. The following identities failed the check in region US-EAST-1: maria_del_c.97@example.co"},
		domain.CaseNotice{Kind: domain.NoticeClarification, Status: "FAILED", At: c.CreatedAt, Detail: "dial tcp: lookup for juan_perez@example.co failed"})
	if err := e.store.UpdatePqrCase(ctx, &c, c.Status); err != nil {
		t.Fatal(err)
	}
	raw := e.call("GET", "/v1/console/pqr/"+ing.CaseID, admin, "", nil, 200, nil)
	b, _ := json.Marshal(raw)
	for _, leak := range []string{"maria_del_c", "juan_perez", "del_c.97@", "_perez@"} {
		if strings.Contains(string(b), leak) {
			t.Fatalf("stored notice detail leaked %q", leak)
		}
	}
	if !strings.Contains(string(b), "sandbox mode") {
		t.Error("legacy SES rejection must read as guidance")
	}
}

// An SES bounce arrives after the email was marked sent: the console shows it on the
// case and in the admin audit log, with the address masked.
func TestBounceReportedBySESShowsOnTheCaseAndTheAuditLog(t *testing.T) {
	e := newEnv(t)
	admin := e.signup("Conjunto Rebotes", "900.444.555-6", "admin@rebotes.co")
	var ing service.IngestResult
	e.call("POST", "/v1/pqr/ingest", "", mintKey(t, e, admin), multiArea, 202, &ing)
	tenant := mustTenant(t, e, admin)

	err := e.deps.RecordDeliveryFeedback(context.Background(), notify.Feedback{
		Event: "Bounce", TenantID: tenant, CaseID: ing.CaseID, Kind: domain.NoticeReceipt, Permanent: true, SubType: "General",
		At: time.Now().UTC(), Recipients: []string{"ana_gomez.77@example.com"},
		Diagnostic: "smtp; 550-5.7.40 not aligned (ana_gomez.77@example.com)",
	})
	if err != nil {
		t.Fatal(err)
	}
	raw := e.call("GET", "/v1/console/pqr/"+ing.CaseID, admin, "", nil, 200, nil)
	b, _ := json.Marshal(raw)
	if !strings.Contains(string(b), `"status":"BOUNCED"`) || !strings.Contains(string(b), "Permanent/General") {
		t.Fatalf("the bounce must show on the case: %s", b)
	}
	audit := e.call("GET", "/v1/console/audit", admin, "", nil, 200, nil)
	ab, _ := json.Marshal(audit)
	if !strings.Contains(string(ab), "EMAIL_BOUNCED") {
		t.Fatalf("the bounce must be audited: %s", ab)
	}
	for _, body := range []string{string(b), string(ab)} {
		if strings.Contains(body, "ana_gomez") || strings.Contains(body, "gomez.77@") {
			t.Fatalf("the bounced address leaked: %s", body)
		}
	}
}
