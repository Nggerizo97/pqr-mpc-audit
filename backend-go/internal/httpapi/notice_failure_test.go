package httpapi

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/aws/smithy-go"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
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
	if n := len(cv.Case.Notices); n < 1 || cv.Case.Notices[0].Status != "FAILED" || !strings.Contains(cv.Case.Notices[0].Detail, "not verified in SES") {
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
