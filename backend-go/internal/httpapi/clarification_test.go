package httpapi

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/notify"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/service"
)

func mintKey(t *testing.T, e *env, admin string) string {
	t.Helper()
	var mint struct {
		RawAPIKey string `json:"rawApiKey"`
	}
	e.call("POST", "/v1/console/apikeys", admin, "", map[string]string{"label": "test"}, 201, &mint)
	return mint.RawAPIKey
}

func mailsOfKind(e *env, kind string) []notify.Email {
	e.mail.mu.Lock()
	defer e.mail.mu.Unlock()
	var out []notify.Email
	for _, m := range e.mail.sent {
		if m.Kind == kind {
			out = append(out, m)
		}
	}
	return out
}

type caseResp struct {
	Case struct {
		Status         string
		RawBody        string
		SlaDeadline    *time.Time
		Notices        []domain.CaseNotice
		Clarifications []domain.ClarificationRound
	}
}

func TestReceiptEmailAfterClassification(t *testing.T) {
	e := newEnv(t)
	admin := e.signup("Conjunto Recibo", "900.111.222-3", "admin@recibo.co")
	var ing service.IngestResult
	e.call("POST", "/v1/pqr/ingest", "", mintKey(t, e, admin), multiArea, 202, &ing)

	got := mailsOfKind(e, "REMITTER_RECEIPT")
	if len(got) != 1 || got[0].To[0] != "ana.gomez@example.co" {
		t.Fatalf("want one receipt to the petitioner, got %+v", got)
	}
	for _, want := range []string{"Radicado", "Fecha máxima de respuesta", "Conjunto Recibo", "Ana María Gómez"} {
		if !strings.Contains(got[0].Subject+got[0].Text, want) {
			t.Fatalf("receipt lacks %q:\n%s\n%s", want, got[0].Subject, got[0].Text)
		}
	}
	var cv caseResp
	e.call("GET", "/v1/console/pqr/"+ing.CaseID, admin, "", nil, 200, &cv)
	if len(cv.Case.Notices) != 1 || cv.Case.Notices[0].Kind != "RECEIPT" || cv.Case.Notices[0].Status != "SENT" {
		t.Fatalf("receipt not recorded: %+v", cv.Case.Notices)
	}
	// Retried async invokes must not send it twice.
	_ = e.deps.SendCaseNotice(context.Background(), mustTenant(t, e, admin), ing.CaseID, domain.NoticeReceipt)
	if n := len(mailsOfKind(e, "REMITTER_RECEIPT")); n != 1 {
		t.Fatalf("receipt sent %d times", n)
	}
}

func TestClarificationRoundTrip(t *testing.T) {
	e := newEnv(t)
	admin := e.signup("Conjunto Aclara", "900.111.333-4", "admin@aclara.co")
	var ing service.IngestResult
	e.call("POST", "/v1/pqr/ingest", "", mintKey(t, e, admin), multiArea, 202, &ing)
	base := "/v1/console/pqr/" + ing.CaseID
	var before caseResp
	e.call("GET", base, admin, "", nil, 200, &before)

	e.call("POST", base+"/clarification", admin, "", map[string]string{"message": "corto"}, 400, nil)
	var cv caseResp
	msg := "Indique el número de la factura duplicada y adjunte una foto de la filtración."
	e.call("POST", base+"/clarification", admin, "", map[string]string{"message": msg}, 200, &cv)
	if cv.Case.Status != "AWAITING_INFO" || len(cv.Case.Clarifications) != 1 {
		t.Fatalf("not awaiting info: %+v", cv.Case)
	}
	cl := mailsOfKind(e, "REMITTER_CLARIFICATION")
	if len(cl) != 1 || cl[0].To[0] != "ana.gomez@example.co" || !strings.Contains(cl[0].Text, msg) || !strings.Contains(cl[0].Text, "artículo 17") {
		t.Fatalf("clarification email: %+v", cl)
	}
	// While waiting: no approval, no early withdrawal, no second request.
	e.call("POST", "/v1/pqr/"+ing.CaseID+"/approve", admin, "", map[string]string{"finalResponse": strings.Repeat("respuesta ", 5)}, 409, nil)
	e.call("POST", base+"/withdraw", admin, "", nil, 409, nil)
	e.call("POST", base+"/clarification", admin, "", map[string]string{"message": msg}, 409, nil)

	// Information arrives 3 days later: appended, term resumes from then.
	e.deps.Now = func() time.Time { return time.Now().Add(72 * time.Hour) }
	info := "Factura FAC-2026-1188 duplicada; la filtración está en la habitación principal."
	var after caseResp
	e.call("POST", base+"/clarification/received", admin, "", map[string]string{"information": info}, 200, &after)
	if after.Case.Status != "READY_FOR_REVIEW" || !strings.Contains(after.Case.RawBody, info) || after.Case.Clarifications[0].ReceivedAt == nil {
		t.Fatalf("not resumed: %+v", after.Case)
	}
	if !after.Case.SlaDeadline.After(*before.Case.SlaDeadline) {
		t.Fatalf("deadline did not move: before %v after %v", before.Case.SlaDeadline, after.Case.SlaDeadline)
	}
	var audit struct{ Items []struct{ Action string } }
	e.call("GET", "/v1/console/audit", admin, "", nil, 200, &audit)
	seen := map[string]bool{}
	for _, a := range audit.Items {
		seen[a.Action] = true
	}
	if !seen["CLARIFICATION_REQUESTED"] || !seen["CLARIFICATION_RECEIVED"] {
		t.Fatalf("audit: %+v", audit.Items)
	}
}

func TestWithdrawAfterOneMonth(t *testing.T) {
	e := newEnv(t)
	admin := e.signup("Conjunto Desiste", "900.111.444-5", "admin@desiste.co")
	var ing service.IngestResult
	e.call("POST", "/v1/pqr/ingest", "", mintKey(t, e, admin), multiArea, 202, &ing)
	base := "/v1/console/pqr/" + ing.CaseID
	e.call("POST", base+"/clarification", admin, "", map[string]string{"message": "Adjunte la factura y el número de apartamento, por favor."}, 200, nil)

	e.deps.Now = func() time.Time { return time.Now().AddDate(0, 1, 2) }
	var cv caseResp
	e.call("POST", base+"/withdraw", admin, "", nil, 200, &cv)
	if cv.Case.Status != "WITHDRAWN" {
		t.Fatalf("status %s", cv.Case.Status)
	}
	if w := mailsOfKind(e, "REMITTER_WITHDRAWN"); len(w) != 1 || !strings.Contains(w[0].Text, "desistimiento tácito") {
		t.Fatalf("withdrawal email: %+v", w)
	}
}

func TestClarificationWindowClosesAfterTenBusinessDays(t *testing.T) {
	e := newEnv(t)
	admin := e.signup("Conjunto Tarde", "900.111.555-6", "admin@tarde.co")
	var ing service.IngestResult
	e.call("POST", "/v1/pqr/ingest", "", mintKey(t, e, admin), multiArea, 202, &ing)
	e.deps.Now = func() time.Time { return time.Now().AddDate(0, 0, 21) }
	r := e.call("POST", "/v1/console/pqr/"+ing.CaseID+"/clarification", admin, "", map[string]string{"message": "Adjunte la factura duplicada, por favor."}, 409, nil)
	if r["error"].(map[string]any)["code"] != "clarification_window_closed" {
		t.Fatalf("%v", r)
	}
}
