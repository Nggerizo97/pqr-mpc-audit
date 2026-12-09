package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/repository"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/security"
)

// DefaultAreas created for every new tenant (mirrors amplify/auth/post-confirmation/handler.ts).
func DefaultAreas(tenantID, adminEmail string) []domain.DepartmentArea {
	local, dom := "pqr", "example.com"
	if i := strings.LastIndex(adminEmail, "@"); i > 0 {
		local, dom = adminEmail[:i], adminEmail[i+1:]
		if j := strings.Index(local, "+"); j >= 0 {
			local = local[:j]
		}
	}
	mk := func(name, kind, who, tag string, days int) domain.DepartmentArea {
		return domain.DepartmentArea{ID: repository.NewID(), TenantID: tenantID, Name: name, Kind: kind,
			SpecialistName: who, SpecialistEmail: fmt.Sprintf("%s+%s@%s", local, tag, dom), SlaBusinessDays: days}
	}
	return []domain.DepartmentArea{
		mk("Facturación y Cartera", domain.AreaBilling, "Especialista de Cartera", "cartera", 15),
		mk("Mantenimiento y Garantías", domain.AreaMaintenance, "Coordinador de Mantenimiento", "mantenimiento", 10),
		mk("Jurídica", domain.AreaLegal, "Abogado(a) de Atención al Cliente", "juridica", 15),
	}
}

// ProvisionResult includes the raw API key, shown exactly once.
type ProvisionResult struct {
	Tenant    domain.Tenant           `json:"tenant"`
	Areas     []domain.DepartmentArea `json:"areas"`
	ApiKey    domain.ApiKey           `json:"apiKey"`
	RawApiKey string                  `json:"rawApiKey"`
}

// ProvisionTenant creates a tenant with 5 trial credits, a TRIAL_GRANT ledger
// entry, default areas and a test API key. rawKey may be supplied for a
// deterministic local demo key; otherwise a random one is generated.
func (d *Deps) ProvisionTenant(ctx context.Context, tenantID, company, nit, adminEmail, rawKey string) (ProvisionResult, error) {
	now := d.now()
	t := domain.Tenant{
		ID: tenantID, OwnerID: tenantID, CompanyName: security.CleanText(company, 120), NitOrTaxID: security.CleanText(nit, 32),
		Plan: domain.PlanTrial, CreditsBalance: domain.TrialCredits, CreatedAt: now,
	}
	if t.CompanyName == "" {
		t.CompanyName = "Mi Empresa S.A.S."
	}
	if err := d.Store.CreateTenant(ctx, t); err != nil {
		return ProvisionResult{}, err
	}
	_ = d.Store.AppendLedger(ctx, domain.BillingEntry{
		ID: repository.NewID(), TenantID: tenantID, TransactionType: domain.TxTrialGrant,
		CreditsDelta: domain.TrialCredits, BalanceAfter: domain.TrialCredits, ReferenceCode: "TRIAL-" + tenantID[:min(8, len(tenantID))], CreatedAt: now,
	})
	areas := DefaultAreas(tenantID, adminEmail)
	for _, a := range areas {
		if err := d.Store.PutArea(ctx, a); err != nil {
			return ProvisionResult{}, err
		}
	}
	res := ProvisionResult{Tenant: t, Areas: areas}
	var err error
	res.ApiKey, res.RawApiKey, err = d.CreateApiKey(ctx, tenantID, "Clave de prueba inicial", rawKey)
	return res, err
}

// CreateApiKey stores only the SHA-256 hash and returns the raw key once.
func (d *Deps) CreateApiKey(ctx context.Context, tenantID, label, raw string) (domain.ApiKey, string, error) {
	env := d.Config.KeyEnv
	if env == "" {
		env = "test"
	}
	prefix := ""
	if raw == "" {
		raw, prefix = repository.NewRawAPIKey(env)
	} else {
		prefix = raw[:min(len(raw), len("sk_"+env+"_")+4)]
	}
	k := domain.ApiKey{
		ID: repository.NewID(), TenantID: tenantID, KeyPrefix: prefix, KeyHash: repository.HashAPIKey(raw),
		Label: security.CleanText(label, 60), IsActive: true, CreatedAt: d.now(),
	}
	if k.Label == "" {
		k.Label = "API key"
	}
	return k, raw, d.Store.PutApiKey(ctx, k)
}
