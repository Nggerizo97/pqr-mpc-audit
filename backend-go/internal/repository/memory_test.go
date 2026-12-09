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
	if err := s.UpdatePqrCase(ctx, domain.PqrCase{ID: "c1", TenantID: "a", Status: domain.StatusClosed}, domain.StatusAnalyzing); !errors.Is(err, ErrConflict) {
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
