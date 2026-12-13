package service

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/notify"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/repository"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/security"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/sla"
)

type recMailer struct {
	mu   sync.Mutex
	sent []notify.Email
}

func (m *recMailer) Send(_ context.Context, e notify.Email) (notify.Sent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, e)
	return notify.Sent{Kind: e.Kind}, nil
}

func (m *recMailer) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sent)
}

// Wednesday 2026-11-25, 08:00 in Bogotá (the scheduled run time); a business day.
var slaNow = time.Date(2026, 11, 25, 13, 0, 0, 0, time.UTC)

// endOf is the deadline instant the SLA engine uses: the last second of a Bogotá day.
func endOf(y int, m time.Month, d int) *time.Time {
	t := time.Date(y, m, d, 23, 59, 59, 0, sla.Bogota)
	return &t
}

func TestSlaLevelThresholds(t *testing.T) {
	cases := []struct {
		name   string
		c      domain.SlaCandidate
		want   string
		remain int
	}{
		{"4 business days left: no reminder", domain.SlaCandidate{Status: domain.StatusReadyForReview, SlaDeadline: endOf(2026, 12, 1)}, "", 4},
		{"3 business days left (Thu, Fri, Mon)", domain.SlaCandidate{Status: domain.StatusReadyForReview, SlaDeadline: endOf(2026, 11, 30)}, SlaWarning3D, 3},
		{"1 business day left", domain.SlaCandidate{Status: domain.StatusAnalyzing, SlaDeadline: endOf(2026, 11, 26)}, SlaUrgent1D, 1},
		{"due today", domain.SlaCandidate{Status: domain.StatusReceived, SlaDeadline: endOf(2026, 11, 25)}, SlaUrgent1D, 0},
		{"overdue since yesterday", domain.SlaCandidate{Status: domain.StatusReadyForReview, SlaDeadline: endOf(2026, 11, 24)}, SlaOverdue, -1},
		{"answered: waits for the petitioner", domain.SlaCandidate{Status: domain.StatusProposedResolution, SlaDeadline: endOf(2026, 11, 24)}, "", 0},
		{"paused for clarification (art. 17)", domain.SlaCandidate{Status: domain.StatusAwaitingInfo, SlaDeadline: endOf(2026, 11, 24)}, "", 0},
		{"closed", domain.SlaCandidate{Status: domain.StatusClosedConfirmed, SlaDeadline: endOf(2026, 11, 24)}, "", 0},
		{"expired conformity window", domain.SlaCandidate{Status: domain.StatusClosedExpired, SlaDeadline: endOf(2026, 11, 24)}, "", 0},
		{"legacy closed", domain.SlaCandidate{Status: domain.StatusClosed, SlaDeadline: endOf(2026, 11, 24)}, "", 0},
	}
	for _, tc := range cases {
		chk, ok := SlaLevel(tc.c, slaNow)
		if got := map[bool]string{true: chk.Level, false: ""}[ok]; got != tc.want {
			t.Errorf("%s: level %q, want %q", tc.name, got, tc.want)
			continue
		}
		if ok && chk.Remaining != tc.remain {
			t.Errorf("%s: remaining %d, want %d", tc.name, chk.Remaining, tc.remain)
		}
	}

	// Not classified yet: the general 15-business-day term from filing applies.
	stuck := domain.SlaCandidate{Status: domain.StatusAnalyzing, CreatedAt: slaNow.AddDate(0, 0, -30)}
	if chk, ok := SlaLevel(stuck, slaNow); !ok || chk.Level != SlaOverdue {
		t.Errorf("unclassified case filed 30 days ago must be overdue: %+v", chk)
	}

	// Objections are tracked per round, counted from the objection.
	obj := domain.SlaCandidate{Status: domain.StatusObjected, LegalType: domain.LegalPeticionDocumentos, ReopenCount: 2,
		SlaDeadline: endOf(2026, 10, 1), ObjectedAt: ptr(slaNow.AddDate(0, 0, -30))}
	chk, ok := SlaLevel(obj, slaNow)
	if !ok || chk.Key != "R2_"+chk.Level || chk.Level != SlaOverdue {
		t.Errorf("objection round: %+v", chk)
	}
	if strings.Join(chk.Blockers, ",") != "" {
		t.Errorf("OVERDUE has no more severe threshold: %v", chk.Blockers)
	}
	warn, _ := SlaLevel(domain.SlaCandidate{Status: domain.StatusReadyForReview, SlaDeadline: endOf(2026, 11, 30)}, slaNow)
	if strings.Join(warn.Blockers, ",") != "URGENT_1D,OVERDUE" {
		t.Errorf("a warning is moot once a more severe one was sent: %v", warn.Blockers)
	}
}

