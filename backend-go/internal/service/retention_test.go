package service

import (
	"context"
	"testing"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/repository"
)

func TestRetentionStoreStampsTerminalCasesOnce(t *testing.T) {
	mem, _ := repository.NewMemoryStore("")
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	st := &RetentionStore{Store: mem, Days: 30, Now: func() time.Time { return now }}
	ctx := context.Background()
	c := domain.PqrCase{ID: "c1", TenantID: "t1", Status: domain.StatusProposedResolution}
	if err := st.SavePqrCase(ctx, c); err != nil {
		t.Fatal(err)
	}
	got, _ := mem.GetPqrCase(ctx, "t1", "c1")
	if got.ExpiresAt != 0 {
		t.Fatal("non-terminal case stamped")
	}
	got.Status = domain.StatusClosedExpired
	if err := st.UpdatePqrCase(ctx, &got, domain.StatusProposedResolution); err != nil {
		t.Fatal(err)
	}
	if want := now.Add(30 * 24 * time.Hour).Unix(); got.ExpiresAt != want {
		t.Fatalf("expiresAt %d want %d", got.ExpiresAt, want)
	}
	first := got.ExpiresAt
	now = now.Add(48 * time.Hour) // a later save (e.g. recording email status) keeps the first stamp
	if err := st.UpdatePqrCase(ctx, &got, domain.StatusClosedExpired); err != nil || got.ExpiresAt != first {
		t.Fatalf("restamped: %d vs %d (%v)", got.ExpiresAt, first, err)
	}
	if WithRetention(mem, 0) != repository.Store(mem) {
		t.Fatal("0 days must disable expiry")
	}
}
