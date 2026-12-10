package service

import (
	"context"
	"log"
	"net/http"
	"strings"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/auth"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/blob"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/repository"
)

// CancelService stops the service but keeps history readable: the account
// becomes CANCELED, auto top-up is disabled and every API key is revoked so
// external webhooks and document uploads stop at once.
func (d *Deps) CancelService(ctx context.Context, p auth.Principal, source string) (domain.Tenant, int, *APIError) {
	t, err := d.Store.GetTenant(ctx, p.TenantID)
	if err != nil {
		return domain.Tenant{}, 0, apiErr(404, "not_found", "workspace not found")
	}
	if t.Status() == domain.AccountCanceled {
		return t, 0, apiErr(http.StatusConflict, "already_canceled", "The service is already canceled.")
	}
	t, err = d.Store.SetAccountStatus(ctx, p.TenantID, domain.AccountCanceled)
	if err != nil {
		return domain.Tenant{}, 0, apiErr(500, "internal", "could not cancel the service")
	}
	revoked := 0
	keys, _ := d.Store.ListApiKeys(ctx, p.TenantID)
	for _, k := range keys {
		if k.IsActive {
			if err := d.Store.SetApiKeyActive(ctx, p.TenantID, k.ID, false); err != nil {
				return t, revoked, apiErr(500, "internal", "the service was canceled but some API keys could not be revoked; please retry")
			}
			revoked++
		}
	}
	d.AuditAs(ctx, p, domain.AuditServiceCanceled, p.TenantID, source)
	return t, revoked, nil
}

// DeleteConfirmationWord is accepted in place of the company's NIT.
const DeleteConfirmationWord = "DELETE"

// DeleteAccount permanently purges a workspace (Habeas Data, Ley 1581 de 2012):
// all stored files, cases, MCP traces, departments, API keys, users and logins
// are deleted. The billing ledger and the audit log are kept only in anonymized
// form (identifiers replaced by a one-way pseudonym), and an anonymized
// ACCOUNT_DELETED entry is appended. Each step is idempotent: if anything fails
// the account stays in DELETING and the same administrator can retry.
func (d *Deps) DeleteAccount(ctx context.Context, p auth.Principal, confirm, source string) (domain.PurgeReport, *APIError) {
	t, err := d.Store.GetTenant(ctx, p.TenantID)
	if err != nil {
		return domain.PurgeReport{}, apiErr(404, "not_found", "workspace not found")
	}
	confirm = strings.TrimSpace(confirm)
	if confirm != DeleteConfirmationWord && (t.NitKey == "" || repository.NitKey(confirm) != t.NitKey) {
		return domain.PurgeReport{}, apiErr(400, "confirmation_mismatch", "Type the company's NIT or the word DELETE to confirm.")
	}
	if _, err := d.Store.SetAccountStatus(ctx, t.ID, domain.AccountDeleting); err != nil {
		return domain.PurgeReport{}, apiErr(500, "internal", "could not start the deletion")
	}
	users, _ := d.Store.ListUsers(ctx, t.ID)
	anon := d.Hasher.AnonRef(t.ID)
	retry := apiErr(http.StatusInternalServerError, "purge_incomplete", "The deletion did not finish. Your data is locked; please retry to complete it.")

	var rep domain.PurgeReport
	if d.Storage != nil {
		prefix, err := blob.TenantPrefix(t.ID)
		if err != nil {
			return rep, retry
		}
		if rep.StorageObjects, err = d.Storage.DeletePrefix(ctx, prefix); err != nil {
			log.Printf("delete account %s: storage: %v", anon, err)
			return rep, retry
		}
	}
	dbRep, err := d.Store.PurgeTenant(ctx, t.ID, anon)
	if err != nil {
		log.Printf("delete account %s: store: %v", anon, err)
		return rep, retry
	}
	storage := rep.StorageObjects
	rep = dbRep
	rep.StorageObjects = storage
	rep.Warnings = []string{}
	// Logins go last: until here the administrator can still sign in and retry.
	for _, u := range users {
		if err := d.Identity.DeleteLoginByID(ctx, u.ID); err != nil {
			log.Printf("delete account %s: identity: %v", anon, err)
			rep.Warnings = append(rep.Warnings, "a sign-in could not be removed from the identity provider; it has no access to any data")
			continue
		}
		rep.IdentitiesDeleted++
	}
	// Anonymized trace that the deletion happened (no ids, emails or IPs).
	d.Audit(ctx, anon, repository.AnonymizedRef, "", domain.AuditAccountDeleted, "", "account-deletion")
	_ = source
	return rep, nil
}