type slaEnv struct {
	d      *Deps
	store  *repository.MemoryStore
	mail   *recMailer
	clock  time.Time
	tenant string
	area   string
}

const deptInbox = "alertas-cartera@empresa.co"

func newSlaEnv(t *testing.T, nit string, areaEmail string) *slaEnv {
	t.Helper()
	store, _ := repository.NewMemoryStore("")
	pii, _ := security.NewAESGCMCipher([]byte("0123456789abcdef0123456789abcdef"))
	e := &slaEnv{store: store, mail: &recMailer{}, clock: slaNow, tenant: "tenant-1", area: "area-billing"}
	e.d = &Deps{Store: store, PII: pii, Mailer: e.mail, Config: Config{PublicSiteURL: "https://console.example.co"}}
	e.d.Now = func() time.Time { return e.clock }
	e.d.Notifier = InProcessNotifier{Deps: e.d}
	ctx := context.Background()
	if err := store.CreateWorkspace(ctx,
		domain.Tenant{ID: e.tenant, CompanyName: "Conjunto Demo", NitOrTaxID: nit, NitKey: repository.NitKey(nit), CreatedAt: slaNow},
		domain.UserAccount{ID: "usr_1", TenantID: e.tenant, Role: domain.RoleAdmin, EmailIndex: "idx-" + nit, IsActive: true}); err != nil {
		t.Fatal(err)
	}
	a := domain.DepartmentArea{ID: e.area, TenantID: e.tenant, Name: "Cartera", Kind: domain.AreaBilling, SlaBusinessDays: 15}
	if areaEmail != "" {
		if err := e.d.SealArea(ctx, &a, areaEmail); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.PutArea(ctx, a); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *slaEnv) addCase(t *testing.T, id string, status domain.CaseStatus, due *time.Time) {
	t.Helper()
	ctx := context.Background()
	name, _ := e.d.PII.Seal(ctx, "Ana María Gómez", security.AAD(e.tenant, "pqr.remitterName"))
	email, _ := e.d.PII.Seal(ctx, "ana.gomez@example.co", security.AAD(e.tenant, "pqr.remitterEmail"))
	c := domain.PqrCase{ID: id, TenantID: e.tenant, RadicadoNumber: "PQR-2026-" + id, Status: status, LegalType: domain.LegalPeticion,
		RemitterNameEnc: name, RemitterEmailEnc: email, RemitterNameMasked: "A** M*** G****",
		Subject: "Cobro duplicado, mi cédula es 1.020.345.678", RawBody: "Soy Ana María Gómez, celular 300 123 4567.",
		PrimaryAreaID: e.area, AreaRouting: []domain.AreaWeight{{AreaID: e.area, Area: "Cartera", Weight: 100}},
		SlaDeadline: due, CreatedAt: slaNow.AddDate(0, 0, -10)}
	if err := e.store.SavePqrCase(ctx, c); err != nil {
		t.Fatal(err)
	}
}

func (e *slaEnv) notices(t *testing.T, id string) []domain.CaseNotice {
	c, err := e.store.GetPqrCase(context.Background(), e.tenant, id)
	if err != nil {
		t.Fatal(err)
	}
	return c.Notices
}

func TestRunSlaAlertsOnceToTheDepartmentWithoutPII(t *testing.T) {
	e := newSlaEnv(t, "900.111.222-3", deptInbox)
	e.addCase(t, "00001", domain.StatusReadyForReview, endOf(2026, 11, 30)) // WARNING_3D
	e.addCase(t, "00002", domain.StatusAnalyzing, endOf(2026, 11, 26))      // URGENT_1D
	e.addCase(t, "00003", domain.StatusReadyForReview, endOf(2026, 11, 24)) // OVERDUE
	e.addCase(t, "00004", domain.StatusReadyForReview, endOf(2026, 12, 15)) // not due yet
	e.addCase(t, "00005", domain.StatusProposedResolution, endOf(2026, 11, 20))
	e.addCase(t, "00006", domain.StatusClosedConfirmed, endOf(2026, 11, 20))
	e.addCase(t, "00007", domain.StatusAwaitingInfo, endOf(2026, 11, 20))
	ctx := context.Background()

	// Concurrent runs (an overlapping retry, a manual invoke) must not double-send.
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = e.d.RunSlaAlerts(ctx) }()
	}
	wg.Wait()
	if e.mail.count() != 3 {
		t.Fatalf("want exactly 3 reminders (3D, 1D, overdue), got %d", e.mail.count())
	}
	r, err := e.d.RunSlaAlerts(ctx)
	if err != nil || r.Claimed != 0 || r.AlreadySent != 3 || e.mail.count() != 3 {
		t.Fatalf("second run must be a no-op: %+v err=%v mails=%d", r, err, e.mail.count())
	}

	subjects := map[string]bool{}
	for _, m := range e.mail.sent {
		if len(m.To) != 1 || m.To[0] != deptInbox {
			t.Errorf("reminders go only to the department inbox, got %v", m.To)
		}
		all := m.Subject + m.Text + m.HTML
		for _, leak := range []string{"ana.gomez", "Ana María", "A** M***", "1.020.345.678", "300 123", "Cobro duplicado", "Soy Ana"} {
			if strings.Contains(all, leak) {
				t.Errorf("reminder leaks %q: %s", leak, m.Subject)
			}
		}
		for _, must := range []string{"https://console.example.co/dashboard?case=", "Preferencias de notificación", "petición"} {
			if !strings.Contains(m.Text, must) || !strings.Contains(m.HTML, strings.Split(must, "?")[0]) {
				t.Errorf("reminder misses %q", must)
			}
		}
		subjects[strings.Fields(m.Subject)[0]] = true
	}
	if !subjects["[Aviso]"] || !subjects["[Urgente]"] || !subjects["[Vencido]"] {
		t.Errorf("one banner per threshold: %v", subjects)
	}
	if n := e.notices(t, "00003"); len(n) != 1 || n[0].Kind != "SLA_OVERDUE" || n[0].Status != "SENT" {
		t.Errorf("the reminder is recorded on the case timeline: %+v", n)
	}
	for _, id := range []string{"00004", "00005", "00006", "00007"} {
		if n := e.notices(t, id); len(n) != 0 {
			t.Errorf("case %s must not be reminded: %+v", id, n)
		}
	}

	// Next business day the warning case reaches 1 day left: one new reminder, and
	// a later full-item write cannot erase the claim (version bump).
	e.clock = slaNow.AddDate(0, 0, 3) // Saturday: no run on non-business days
	if r, _ := e.d.RunSlaAlerts(ctx); !r.SkippedHoliday || e.mail.count() != 3 {
		t.Fatalf("weekend run must do nothing: %+v", r)
	}
	// Friday: Mon 30 is 1 business day away (00001 -> URGENT_1D) and Thu 26 has passed (00002 -> OVERDUE).
	e.clock = time.Date(2026, 11, 27, 13, 0, 0, 0, time.UTC)
	if _, err := e.d.RunSlaAlerts(ctx); err != nil || e.mail.count() != 5 {
		t.Fatalf("escalations: mails=%d err=%v", e.mail.count(), err)
	}
	c, _ := e.store.GetPqrCase(ctx, e.tenant, "00001")
	if strings.Join(c.SlaAlertsSent, ",") != "WARNING_3D,URGENT_1D" {
		t.Errorf("claimed thresholds: %v", c.SlaAlertsSent)
	}
	if _, err := e.d.RunSlaAlerts(ctx); err != nil || e.mail.count() != 5 {
		t.Fatalf("same day re-run must not resend: %d", e.mail.count())
	}
}

