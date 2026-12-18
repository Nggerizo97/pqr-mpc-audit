// Package repository defines the persistence port used by every Go Lambda and
// two adapters: MemoryStore (local, JSON-persisted) and DynamoStore (AWS).
package repository

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"time"
	"unicode"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
)

var (
	ErrNotFound            = errors.New("not found")
	ErrInsufficientCredits = errors.New("insufficient credits")
	ErrDuplicateReference  = errors.New("duplicate payment reference")
	ErrConflict            = errors.New("state changed concurrently")
	ErrNitTaken            = errors.New("a workspace with this NIT already exists")
	ErrEmailTaken          = errors.New("a user with this email already exists")
)

// Store is the persistence port. Every tenant-scoped read takes the tenantId
// and must return ErrNotFound for items owned by another tenant.
type Store interface {
	// CreateWorkspace atomically creates a tenant and its first ADMIN user,
	// failing with ErrNitTaken / ErrEmailTaken instead of merging.
	CreateWorkspace(ctx context.Context, t domain.Tenant, admin domain.UserAccount) error
	// TrialUsed reports whether any trial key (keyed HMACs of the NIT and admin
	// email) was recorded before. MarkTrialUsed records them. These markers are
	// never purged with the account, so deleting and re-creating a workspace
	// cannot claim the free credits again.
	TrialUsed(ctx context.Context, keys []string) (bool, error)
	MarkTrialUsed(ctx context.Context, keys []string) error
	GetTenant(ctx context.Context, tenantID string) (domain.Tenant, error)
	UpdateTenantSettings(ctx context.Context, tenantID, mcpEnc, mcpMasked string, autoTopUp bool) (domain.Tenant, error)
	// SetAccountStatus changes the lifecycle status and always disables auto top-up.
	SetAccountStatus(ctx context.Context, tenantID, status string) (domain.Tenant, error)
	// PurgeTenant deletes every tenant record (keys, areas, cases, traces, users,
	// uniqueness markers, tenant) and re-keys billing ledger and audit entries
	// to anonRef with identifiers stripped. Idempotent, so a failed purge can be retried.
	PurgeTenant(ctx context.Context, tenantID, anonRef string) (domain.PurgeReport, error)

	// CreateUser adds a user to an existing tenant (email must be globally unique).
	CreateUser(ctx context.Context, u domain.UserAccount) error
	GetUser(ctx context.Context, userID string) (domain.UserAccount, error)
	GetUserByEmailIndex(ctx context.Context, emailIndex string) (domain.UserAccount, error)
	ListUsers(ctx context.Context, tenantID string) ([]domain.UserAccount, error)
	// UpdateUser overwrites mutable fields (isActive, lastLoginAt, areaId) of a tenant's user.
	UpdateUser(ctx context.Context, u domain.UserAccount) error
	// SetPasswordHash replaces a user's local-mode password hash (password reset).
	SetPasswordHash(ctx context.Context, userID, tenantID, hash string) error

	// AppendAudit is append-only: entries can never be updated or deleted.
	AppendAudit(ctx context.Context, e domain.SecurityAuditLog) error
	ListAudit(ctx context.Context, tenantID string, limit int) ([]domain.SecurityAuditLog, error)

	PutApiKey(ctx context.Context, k domain.ApiKey) error
	// GetTenantByApiKeyHash resolves an active API key (by HMAC-SHA3-512 digest) to its tenant.
	GetTenantByApiKeyHash(ctx context.Context, keyHash string) (domain.Tenant, domain.ApiKey, error)
	ListApiKeys(ctx context.Context, tenantID string) ([]domain.ApiKey, error)
	SetApiKeyActive(ctx context.Context, tenantID, keyID string, active bool) error
	TouchApiKey(ctx context.Context, keyID string) error

	PutArea(ctx context.Context, a domain.DepartmentArea) error
	// ListAreas returns the tenant's active departments; ListRetiredAreas the
	// removed ones (name and kind only), kept so analytics can still name them.
	ListAreas(ctx context.Context, tenantID string) ([]domain.DepartmentArea, error)
	ListRetiredAreas(ctx context.Context, tenantID string) ([]domain.DepartmentArea, error)
	DeleteArea(ctx context.Context, tenantID, areaID string) error

	// DecrementCreditAtomic consumes one credit iff creditsBalance >= 1 and
	// increments totalProcessed in the same atomic write.
	DecrementCreditAtomic(ctx context.Context, tenantID string) (balanceAfter, totalProcessed int, err error)
	// AddCreditsAtomic adds credits exactly once per referenceCode.
	AddCreditsAtomic(ctx context.Context, tenantID string, delta int, referenceCode string) (balanceAfter int, err error)
	AppendLedger(ctx context.Context, e domain.BillingEntry) error
	ListLedger(ctx context.Context, tenantID string) ([]domain.BillingEntry, error)

	SavePqrCase(ctx context.Context, c domain.PqrCase) error
	// UpdatePqrCase writes c only if the stored status still equals expected and
	// nobody saved the case since c was read (c.Version). On success c.Version is
	// bumped in place; otherwise ErrConflict and the caller must re-read.
	UpdatePqrCase(ctx context.Context, c *domain.PqrCase, expected domain.CaseStatus) error
	GetPqrCase(ctx context.Context, tenantID, caseID string) (domain.PqrCase, error)
	ListPqrCases(ctx context.Context, tenantID string) ([]domain.PqrCase, error)
	// ListCaseFacts returns the PII-free KPI projection of every case of a tenant
	// (DynamoDB: the byTenantKpi index, a few hundred bytes per case).
	ListCaseFacts(ctx context.Context, tenantID string) ([]domain.CaseFacts, error)
	// GetKpiSnapshot / PutKpiSnapshot keep one precomputed, compressed KPI report
	// per tenant (counts only). GetKpiSnapshot returns ErrNotFound when none exists.
	// ListSlaCandidates returns every case whose legal term is running
	// (domain.CaseStatus.SlaActionable), across tenants, for pqr-sla-alerter.
	ListSlaCandidates(ctx context.Context) ([]domain.SlaCandidate, error)
	// ClaimSlaAlert atomically adds key to the case's slaAlertsSent while the case
	// is still in status and none of keys (key and the more severe thresholds) was
	// claimed; it bumps the version so stale full-item writes cannot drop the claim.
	// ErrConflict when the claim is not granted.
	ClaimSlaAlert(ctx context.Context, tenantID, caseID string, status domain.CaseStatus, key string, blockers []string) error
	GetKpiSnapshot(ctx context.Context, tenantID string) (payload []byte, generatedAt time.Time, err error)
	PutKpiSnapshot(ctx context.Context, tenantID string, payload []byte, generatedAt time.Time) error

	// PutLookupMarker reserves the public lookup key (keyed hash of radicado+PIN)
	// for a case; ErrConflict if the key is taken. GetLookupMarker resolves it.
	// PurgeTenant removes the markers of the tenant's cases.
	PutLookupMarker(ctx context.Context, key, tenantID, caseID string) error
	GetLookupMarker(ctx context.Context, key string) (tenantID, caseID string, err error)

	// Shared distributed failure counters (backed by DynamoDB with TTL in AWS) so
	// brute-force throttling holds across Lambda cold starts and concurrent instances.
	RateLimitBlocked(ctx context.Context, key string, max int, window time.Duration, now time.Time) (bool, error)
	RateLimitFail(ctx context.Context, key string, window time.Duration, now time.Time) (int, error)

	AppendMcpTrace(ctx context.Context, t domain.McpTraceLog) error
	ListMcpTraces(ctx context.Context, tenantID, caseID string) ([]domain.McpTraceLog, error)
}

// NitKey normalizes a Colombian NIT / tax id to its digits ("900.555.123-4" -> "9005551234").
func NitKey(nit string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) {
			return r
		}
		return -1
	}, nit)
}

// NewUserID returns a user id like usr_8f2a91c0d3b4e5f6.
func NewUserID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "usr_" + hex.EncodeToString(b[:])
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
