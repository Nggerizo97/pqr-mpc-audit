// Package repository defines the persistence port used by every Go Lambda and
// two adapters: MemoryStore (local, JSON-persisted) and DynamoStore (AWS).
package repository

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
)

var (
	ErrNotFound            = errors.New("not found")
	ErrInsufficientCredits = errors.New("insufficient credits")
	ErrDuplicateReference  = errors.New("duplicate payment reference")
	ErrConflict            = errors.New("state changed concurrently")
)

// Store is the persistence port. Every tenant-scoped read takes the tenantId
// and must return ErrNotFound for items owned by another tenant.
type Store interface {
	CreateTenant(ctx context.Context, t domain.Tenant) error
	GetTenant(ctx context.Context, tenantID string) (domain.Tenant, error)
	UpdateTenantSettings(ctx context.Context, tenantID, mcpEndpointURL string, autoTopUp bool) (domain.Tenant, error)

	PutApiKey(ctx context.Context, k domain.ApiKey) error
	// GetTenantByApiKeyHash resolves an active API key (by SHA-256 hash) to its tenant.
	GetTenantByApiKeyHash(ctx context.Context, keyHash string) (domain.Tenant, domain.ApiKey, error)
	ListApiKeys(ctx context.Context, tenantID string) ([]domain.ApiKey, error)
	SetApiKeyActive(ctx context.Context, tenantID, keyID string, active bool) error
	TouchApiKey(ctx context.Context, keyID string) error

	PutArea(ctx context.Context, a domain.DepartmentArea) error
	ListAreas(ctx context.Context, tenantID string) ([]domain.DepartmentArea, error)
	DeleteArea(ctx context.Context, tenantID, areaID string) error

	// DecrementCreditAtomic consumes one credit iff creditsBalance >= 1 and
	// increments totalProcessed in the same atomic write.
	DecrementCreditAtomic(ctx context.Context, tenantID string) (balanceAfter, totalProcessed int, err error)
	// AddCreditsAtomic adds credits exactly once per referenceCode.
	AddCreditsAtomic(ctx context.Context, tenantID string, delta int, referenceCode string) (balanceAfter int, err error)
	AppendLedger(ctx context.Context, e domain.BillingEntry) error
	ListLedger(ctx context.Context, tenantID string) ([]domain.BillingEntry, error)

	SavePqrCase(ctx context.Context, c domain.PqrCase) error
	// UpdatePqrCase writes c only if the stored status still equals expected.
	UpdatePqrCase(ctx context.Context, c domain.PqrCase, expected domain.CaseStatus) error
	GetPqrCase(ctx context.Context, tenantID, caseID string) (domain.PqrCase, error)
	ListPqrCases(ctx context.Context, tenantID string) ([]domain.PqrCase, error)

	AppendMcpTrace(ctx context.Context, t domain.McpTraceLog) error
	ListMcpTraces(ctx context.Context, tenantID, caseID string) ([]domain.McpTraceLog, error)
}

// HashAPIKey returns the hex SHA-256 of a raw API key. Raw keys are never stored.
func HashAPIKey(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// NewID returns a random 128-bit identifier formatted as a UUID v4.
func NewID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	h := hex.EncodeToString(b[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

// NewRawAPIKey returns a new raw key (shown once to the user) and its display prefix.
func NewRawAPIKey(env string) (raw, prefix string) {
	var b [24]byte
	_, _ = rand.Read(b[:])
	raw = "sk_" + env + "_" + hex.EncodeToString(b[:])
	return raw, raw[:len("sk_"+env+"_")+4]
}
