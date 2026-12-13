package httpapi

import (
	"testing"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/notify"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/service"
)

func (e *env) mailCount() int {
	e.mail.mu.Lock()
	defer e.mail.mu.Unlock()
	return len(e.mail.sent)
}

// A workspace listed in DEMO_WORKSPACE_NITS (here without its DIAN check digit)
// never hands an email to the mailer: receipts, responses and department copies
// are built, recorded as skipped and kept in the case history instead.
func TestDemoWorkspaceNeverSendsEmail(t *testing.T) {
	e := newEnv(t)
	e.deps.Config.DemoWorkspaceNITs = []string{"900777888"}
	demo := e.signup("Espacio de demostración", "900.777.888-1", "demo-admin@example.com")

	var ing service.IngestResult
	e.call("POST", "/v1/pqr/ingest", "", mintKey(t, e, demo), multiArea, 202, &ing)
	var cv caseResp
	e.call("GET", "/v1/console/pqr/"+ing.CaseID, demo, "", nil, 200, &cv)
	if len(cv.Case.Notices) != 1 || cv.Case.Notices[0].Status != service.NoticeSkippedSandbox {
		t.Fatalf("demo receipt must be recorded as skipped: %+v", cv.Case.Notices)
	}

	var closed service.CloseResult
	e.call("POST", "/v1/pqr/"+ing.CaseID+"/approve", demo, "", map[string]string{"finalResponse": ""}, 200, &closed)
	if closed.Notification.Status != service.NoticeSkippedSandbox || len(closed.Notification.Emails) != 2 {
		t.Fatalf("demo close-out: %+v", closed.Notification)
	}
	for _, s := range closed.Notification.Emails {
		if s.Transport != notify.TransportSuppressed || len(s.ToMasked) == 0 || s.Subject == "" {
			t.Errorf("the suppressed payload stays auditable: %+v", s)
		}
	}
	if n := e.mailCount(); n != 0 {
		t.Fatalf("a demo workspace handed %d emails to the mailer", n)
	}

	// Control: an ordinary workspace still sends.
	real := e.signup("Conjunto Real", "900.111.333-5", "admin@example.com")
	e.call("POST", "/v1/pqr/ingest", "", mintKey(t, e, real), pazYSalvo, 202, nil)
	if e.mailCount() == 0 {
		t.Fatal("ordinary workspaces must keep sending")
	}
}