func TestStaleWriteCannotDropAClaim(t *testing.T) {
	e := newSlaEnv(t, "900.111.222-3", deptInbox)
	e.addCase(t, "00001", domain.StatusReadyForReview, endOf(2026, 11, 24))
	ctx := context.Background()
	stale, _ := e.store.GetPqrCase(ctx, e.tenant, "00001") // a staff edit read before the run
	if _, err := e.d.RunSlaAlerts(ctx); err != nil {
		t.Fatal(err)
	}
	stale.DraftResponse = "borrador"
	if err := e.store.UpdatePqrCase(ctx, &stale, stale.Status); err != repository.ErrConflict {
		t.Fatalf("a write based on the pre-claim version must conflict, got %v", err)
	}
}

func TestSlaAlertsSkipSandboxAndMissingInbox(t *testing.T) {
	ctx := context.Background()
	sbx := newSlaEnv(t, SandboxNIT, deptInbox)
	sbx.addCase(t, "00001", domain.StatusReadyForReview, endOf(2026, 11, 24))
	if _, err := sbx.d.RunSlaAlerts(ctx); err != nil {
		t.Fatal(err)
	}
	if sbx.mail.count() != 0 {
		t.Error("the sandbox workspace must never email")
	}
	if n := sbx.notices(t, "00001"); len(n) != 1 || n[0].Status != NoticeSkippedSandbox {
		t.Errorf("sandbox skip is recorded: %+v", n)
	}

	none := newSlaEnv(t, "900.333.444-5", "")
	none.addCase(t, "00001", domain.StatusReadyForReview, endOf(2026, 11, 24))
	if _, err := none.d.RunSlaAlerts(ctx); err != nil {
		t.Fatal(err)
	}
	if none.mail.count() != 0 {
		t.Error("no department inbox: nothing may be emailed (never the petitioner)")
	}
	if n := none.notices(t, "00001"); len(n) != 1 || n[0].Status != "SKIPPED_NO_EMAIL" {
		t.Errorf("missing inbox is recorded: %+v", n)
	}
	// Skips still claim the threshold: the next run does not retry them every morning.
	if r, _ := none.d.RunSlaAlerts(ctx); r.Claimed != 0 {
		t.Errorf("skipped reminders are not re-attempted: %+v", r)
	}
}

