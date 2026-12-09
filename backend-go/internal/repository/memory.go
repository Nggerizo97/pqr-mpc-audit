package repository

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
)

// memoryDB is the on-disk shape of local-data/db.json.
type memoryDB struct {
	Tenants   map[string]*domain.Tenant         `json:"tenants"`
	TopUpRefs map[string]map[string]bool        `json:"topUpRefs"`
	ApiKeys   map[string]*domain.ApiKey         `json:"apiKeys"`
	KeyHashes map[string]string                 `json:"keyHashes"` // keyHash -> apiKey id
	Areas     map[string]*domain.DepartmentArea `json:"areas"`
	Cases     map[string]*domain.PqrCase        `json:"cases"`
	Traces    map[string][]domain.McpTraceLog   `json:"traces"` // caseId -> traces
	Ledger    map[string][]domain.BillingEntry  `json:"ledger"` // tenantId -> entries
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
		Tenants: map[string]*domain.Tenant{}, TopUpRefs: map[string]map[string]bool{},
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

func (s *MemoryStore) CreateTenant(_ context.Context, t domain.Tenant) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.db.Tenants[t.ID]; ok {
		return ErrConflict
	}
	s.db.Tenants[t.ID] = &t
	return s.persist()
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

func (s *MemoryStore) UpdateTenantSettings(_ context.Context, id, url string, auto bool) (domain.Tenant, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.db.Tenants[id]
	if !ok {
		return domain.Tenant{}, ErrNotFound
	}
	t.McpEndpointURL, t.AutoTopUpEnabled = url, auto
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
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []domain.DepartmentArea{}
	for _, a := range s.db.Areas {
		if a.TenantID == tenantID {
			out = append(out, *a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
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
	c.SyncRoutingJSON()
	s.db.Cases[c.ID] = &c
	return s.persist()
}

func (s *MemoryStore) UpdatePqrCase(_ context.Context, c domain.PqrCase, expected domain.CaseStatus) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.db.Cases[c.ID]
	if !ok || old.TenantID != c.TenantID {
		return ErrNotFound
	}
	if old.Status != expected {
		return ErrConflict
	}
	c.SyncRoutingJSON()
	s.db.Cases[c.ID] = &c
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
