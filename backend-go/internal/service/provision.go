package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/repository"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/security"
)

type areaSeed struct {
	name, kind, who, tag string
	days                 int
}

var defaultAreas = []areaSeed{
	{"Facturación y Cartera", domain.AreaBilling, "Especialista de Cartera", "cartera", 15},
	{"Mantenimiento y Garantías", domain.AreaMaintenance, "Coordinador de Mantenimiento", "mantenimiento", 10},
	{"Jurídica", domain.AreaLegal, "Abogado(a) de Atención al Cliente", "juridica", 15},
}

func taggedEmail(admin, tag string) string {
	local, dom := "pqr", "example.com"
	if i := strings.LastIndex(admin, "@"); i > 0 {
		local, dom = admin[:i], admin[i+1:]
		if j := strings.Index(local, "+"); j >= 0 {
			local = local[:j]
		}
	}
	return fmt.Sprintf("%s+%s@%s", local, tag, dom)
}

// SealArea encrypts the specialist email and stores its masked form.
func (d *Deps) SealArea(ctx context.Context, a *domain.DepartmentArea, email string) error {
	enc, err := d.PII.Seal(ctx, email, security.AAD(a.TenantID, "area.specialistEmail"))
	if err != nil {
		return err
	}
	a.SpecialistEmailEnc, a.SpecialistEmailMasked = enc, security.MaskEmail(email)
	return nil
}

// provisionDefaults grants the trial credits and creates the default areas.
func (d *Deps) provisionDefaults(ctx context.Context, t domain.Tenant, adminEmail string) error {
	if t.CreditsBalance > 0 { // no grant when this NIT or mailbox already used its trial
		if err := d.Store.AppendLedger(ctx, domain.BillingEntry{
			ID: repository.NewID(), TenantID: t.ID, TransactionType: domain.TxTrialGrant,
			CreditsDelta: t.CreditsBalance, BalanceAfter: t.CreditsBalance, ReferenceCode: "TRIAL-" + t.ID[:8], CreatedAt: d.now(),
		}); err != nil {
			return err
		}
	}
	for _, s := range defaultAreas {
		a := domain.DepartmentArea{ID: repository.NewID(), TenantID: t.ID, Name: s.name, Kind: s.kind, SpecialistName: s.who, SlaBusinessDays: s.days}
		if err := d.SealArea(ctx, &a, taggedEmail(adminEmail, s.tag)); err != nil {
			return err
		}
		if err := d.Store.PutArea(ctx, a); err != nil {
			return err
		}
	}
	return nil
}

// CreateApiKey stores only the HMAC-SHA3-512 digest and returns the raw key once.
func (d *Deps) CreateApiKey(ctx context.Context, tenantID, label string) (domain.ApiKey, string, error) {
	env := d.Config.KeyEnv
	if env == "" {
		env = "test"
	}
	raw, prefix := repository.NewRawAPIKey(env)
	k := domain.ApiKey{
		ID: repository.NewID(), TenantID: tenantID, KeyPrefix: prefix, KeyHash: d.Hasher.HashAPIKey(raw),
		Label: security.CleanSingleLine(label, 60), IsActive: true, CreatedAt: d.now(),
	}
	if k.Label == "" {
		k.Label = "API key"
	}
	return k, raw, d.Store.PutApiKey(ctx, k)
}
