package repository

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
)

// memoryDB is the on-disk shape of local-data/db.json.
type memoryDB struct {
	Tenants   map[string]*domain.Tenant            `json:"tenants"`
	NitKeys   map[string]string                    `json:"nitKeys"` // nitKey -> tenantId
	Users     map[string]*domain.UserAccount       `json:"users"`
	EmailIdx  map[string]string                    `json:"emailIndex"` // emailIndex -> userId
	Audit     map[string][]domain.SecurityAuditLog `json:"audit"`      // tenantId -> entries
	TopUpRefs map[string]map[string]bool           `json:"topUpRefs"`
	ApiKeys   map[string]*domain.ApiKey            `json:"apiKeys"`
	KeyHashes map[string]string                    `json:"keyHashes"` // keyHash -> apiKey id
	Areas     map[string]*domain.DepartmentArea    `json:"areas"`
	Cases     map[string]*domain.PqrCase           `json:"cases"`
	Traces    map[string][]domain.McpTraceLog      `json:"traces"` // caseId -> traces
	Ledger    map[string][]domain.BillingEntry     `json:"ledger"` // tenantId -> entries
	// TrialKeys survive PurgeTenant on purpose (anti-abuse); HMACs only.
	TrialKeys map[string]string `json:"trialKeys"` // trial key -> date first used (no tenant id: it must not survive a purge)
	// LookupKeys: public lookup key -> "tenantId/caseId".
	LookupKeys map[string]string `json:"lookupKeys"`
	// RateLimits: in-memory sliding failure timestamps (not persisted to db.json).
	RateLimits map[string][]time.Time `json:"-"`
	// KpiSnapshots: tenantId -> compressed KPI report (a cache: not persisted).
	KpiSnapshots map[string]memKpiSnapshot `json:"-"`
}

type memKpiSnapshot struct {
	payload     []byte
	generatedAt time.Time
}

// MemoryStore is a thread-safe in-memory Store with optional JSON persistence,
// used for zero-config local development and unit tests.
type MemoryStore struct {
	mu   sync.RWMutex
	db   memoryDB
	path string
}

// NewMemoryStore loads path if it exists (pass "" for a purely in-memory store).
func NewMemoryStore(path string) (*MemoryStore, error) {
	s := &MemoryStore{path: path, db: memoryDB{
		Tenants: map[string]*domain.Tenant{}, NitKeys: map[string]string{}, Users: map[string]*domain.UserAccount{},
		EmailIdx: map[string]string{}, Audit: map[string][]domain.SecurityAuditLog{}, TopUpRefs: map[string]map[string]bool{},
		ApiKeys: map[string]*domain.ApiKey{}, KeyHashes: map[string]string{},
		Areas: map[string]*domain.DepartmentArea{}, Cases: map[string]*domain.PqrCase{},
		Traces: map[string][]domain.McpTraceLog{}, Ledger: map[string][]domain.BillingEntry{},
	}}
	if path == "" {
		return s, nil
	}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &s.db); err != nil {
		return nil, err
	}
	for _, m := range []any{&s.db.NitKeys, &s.db.Users, &s.db.EmailIdx, &s.db.Audit} {
		switch v := m.(type) {
		case *map[string]string:
			if *v == nil {
				*v = map[string]string{}
			}
		case *map[string]*domain.UserAccount:
			if *v == nil {
				*v = map[string]*domain.UserAccount{}
			}
		case *map[string][]domain.SecurityAuditLog:
			if *v == nil {
				*v = map[string][]domain.SecurityAuditLog{}
			}
		}
	}
	return s, nil
}

// persist must be called with mu held for writing.
func (s *MemoryStore) persist() error {
	if s.path == "" {
		return nil
	}
	b, err := json.MarshalIndent(&s.db, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func (s *MemoryStore) CreateWorkspace(_ context.Context, t domain.Tenant, admin domain.UserAccount) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.db.Tenants[t.ID]; ok {
		return ErrConflict
	}
	if _, ok := s.db.NitKeys[t.NitKey]; ok && t.NitKey != "" {
		return ErrNitTaken
	}
	if _, ok := s.db.EmailIdx[admin.EmailIndex]; ok {
		return ErrEmailTaken
	}
	s.db.Tenants[t.ID] = &t
	if t.NitKey != "" {
		s.db.NitKeys[t.NitKey] = t.ID
	}
	s.db.Users[admin.ID] = &admin
	s.db.EmailIdx[admin.EmailIndex] = admin.ID
	return s.persist()
}

func (s *MemoryStore) CreateUser(_ context.Context, u domain.UserAccount) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.db.Tenants[u.TenantID]; !ok {
		return ErrNotFound
	}
	if _, ok := s.db.EmailIdx[u.EmailIndex]; ok {
		return ErrEmailTaken
	}
	s.db.Users[u.ID] = &u
	s.db.EmailIdx[u.EmailIndex] = u.ID
	return s.persist()
}

