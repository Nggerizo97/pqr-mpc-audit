package repository

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
)

func TestDecrementCreditAtomicNoDoubleSpend(t *testing.T) {
	ctx := context.Background()
	s, _ := NewMemoryStore("")
	_ = s.CreateWorkspace(ctx, domain.Tenant{ID: "t1", CreditsBalance: domain.TrialCredits}, domain.UserAccount{ID: "u1", TenantID: "t1", EmailIndex: "e1"})

	var ok, denied int64
	var wg sync.WaitGroup
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := s.DecrementCreditAtomic(ctx, "t1")
			switch {
			case err == nil:
				atomic.AddInt64(&ok, 1)
			case errors.Is(err, ErrInsufficientCredits):
				atomic.AddInt64(&denied, 1)
			default:
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	tn, _ := s.GetTenant(ctx, "t1")
	if ok != 5 || denied != 195 || tn.CreditsBalance != 0 || tn.TotalProcessed != 5 {
		t.Fatalf("ok=%d denied=%d balance=%d processed=%d", ok, denied, tn.CreditsBalance, tn.TotalProcessed)
	}
}

func TestAddCreditsIdempotentPerReference(t *testing.T) {
	ctx := context.Background()
	s, _ := NewMemoryStore("")
	_ = s.CreateWorkspace(ctx, domain.Tenant{ID: "t1", Plan: domain.PlanTrial}, domain.UserAccount{ID: "u1", TenantID: "t1", EmailIndex: "e1"})
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = s.AddCreditsAtomic(ctx, "t1", 50, "ref-1") }()
	}
	wg.Wait()
	tn, _ := s.GetTenant(ctx, "t1")
	if tn.CreditsBalance != 50 || tn.Plan != domain.PlanPAYG {
		t.Fatalf("got %+v", tn)
	}
}

func TestTenantIsolationAndPersistence(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "db.json")
	s, _ := NewMemoryStore(path)
	_ = s.SavePqrCase(ctx, domain.PqrCase{ID: "c1", TenantID: "a", Status: domain.StatusReceived,
		AreaRouting: []domain.AreaWeight{{Area: "Cartera", Weight: 100}}})
	if _, err := s.GetPqrCase(ctx, "b", "c1"); !errors.Is(err, ErrNotFound) {
		t.Fatal("tenant b must not read tenant a's case")
	}
	if err := s.UpdatePqrCase(ctx, &domain.PqrCase{ID: "c1", TenantID: "a", Status: domain.StatusClosed}, domain.StatusAnalyzing); !errors.Is(err, ErrConflict) {
		t.Fatal("expected conflict on stale status")
	}
	s2, err := NewMemoryStore(path)
	if err != nil {
		t.Fatal(err)
	}
	c, err := s2.GetPqrCase(ctx, "a", "c1")
	if err != nil || len(c.AreaRouting) != 1 || c.AreaRouting[0].Area != "Cartera" {
		t.Fatalf("reload failed: %+v %v", c, err)
	}
}

