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
	_ = s.CreateTenant(ctx, domain.Tenant{ID: "t1", CreditsBalance: domain.TrialCredits})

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
	_ = s.CreateTenant(ctx, domain.Tenant{ID: "t1", Plan: domain.PlanTrial})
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
