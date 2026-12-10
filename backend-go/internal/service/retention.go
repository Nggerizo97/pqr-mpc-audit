package service

import (
	"context"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/repository"
)

// DefaultCaseRetentionDays is how long a case is kept after it reaches a
// terminal state (CASE_RETENTION_DAYS overrides it).
const DefaultCaseRetentionDays = 180

// RetentionStore stamps PqrCase.ExpiresAt (the DynamoDB TTL attribute) the
// first time a case is saved in a terminal state: CLOSED_CONFIRMED,
// CLOSED_EXPIRED, WITHDRAWN, the REJECTED_* states and the legacy CLOSED.
// Wrapping the store covers every write path (console, worker, ingest,
// notifier) without each one remembering to do it. Days <= 0 disables expiry.
type RetentionStore struct {
	repository.Store
	Days int
	Now  func() time.Time
}

// WithRetention wraps s so terminal cases expire after days.
func WithRetention(s repository.Store, days int) repository.Store {
	if days <= 0 {
		return s
	}
	return &RetentionStore{Store: s, Days: days}
}

func (r *RetentionStore) stamp(c *domain.PqrCase) {
	if !c.Status.IsFinal() || c.ExpiresAt != 0 {
		return
	}
	now := time.Now()
	if r.Now != nil {
		now = r.Now()
	}
	c.ExpiresAt = now.Add(time.Duration(r.Days) * 24 * time.Hour).Unix()
}

func (r *RetentionStore) SavePqrCase(ctx context.Context, c domain.PqrCase) error {
	r.stamp(&c)
	return r.Store.SavePqrCase(ctx, c)
}

func (r *RetentionStore) UpdatePqrCase(ctx context.Context, c *domain.PqrCase, expected domain.CaseStatus) error {
	r.stamp(c)
	return r.Store.UpdatePqrCase(ctx, c, expected)
}