func TestHolidayRunsDoNothing(t *testing.T) {
	e := newSlaEnv(t, "900.111.222-3", deptInbox)
	e.addCase(t, "00001", domain.StatusReadyForReview, endOf(2026, 11, 24))
	e.clock = time.Date(2026, 12, 8, 13, 0, 0, 0, time.UTC) // Inmaculada Concepción (Tuesday)
	r, err := e.d.RunSlaAlerts(context.Background())
	if err != nil || !r.SkippedHoliday || e.mail.count() != 0 {
		t.Fatalf("holiday: %+v err=%v", r, err)
	}
}

func TestDemoWorkspaceMatchesTheNITHoweverItWasTyped(t *testing.T) {
	d := &Deps{Config: Config{DemoWorkspaceNITs: []string{repository.NitKey("1234567890")}}}
	for _, nit := range []string{"1234567890", "123.456.789-0", "123456789-0", "123456789"} {
		if !d.emailSuppressed(domain.Tenant{NitKey: repository.NitKey(nit)}) {
			t.Errorf("registered as %q: demo suppression must apply", nit)
		}
	}
	if d.emailSuppressed(domain.Tenant{NitKey: repository.NitKey("900.111.222-3")}) || d.emailSuppressed(domain.Tenant{}) {
		t.Error("other workspaces must keep sending")
	}
}