func TestWorkspaceUniquenessAndAuditAppendOnly(t *testing.T) {
	ctx := context.Background()
	s, _ := NewMemoryStore("")
	if err := s.CreateWorkspace(ctx, domain.Tenant{ID: "t1", NitKey: "9005551234"}, domain.UserAccount{ID: "u1", TenantID: "t1", EmailIndex: "a"}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateWorkspace(ctx, domain.Tenant{ID: "t2", NitKey: "9005551234"}, domain.UserAccount{ID: "u2", TenantID: "t2", EmailIndex: "b"}); !errors.Is(err, ErrNitTaken) {
		t.Fatalf("duplicate NIT must fail, got %v", err)
	}
	if err := s.CreateWorkspace(ctx, domain.Tenant{ID: "t3", NitKey: "1"}, domain.UserAccount{ID: "u3", TenantID: "t3", EmailIndex: "a"}); !errors.Is(err, ErrEmailTaken) {
		t.Fatalf("duplicate email must fail, got %v", err)
	}
	if _, err := s.GetTenant(ctx, "t2"); !errors.Is(err, ErrNotFound) {
		t.Fatal("failed workspace must not be partially created")
	}
	if err := s.CreateUser(ctx, domain.UserAccount{ID: "u4", TenantID: "t1", EmailIndex: "c", Role: domain.RoleSpecialist}); err != nil {
		t.Fatal(err)
	}
	if u, err := s.GetUserByEmailIndex(ctx, "c"); err != nil || u.ID != "u4" {
		t.Fatalf("lookup by blind index: %+v %v", u, err)
	}
	for i := 0; i < 3; i++ {
		_ = s.AppendAudit(ctx, domain.SecurityAuditLog{ID: NewID(), TenantID: "t1", Action: domain.AuditUserLogin})
	}
	if l, _ := s.ListAudit(ctx, "t1", 2); len(l) != 2 {
		t.Fatalf("limit not applied: %d", len(l))
	}
	if l, _ := s.ListAudit(ctx, "t2", 0); len(l) != 0 {
		t.Fatal("audit must be tenant-scoped")
	}
}

func TestPurgeTenantIsolatedAndAnonymized(t *testing.T) {
	ctx := context.Background()
	s, _ := NewMemoryStore("")
	for _, tid := range []string{"t1", "t2"} {
		_ = s.CreateWorkspace(ctx, domain.Tenant{ID: tid, NitKey: "nit-" + tid}, domain.UserAccount{ID: "u-" + tid, TenantID: tid, EmailIndex: "e-" + tid})
		_ = s.PutApiKey(ctx, domain.ApiKey{ID: "k-" + tid, TenantID: tid, KeyHash: "h-" + tid, IsActive: true})
		_ = s.PutArea(ctx, domain.DepartmentArea{ID: "a-" + tid, TenantID: tid})
		_ = s.SavePqrCase(ctx, domain.PqrCase{ID: "c-" + tid, TenantID: tid})
		_ = s.AppendMcpTrace(ctx, domain.McpTraceLog{ID: "tr-" + tid, PqrCaseID: "c-" + tid, TenantID: tid})
		_ = s.AppendLedger(ctx, domain.BillingEntry{ID: "l-" + tid, TenantID: tid, PqrCaseID: "c-" + tid, ReferenceCode: "PQR-1", CreditsDelta: -1, AmountUSD: 0})
		_ = s.AppendAudit(ctx, domain.SecurityAuditLog{ID: "au-" + tid, TenantID: tid, ActorUserID: "u-" + tid, ActorMaskedEmail: "a***@b.co", IPOrSource: "10.0.0.1"})
	}
	if _, err := s.SetAccountStatus(ctx, "t1", domain.AccountCanceled); err != nil {
		t.Fatal(err)
	}
	rep, err := s.PurgeTenant(ctx, "t1", "anon_x")
	if err != nil || rep.Cases != 1 || rep.Traces != 1 || rep.Users != 1 || rep.ApiKeys != 1 || rep.Areas != 1 || rep.LedgerAnonymized != 1 || rep.AuditAnonymized != 1 {
		t.Fatalf("%+v %v", rep, err)
	}
	if _, err := s.GetTenant(ctx, "t1"); err != ErrNotFound {
		t.Fatal("tenant must be gone")
	}
	if _, err := s.GetUserByEmailIndex(ctx, "e-t1"); err != ErrNotFound {
		t.Fatal("user and email index must be gone")
	}
	if _, _, err := s.GetTenantByApiKeyHash(ctx, "h-t1"); err != ErrNotFound {
		t.Fatal("API key must be gone")
	}
	l, _ := s.ListLedger(ctx, "anon_x")
	if len(l) != 1 || l[0].PqrCaseID != "" || l[0].ReferenceCode != AnonymizedRef || l[0].CreditsDelta != -1 {
		t.Fatalf("ledger not anonymized: %+v", l)
	}
	a, _ := s.ListAudit(ctx, "anon_x", 0)
	if len(a) != 1 || a[0].ActorMaskedEmail != "" || a[0].IPOrSource != AnonymizedRef || a[0].ActorUserID != AnonymizedRef {
		t.Fatalf("audit not anonymized: %+v", a)
	}
	if l, _ := s.ListLedger(ctx, "t1"); len(l) != 0 {
		t.Fatal("ledger still keyed by the deleted tenant")
	}
	// The NIT is free again and the other tenant is untouched.
	if err := s.CreateWorkspace(ctx, domain.Tenant{ID: "t3", NitKey: "nit-t1"}, domain.UserAccount{ID: "u3", TenantID: "t3", EmailIndex: "e-t1"}); err != nil {
		t.Fatalf("NIT/email should be reusable after deletion: %v", err)
	}
	if c, err := s.GetPqrCase(ctx, "t2", "c-t2"); err != nil || c.ID != "c-t2" {
		t.Fatal("other tenant affected")
	}
	if tr, _ := s.ListMcpTraces(ctx, "t2", "c-t2"); len(tr) != 1 {
		t.Fatal("other tenant's traces affected")
	}
}

// Two writers load the same case; the second save must not silently overwrite
// the first (this lost the close-notification status when a receipt was resent).
func TestUpdatePqrCaseRejectsStaleWrites(t *testing.T) {
	ctx := context.Background()
	s, _ := NewMemoryStore("")
	if err := s.SavePqrCase(ctx, domain.PqrCase{ID: "k1", TenantID: "a", Status: domain.StatusClosed}); err != nil {
		t.Fatal(err)
	}
	closer, _ := s.GetPqrCase(ctx, "a", "k1")
	receipt, _ := s.GetPqrCase(ctx, "a", "k1")

	closer.NotificationStatus = "FAILED"
	if err := s.UpdatePqrCase(ctx, &closer, domain.StatusClosed); err != nil {
		t.Fatal(err)
	}
	receipt.Notices = append(receipt.Notices, domain.CaseNotice{Kind: domain.NoticeReceipt, Status: "SENT"})
	if err := s.UpdatePqrCase(ctx, &receipt, domain.StatusClosed); err != ErrConflict {
		t.Fatalf("stale write must conflict, got %v", err)
	}
	fresh, _ := s.GetPqrCase(ctx, "a", "k1")
	fresh.Notices = append(fresh.Notices, domain.CaseNotice{Kind: domain.NoticeReceipt, Status: "SENT"})
	if err := s.UpdatePqrCase(ctx, &fresh, domain.StatusClosed); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetPqrCase(ctx, "a", "k1")
	if got.NotificationStatus != "FAILED" || len(got.Notices) != 1 {
		t.Fatalf("an update was lost: %+v", got)
	}
}