func (s *MemoryStore) GetUser(_ context.Context, id string) (domain.UserAccount, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	u, ok := s.db.Users[id]
	if !ok {
		return domain.UserAccount{}, ErrNotFound
	}
	return *u, nil
}

func (s *MemoryStore) GetUserByEmailIndex(_ context.Context, idx string) (domain.UserAccount, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	id, ok := s.db.EmailIdx[idx]
	if !ok {
		return domain.UserAccount{}, ErrNotFound
	}
	return *s.db.Users[id], nil
}

func (s *MemoryStore) ListUsers(_ context.Context, tenantID string) ([]domain.UserAccount, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []domain.UserAccount{}
	for _, u := range s.db.Users {
		if u.TenantID == tenantID {
			out = append(out, *u)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

func (s *MemoryStore) UpdateUser(_ context.Context, u domain.UserAccount) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.db.Users[u.ID]
	if !ok || old.TenantID != u.TenantID {
		return ErrNotFound
	}
	old.IsActive, old.LastLoginAt, old.AreaID = u.IsActive, u.LastLoginAt, u.AreaID
	return s.persist()
}

func (s *MemoryStore) SetPasswordHash(_ context.Context, userID, tenantID, hash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.db.Users[userID]
	if !ok || u.TenantID != tenantID {
		return ErrNotFound
	}
	u.PasswordHash = hash
	return s.persist()
}

func (s *MemoryStore) TrialUsed(_ context.Context, keys []string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, k := range keys {
		if _, ok := s.db.TrialKeys[k]; ok {
			return true, nil
		}
	}
	return false, nil
}

func (s *MemoryStore) MarkTrialUsed(_ context.Context, keys []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db.TrialKeys == nil { // db.json written by an older version
		s.db.TrialKeys = map[string]string{}
	}
	for _, k := range keys {
		if _, ok := s.db.TrialKeys[k]; !ok {
			s.db.TrialKeys[k] = time.Now().UTC().Format("2006-01-02")
		}
	}
	return s.persist()
}

func (s *MemoryStore) AppendAudit(_ context.Context, e domain.SecurityAuditLog) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.db.Audit[e.TenantID] = append(s.db.Audit[e.TenantID], e)
	return s.persist()
}

func (s *MemoryStore) ListAudit(_ context.Context, tenantID string, limit int) ([]domain.SecurityAuditLog, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	src := s.db.Audit[tenantID]
	out := make([]domain.SecurityAuditLog, 0, len(src))
	for i := len(src) - 1; i >= 0 && (limit <= 0 || len(out) < limit); i-- {
		out = append(out, src[i])
	}
	return out, nil
}

func (s *MemoryStore) GetTenant(_ context.Context, id string) (domain.Tenant, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	t, ok := s.db.Tenants[id]
	if !ok {
		return domain.Tenant{}, ErrNotFound
	}
	return *t, nil
}

func (s *MemoryStore) UpdateTenantSettings(_ context.Context, id, mcpEnc, mcpMasked string, auto bool) (domain.Tenant, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.db.Tenants[id]
	if !ok {
		return domain.Tenant{}, ErrNotFound
	}
	t.McpEndpointEnc, t.McpEndpointMasked, t.AutoTopUpEnabled = mcpEnc, mcpMasked, auto
	return *t, s.persist()
}

func (s *MemoryStore) PutApiKey(_ context.Context, k domain.ApiKey) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.db.ApiKeys[k.ID] = &k
	s.db.KeyHashes[k.KeyHash] = k.ID
	return s.persist()
}

