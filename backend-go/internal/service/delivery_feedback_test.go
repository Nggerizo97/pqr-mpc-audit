package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/notify"
)

func TestBounceIsRecordedOnTheCaseAndAuditedWithoutAddresses(t *testing.T) {
	e := newSlaEnv(t, "900.111.222-3", deptInbox)
	e.addCase(t, "00001", domain.StatusReadyForReview, endOf(2026, 12, 20))
	ctx := context.Background()
	at := time.Date(2026, 12, 16, 17, 49, 12, 0, time.UTC)
	f := notify.Feedback{
		Event: "Bounce", TenantID: e.tenant, CaseID: "00001", Kind: "RECEIPT", Permanent: true, SubType: "General", At: at,
		Recipients: []string{"maria_perez.97@example.com"},
		Diagnostic: "smtp; 550-5.7.40 Your email has been blocked because the From: header isn't aligned (maria_perez.97@example.com)",
	}
	if err := e.d.RecordDeliveryFeedback(ctx, f); err != nil {
		t.Fatal(err)
	}
	n := e.notices(t, "00001")
	if len(n) != 1 || n[0].Kind != "RECEIPT" || n[0].Status != NoticeBounced || !n[0].At.Equal(at) {
		t.Fatalf("notice: %+v", n)
	}
	for _, leak := range []string{"maria_perez", "perez.97@", "example.com"} {
		if strings.Contains(n[0].Detail, leak) {
			t.Errorf("stored detail leaks %q: %s", leak, n[0].Detail)
		}
	}
	for _, want := range []string{"Permanent/General", "5.7.40", "m***7@e******.com"} {
		if !strings.Contains(n[0].Detail, want) {
			t.Errorf("detail should contain %q: %s", want, n[0].Detail)
		}
	}
	audit, _ := e.store.ListAudit(ctx, e.tenant, 10)
	if len(audit) != 1 || audit[0].Action != domain.AuditEmailBounced || audit[0].TargetResourceID != "00001" || audit[0].ActorMaskedEmail != "Amazon SES" {
		t.Fatalf("audit: %+v", audit)
	}

	// SES and EventBridge deliver at least once: the same event again changes nothing.
	if err := e.d.RecordDeliveryFeedback(ctx, f); err != nil {
		t.Fatal(err)
	}
	if n := e.notices(t, "00001"); len(n) != 1 {
		t.Errorf("duplicate event recorded twice: %+v", n)
	}
	if a, _ := e.store.ListAudit(ctx, e.tenant, 10); len(a) != 1 {
		t.Errorf("duplicate event audited twice: %d", len(a))
	}

	// A complaint is a different event on the same case; a transient bounce is labelled as such.
	if err := e.d.RecordDeliveryFeedback(ctx, notify.Feedback{Event: "Complaint", TenantID: e.tenant, CaseID: "00001", Kind: "REMITTER_RESPONSE",
		SubType: "abuse", At: at.Add(time.Hour), Recipients: []string{"a@example.com"}}); err != nil {
		t.Fatal(err)
	}
	if err := e.d.RecordDeliveryFeedback(ctx, notify.Feedback{Event: "Bounce", TenantID: e.tenant, CaseID: "00001", Kind: "SPECIALIST_AUDIT",
		SubType: "MailboxFull", At: at.Add(2 * time.Hour), Recipients: []string{"b@example.com", "c@example.com"}}); err != nil {
		t.Fatal(err)
	}
	n = e.notices(t, "00001")
	if len(n) != 3 || n[1].Status != NoticeComplained || !strings.HasPrefix(n[1].Detail, "Complaint/abuse") || !strings.HasPrefix(n[2].Detail, "Transient/MailboxFull") {
		t.Fatalf("notices: %+v", n)
	}
	if a, _ := e.store.ListAudit(ctx, e.tenant, 10); len(a) != 3 || a[0].Action != domain.AuditEmailBounced && a[0].Action != domain.AuditEmailComplaint {
		t.Errorf("audit trail: %+v", a)
	}
}

func TestFeedbackForUnknownOrInvalidTargetsIsIgnored(t *testing.T) {
	e := newSlaEnv(t, "900.111.222-3", deptInbox)
	ctx := context.Background()
	base := notify.Feedback{Event: "Bounce", TenantID: e.tenant, CaseID: "nope", Kind: "RECEIPT", At: slaNow}
	if err := e.d.RecordDeliveryFeedback(ctx, base); err != nil {
		t.Errorf("a deleted or expired case is not an error (the event must not be retried forever): %v", err)
	}
	e.addCase(t, "00002", domain.StatusReadyForReview, endOf(2026, 12, 20))
	for name, f := range map[string]notify.Feedback{
		"kind outside the allowed shape": {Event: "Bounce", TenantID: e.tenant, CaseID: "00002", Kind: "receipt; drop", At: slaNow},
		"no tenant":                      {Event: "Bounce", CaseID: "00002", Kind: "RECEIPT", At: slaNow},
		"another tenant's case":          {Event: "Bounce", TenantID: "tenant-other", CaseID: "00002", Kind: "RECEIPT", At: slaNow},
	} {
		if err := e.d.RecordDeliveryFeedback(ctx, f); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if n := e.notices(t, "00002"); len(n) != 0 {
		t.Errorf("nothing may be recorded: %+v", n)
	}
	if a, _ := e.store.ListAudit(ctx, e.tenant, 10); len(a) != 0 {
		t.Errorf("nothing may be audited: %+v", a)
	}
}