func (s *MemoryStore) GetTenantByApiKeyHash(_ context.Context, hash string) (domain.Tenant, domain.ApiKey, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	id, ok := s.db.KeyHashes[hash]
	if !ok {
		return domain.Tenant{}, domain.ApiKey{}, ErrNotFound
	}
	k := s.db.ApiKeys[id]
	if k == nil || !k.IsActive {
		return domain.Tenant{}, domain.ApiKey{}, ErrNotFound
	}
	t, ok := s.db.Tenants[k.TenantID]
	if !ok {
		return domain.Tenant{}, domain.ApiKey{}, ErrNotFound
	}
	return *t, *k, nil
}

func (s *MemoryStore) ListApiKeys(_ context.Context, tenantID string) ([]domain.ApiKey, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []domain.ApiKey{}
	for _, k := range s.db.ApiKeys {
		if k.TenantID == tenantID {
			out = append(out, *k)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (s *MemoryStore) SetApiKeyActive(_ context.Context, tenantID, keyID string, active bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k, ok := s.db.ApiKeys[keyID]
	if !ok || k.TenantID != tenantID {
		return ErrNotFound
	}
	k.IsActive = active
	return s.persist()
}

func (s *MemoryStore) TouchApiKey(_ context.Context, keyID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if k, ok := s.db.ApiKeys[keyID]; ok {
		now := time.Now().UTC()
		k.LastUsedAt = &now
	}
	return s.persist()
}

func (s *MemoryStore) PutArea(_ context.Context, a domain.DepartmentArea) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if old, ok := s.db.Areas[a.ID]; ok && old.TenantID != a.TenantID {
		return ErrNotFound
	}
	s.db.Areas[a.ID] = &a
	return s.persist()
}

func (s *MemoryStore) ListAreas(_ context.Context, tenantID string) ([]domain.DepartmentArea, error) {
	active, _ := s.areasByTenant(tenantID)
	return active, nil
}

func (s *MemoryStore) ListRetiredAreas(_ context.Context, tenantID string) ([]domain.DepartmentArea, error) {
	_, retired := s.areasByTenant(tenantID)
	return retired, nil
}

func (s *MemoryStore) areasByTenant(tenantID string) (active, retired []domain.DepartmentArea) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	all := []domain.DepartmentArea{}
	for _, a := range s.db.Areas {
		if a.TenantID == tenantID {
			all = append(all, *a)
		}
	}
	return splitRetired(all)
}

// splitRetired separates active from retired departments, each sorted by name.
func splitRetired(all []domain.DepartmentArea) (active, retired []domain.DepartmentArea) {
	active, retired = []domain.DepartmentArea{}, []domain.DepartmentArea{}
	for _, a := range all {
		if a.RetiredAt != nil {
			retired = append(retired, a)
		} else {
			active = append(active, a)
		}
	}
	byName := func(x []domain.DepartmentArea) {
		sort.Slice(x, func(i, j int) bool { return x[i].Name < x[j].Name })
	}
	byName(active)
	byName(retired)
	return active, retired
}

func (s *MemoryStore) DeleteArea(_ context.Context, tenantID, areaID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.db.Areas[areaID]
	if !ok || a.TenantID != tenantID {
		return ErrNotFound
	}
	delete(s.db.Areas, areaID)
	return s.persist()
}

func (s *MemoryStore) DecrementCreditAtomic(_ context.Context, tenantID string) (int, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.db.Tenants[tenantID]
	if !ok {
		return 0, 0, ErrNotFound
	}
	if t.Status() != domain.AccountActive {
		return t.CreditsBalance, t.TotalProcessed, ErrConflict
	}
	if t.CreditsBalance < 1 { // same semantics as ConditionExpression creditsBalance >= :one
		return t.CreditsBalance, t.TotalProcessed, ErrInsufficientCredits
	}
	t.CreditsBalance--
	t.TotalProcessed++
	return t.CreditsBalance, t.TotalProcessed, s.persist()
}

func (s *MemoryStore) AddCreditsAtomic(_ context.Context, tenantID string, delta int, ref string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.db.Tenants[tenantID]
	if !ok {
		return 0, ErrNotFound
	}
	if t.Status() != domain.AccountActive {
		return t.CreditsBalance, ErrConflict
	}
	if s.db.TopUpRefs[tenantID] == nil {
		s.db.TopUpRefs[tenantID] = map[string]bool{}
	}
	if s.db.TopUpRefs[tenantID][ref] {
		return t.CreditsBalance, ErrDuplicateReference
	}
	s.db.TopUpRefs[tenantID][ref] = true
	t.CreditsBalance += delta
	if t.Plan == domain.PlanTrial && delta > 0 {
		t.Plan = domain.PlanPAYG
	}
	return t.CreditsBalance, s.persist()
}

func (s *MemoryStore) AppendLedger(_ context.Context, e domain.BillingEntry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.db.Ledger[e.TenantID] = append(s.db.Ledger[e.TenantID], e)
	return s.persist()
}

func (s *MemoryStore) ListLedger(_ context.Context, tenantID string) ([]domain.BillingEntry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := append([]domain.BillingEntry{}, s.db.Ledger[tenantID]...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (s *MemoryStore) SavePqrCase(_ context.Context, c domain.PqrCase) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.db.Cases[c.ID]; exists {
		return ErrConflict
	}
	c.SyncRoutingJSON()
	s.db.Cases[c.ID] = &c
	return s.persist()
}

func (s *MemoryStore) UpdatePqrCase(_ context.Context, c *domain.PqrCase, expected domain.CaseStatus) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.db.Cases[c.ID]
	if !ok || old.TenantID != c.TenantID {
		return ErrNotFound
	}
	if old.Status != expected || old.Version != c.Version {
		return ErrConflict
	}
	c.SyncRoutingJSON()
	c.Version++
	stored := *c
	s.db.Cases[c.ID] = &stored
	return s.persist()
}

func (s *MemoryStore) GetPqrCase(_ context.Context, tenantID, caseID string) (domain.PqrCase, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c, ok := s.db.Cases[caseID]
	if !ok || c.TenantID != tenantID {
		return domain.PqrCase{}, ErrNotFound
	}
	out := *c
	out.LoadRoutingJSON()
	return out, nil
}

func (s *MemoryStore) ListPqrCases(_ context.Context, tenantID string) ([]domain.PqrCase, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []domain.PqrCase{}
	for _, c := range s.db.Cases {
		if c.TenantID == tenantID {
			cc := *c
			cc.LoadRoutingJSON()
			out = append(out, cc)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (s *MemoryStore) ListCaseFacts(_ context.Context, tenantID string) ([]domain.CaseFacts, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []domain.CaseFacts{}
	for _, c := range s.db.Cases {
		if c.TenantID == tenantID {
			out = append(out, c.Facts())
		}
	}
	return out, nil
}

func (s *MemoryStore) ListSlaCandidates(_ context.Context) ([]domain.SlaCandidate, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []domain.SlaCandidate{}
	for _, c := range s.db.Cases {
		if c.Status.SlaActionable() {
			out = append(out, c.SlaCandidate())
		}
	}
	return out, nil
}

func (s *MemoryStore) ClaimSlaAlert(_ context.Context, tenantID, caseID string, status domain.CaseStatus, key string, blockers []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.db.Cases[caseID]
	if !ok || c.TenantID != tenantID || c.Status != status {
		return ErrConflict
	}
	for _, b := range append([]string{key}, blockers...) {
		if slices.Contains(c.SlaAlertsSent, b) {
			return ErrConflict
		}
	}
	c.SlaAlertsSent = append(c.SlaAlertsSent, key)
	c.Version++
	return s.persist()
}

func (s *MemoryStore) GetKpiSnapshot(_ context.Context, tenantID string) ([]byte, time.Time, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	k, ok := s.db.KpiSnapshots[tenantID]
	if !ok {
		return nil, time.Time{}, ErrNotFound
	}
	return k.payload, k.generatedAt, nil
}

func (s *MemoryStore) PutKpiSnapshot(_ context.Context, tenantID string, payload []byte, generatedAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db.KpiSnapshots == nil {
		s.db.KpiSnapshots = map[string]memKpiSnapshot{}
	}
	s.db.KpiSnapshots[tenantID] = memKpiSnapshot{payload: payload, generatedAt: generatedAt}
	return nil
}

func (s *MemoryStore) AppendMcpTrace(_ context.Context, t domain.McpTraceLog) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.db.Traces[t.PqrCaseID] = append(s.db.Traces[t.PqrCaseID], t)
	return s.persist()
}

func (s *MemoryStore) ListMcpTraces(_ context.Context, tenantID, caseID string) ([]domain.McpTraceLog, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []domain.McpTraceLog{}
	for _, t := range s.db.Traces[caseID] {
		if t.TenantID == tenantID {
			out = append(out, t)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StepOrder < out[j].StepOrder })
	return out, nil
}

func (s *MemoryStore) SetAccountStatus(_ context.Context, id, status string) (domain.Tenant, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.db.Tenants[id]
	if !ok {
		return domain.Tenant{}, ErrNotFound
	}
	t.AccountStatus, t.AutoTopUpEnabled = status, false
	return *t, s.persist()
}

// AnonymizedRef is the value written over identifiers in purged records.
const AnonymizedRef = "ANONYMIZED"

func (s *MemoryStore) PurgeTenant(_ context.Context, tenantID, anonRef string) (domain.PurgeReport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var r domain.PurgeReport
	delete(s.db.KpiSnapshots, tenantID)
	for id, k := range s.db.ApiKeys {
		if k.TenantID == tenantID {
			delete(s.db.KeyHashes, k.KeyHash)
			delete(s.db.ApiKeys, id)
			r.ApiKeys++
		}
	}
	for id, c := range s.db.Cases {
		if c.TenantID == tenantID {
			r.Traces += len(s.db.Traces[id])
			delete(s.db.Traces, id)
			if c.LookupKey != "" {
				delete(s.db.LookupKeys, c.LookupKey)
			}
			delete(s.db.Cases, id)
			r.Cases++
		}
	}
	for id, a := range s.db.Areas {
		if a.TenantID == tenantID {
			delete(s.db.Areas, id)
			r.Areas++
		}
	}
	for _, e := range s.db.Ledger[tenantID] {
		e.TenantID, e.PqrCaseID, e.ReferenceCode = anonRef, "", AnonymizedRef
		s.db.Ledger[anonRef] = append(s.db.Ledger[anonRef], e)
		r.LedgerAnonymized++
	}
	delete(s.db.Ledger, tenantID)
	for _, e := range s.db.Audit[tenantID] {
		e.TenantID, e.ActorUserID, e.ActorMaskedEmail, e.TargetResourceID, e.IPOrSource, e.Reason = anonRef, AnonymizedRef, "", "", AnonymizedRef, ""
		s.db.Audit[anonRef] = append(s.db.Audit[anonRef], e)
		r.AuditAnonymized++
	}
	delete(s.db.Audit, tenantID)
	for id, u := range s.db.Users {
		if u.TenantID == tenantID {
			delete(s.db.EmailIdx, u.EmailIndex)
			delete(s.db.Users, id)
			r.Users++
		}
	}
	if t, ok := s.db.Tenants[tenantID]; ok {
		delete(s.db.NitKeys, t.NitKey)
		delete(s.db.Tenants, tenantID)
	}
	delete(s.db.TopUpRefs, tenantID)
	return r, s.persist()
}

func (s *MemoryStore) PutLookupMarker(_ context.Context, key, tenantID, caseID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db.LookupKeys == nil {
		s.db.LookupKeys = map[string]string{}
	}
	if _, ok := s.db.LookupKeys[key]; ok {
		return ErrConflict
	}
	s.db.LookupKeys[key] = tenantID + "/" + caseID
	return s.persist()
}

func (s *MemoryStore) GetLookupMarker(_ context.Context, key string) (string, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ref, ok := s.db.LookupKeys[key]
	if !ok {
		return "", "", ErrNotFound
	}
	t, c, _ := strings.Cut(ref, "/")
	return t, c, nil
}

func (s *MemoryStore) pruneRateKey(key string, window time.Duration, at time.Time) []time.Time {
	if s.db.RateLimits == nil {
		s.db.RateLimits = map[string][]time.Time{}
	}
	src := s.db.RateLimits[key]
	if len(src) == 0 {
		delete(s.db.RateLimits, key)
		return nil
	}
	kept := src[:0]
	for _, ts := range src {
		if at.Sub(ts) < window {
			kept = append(kept, ts)
		}
	}
	if len(kept) == 0 {
		delete(s.db.RateLimits, key)
		return nil
	}
	s.db.RateLimits[key] = kept
	return kept
}

func (s *MemoryStore) RateLimitBlocked(_ context.Context, key string, maxFails int, window time.Duration, at time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.pruneRateKey(key, window, at)) >= maxFails, nil
}

func (s *MemoryStore) RateLimitFail(_ context.Context, key string, window time.Duration, at time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := append(s.pruneRateKey(key, window, at), at)
	s.db.RateLimits[key] = cur
	return len(cur), nil
}
