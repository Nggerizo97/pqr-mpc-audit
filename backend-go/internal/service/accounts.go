package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/auth"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/repository"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/security"
)

// Audit appends an immutable SecurityAuditLog entry. Failures are logged, never
// silently dropped into the response.
func (d *Deps) Audit(ctx context.Context, tenantID, actorID, actorMasked string, action domain.AuditAction, target, source string) {
	e := domain.SecurityAuditLog{
		ID: repository.NewID(), TenantID: tenantID, ActorUserID: actorID, ActorMaskedEmail: actorMasked,
		Action: action, TargetResourceID: target, IPOrSource: source, Timestamp: d.now(),
	}
	if err := d.Store.AppendAudit(ctx, e); err != nil {
		log.Printf("audit: append %s failed: %v", action, err)
	}
}

// AuditAs records an action performed by an authenticated principal.
func (d *Deps) AuditAs(ctx context.Context, p auth.Principal, action domain.AuditAction, target, source string) {
	d.Audit(ctx, p.TenantID, p.UserID, p.MaskedEmail, action, target, source)
}

// SignUpInput is the company onboarding form.
type SignUpInput struct {
	CompanyName string `json:"companyName"`
	NitOrTaxID  string `json:"nitOrTaxId"`
	FullName    string `json:"fullName"`
	Email       string `json:"email"`
	Password    string `json:"password"`
}

func (d *Deps) sealUser(ctx context.Context, u *domain.UserAccount, email, fullName string) error {
	var err error
	if u.EmailEnc, err = d.PII.Seal(ctx, email, security.AAD(u.TenantID, "user.email")); err != nil {
		return err
	}
	if u.FullNameEnc, err = d.PII.Seal(ctx, fullName, security.AAD(u.TenantID, "user.fullName")); err != nil {
		return err
	}
	u.EmailMasked, u.FullNameMasked, u.EmailIndex = security.MaskEmail(email), security.MaskName(fullName), d.Hasher.EmailIndex(email)
	return nil
}

// SignUp creates a company workspace and its first ADMIN. A NIT that already
// has a workspace is rejected (409) instead of merging users into it.
func (d *Deps) SignUp(ctx context.Context, in SignUpInput, source string) (domain.Tenant, domain.UserAccount, *APIError) {
	in.CompanyName = security.CleanSingleLine(in.CompanyName, 120)
	in.FullName = security.CleanSingleLine(in.FullName, 120)
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	nitKey := repository.NitKey(in.NitOrTaxID)
	switch {
	case len(in.CompanyName) < 2:
		return domain.Tenant{}, domain.UserAccount{}, apiErr(400, "validation_error", "Company name is required.")
	case len(nitKey) < 6 || len(nitKey) > 15:
		return domain.Tenant{}, domain.UserAccount{}, apiErr(400, "validation_error", "Enter a valid NIT / tax ID (6–15 digits).")
	case len(in.FullName) < 3:
		return domain.Tenant{}, domain.UserAccount{}, apiErr(400, "validation_error", "Enter the administrator's full name.")
	case !security.ValidEmail(in.Email):
		return domain.Tenant{}, domain.UserAccount{}, apiErr(400, "validation_error", "Enter a valid work email.")
	}
	if err := security.ValidatePassword(in.Password); err != nil {
		return domain.Tenant{}, domain.UserAccount{}, apiErr(400, "weak_password", "Password: "+err.Error()+".")
	}
	if _, err := d.Store.GetUserByEmailIndex(ctx, d.Hasher.EmailIndex(in.Email)); err == nil {
		return domain.Tenant{}, domain.UserAccount{}, apiErr(http.StatusConflict, "email_taken", "An account with this email already exists. Sign in instead.")
	}

	// One free trial per company and per mailbox, even across deleted accounts.
	trialKeys := d.trialKeys(nitKey, in.Email)
	trialUsed, err := d.Store.TrialUsed(ctx, trialKeys)
	if err != nil {
		log.Printf("signup: trial lookup: %v", err)
		return domain.Tenant{}, domain.UserAccount{}, apiErr(500, "internal", "could not create workspace")
	}
	credits := domain.TrialCredits
	if trialUsed {
		credits = 0
	}

	userID, pwHash, err := d.Identity.CreateLogin(ctx, in.Email, in.Password, false)
	if errors.Is(err, ErrLoginExists) {
		return domain.Tenant{}, domain.UserAccount{}, apiErr(http.StatusConflict, "email_taken", "An account with this email already exists. Sign in instead.")
	}
	if err != nil {
		log.Printf("signup: identity provider: %v", err)
		return domain.Tenant{}, domain.UserAccount{}, apiErr(502, "identity_unavailable", "We could not create your login right now. Please try again.")
	}

	now := d.now()
	t := domain.Tenant{
		ID: repository.NewID(), CompanyName: in.CompanyName, NitOrTaxID: security.CleanSingleLine(in.NitOrTaxID, 32), NitKey: nitKey,
		Plan: domain.PlanTrial, CreditsBalance: credits, CreatedAt: now,
	}
	t.OwnerID = t.ID
	admin := domain.UserAccount{ID: userID, TenantID: t.ID, Role: domain.RoleAdmin, PasswordHash: pwHash, IsActive: true, CreatedAt: now}
	if err := d.sealUser(ctx, &admin, in.Email, in.FullName); err != nil {
		_ = d.Identity.DeleteLogin(ctx, in.Email)
		return domain.Tenant{}, domain.UserAccount{}, apiErr(500, "internal", "could not protect account data")
	}
	if err := d.Store.CreateWorkspace(ctx, t, admin); err != nil {
		_ = d.Identity.DeleteLogin(ctx, in.Email)
		switch {
		case errors.Is(err, repository.ErrNitTaken):
			return domain.Tenant{}, domain.UserAccount{}, apiErr(http.StatusConflict, "nit_taken",
				"A workspace for this NIT already exists. If you created it, sign in (use \"Forgot password?\" if needed); otherwise ask its administrator to invite you from Settings → Team.")
		case errors.Is(err, repository.ErrEmailTaken):
			return domain.Tenant{}, domain.UserAccount{}, apiErr(http.StatusConflict, "email_taken", "An account with this email already exists. Sign in instead.")
		}
		return domain.Tenant{}, domain.UserAccount{}, apiErr(500, "internal", "could not create workspace")
	}
	if err := d.Store.MarkTrialUsed(ctx, trialKeys); err != nil {
		log.Printf("signup: could not record trial for %s: %v", t.ID, err)
	}
	if err := d.provisionDefaults(ctx, t, in.Email); err != nil {
		log.Printf("signup: defaults for %s: %v", t.ID, err)
	}
	d.Audit(ctx, t.ID, admin.ID, admin.EmailMasked, domain.AuditWorkspaceCreated, t.ID, source)
	return t, admin, nil
}

// Login verifies email + Argon2id password (local mode).
func (d *Deps) Login(ctx context.Context, email, password, source string) (domain.UserAccount, *APIError) {
	u, err := d.Store.GetUserByEmailIndex(ctx, d.Hasher.EmailIndex(email))
	if err != nil {
		security.VerifyPassword(password, "") // equalize timing for unknown emails
		return domain.UserAccount{}, apiErr(http.StatusUnauthorized, "invalid_credentials", "Incorrect email or password.")
	}
	if !security.VerifyPassword(password, u.PasswordHash) {
		return domain.UserAccount{}, apiErr(http.StatusUnauthorized, "invalid_credentials", "Incorrect email or password.")
	}
	if !u.IsActive {
		return domain.UserAccount{}, apiErr(http.StatusForbidden, "account_disabled", "This account has been deactivated by your administrator.")
	}
	d.RecordLogin(ctx, u, source)
	return u, nil
}

// RecordLogin stamps lastLoginAt and writes a USER_LOGIN audit entry.
func (d *Deps) RecordLogin(ctx context.Context, u domain.UserAccount, source string) {
	now := d.now()
	u.LastLoginAt = &now
	_ = d.Store.UpdateUser(ctx, u)
	d.Audit(ctx, u.TenantID, u.ID, u.EmailMasked, domain.AuditUserLogin, u.ID, source)
}

// InviteInput adds a specialist to the team.
type InviteInput struct {
	FullName string      `json:"fullName"`
	Email    string      `json:"email"`
	AreaID   string      `json:"areaId"`
	Role     domain.Role `json:"role"`
	Password string      `json:"temporaryPassword"`
}

// InviteUser creates a SPECIALIST (bound to an area) or another ADMIN.
func (d *Deps) InviteUser(ctx context.Context, p auth.Principal, in InviteInput, source string) (domain.UserAccount, *APIError) {
	in.FullName = security.CleanSingleLine(in.FullName, 120)
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	if in.Role == "" {
		in.Role = domain.RoleSpecialist
	}
	if in.Role != domain.RoleSpecialist && in.Role != domain.RoleAdmin {
		return domain.UserAccount{}, apiErr(400, "validation_error", "role must be ADMIN or SPECIALIST")
	}
	if len(in.FullName) < 3 || !security.ValidEmail(in.Email) {
		return domain.UserAccount{}, apiErr(400, "validation_error", "Full name and a valid email are required.")
	}
	if err := security.ValidatePassword(in.Password); err != nil {
		return domain.UserAccount{}, apiErr(400, "weak_password", "Temporary password: "+err.Error()+".")
	}
	if in.Role == domain.RoleSpecialist {
		areas, _ := d.Store.ListAreas(ctx, p.TenantID)
		ok := false
		for _, a := range areas {
			ok = ok || a.ID == in.AreaID
		}
		if !ok {
			return domain.UserAccount{}, apiErr(400, "validation_error", "Choose the department this specialist belongs to.")
		}
	} else {
		in.AreaID = ""
	}
	if _, err := d.Store.GetUserByEmailIndex(ctx, d.Hasher.EmailIndex(in.Email)); err == nil {
		return domain.UserAccount{}, apiErr(http.StatusConflict, "email_taken", "A user with this email already exists.")
	}
	userID, pwHash, err := d.Identity.CreateLogin(ctx, in.Email, in.Password, true)
	if errors.Is(err, ErrLoginExists) {
		return domain.UserAccount{}, apiErr(http.StatusConflict, "email_taken", "A user with this email already exists.")
	}
	if err != nil {
		log.Printf("invite: identity provider: %v", err)
		return domain.UserAccount{}, apiErr(502, "identity_unavailable", "Could not create the login right now.")
	}
	u := domain.UserAccount{ID: userID, TenantID: p.TenantID, Role: in.Role, AreaID: in.AreaID, PasswordHash: pwHash, IsActive: true, CreatedAt: d.now()}
	if err := d.sealUser(ctx, &u, in.Email, in.FullName); err != nil {
		_ = d.Identity.DeleteLogin(ctx, in.Email)
		return domain.UserAccount{}, apiErr(500, "internal", "could not protect account data")
	}
	if err := d.Store.CreateUser(ctx, u); err != nil {
		_ = d.Identity.DeleteLogin(ctx, in.Email)
		if errors.Is(err, repository.ErrEmailTaken) {
			return domain.UserAccount{}, apiErr(http.StatusConflict, "email_taken", "A user with this email already exists.")
		}
		return domain.UserAccount{}, apiErr(500, "internal", "could not create user")
	}
	d.AuditAs(ctx, p, domain.AuditUserInvited, u.ID, source)
	return u, nil
}

// DeactivateUser disables a teammate (never yourself).
func (d *Deps) DeactivateUser(ctx context.Context, p auth.Principal, userID, source string) *APIError {
	if userID == p.UserID {
		return apiErr(400, "validation_error", "You cannot deactivate your own account.")
	}
	u, err := d.Store.GetUser(ctx, userID)
	if err != nil || u.TenantID != p.TenantID {
		return apiErr(404, "not_found", "user not found")
	}
	u.IsActive = false
	if err := d.Store.UpdateUser(ctx, u); err != nil {
		return apiErr(500, "internal", "could not update user")
	}
	// Cognito accepts the sub (our user id) as the username, so no PII is decrypted here.
	if err := d.Identity.DisableLogin(ctx, "", u.ID); err != nil {
		log.Printf("deactivate: identity provider: %v", err)
	}
	d.AuditAs(ctx, p, domain.AuditUserDeactivated, u.ID, source)
	return nil
}

// Sandbox identities seeded for evaluators.
const (
	SandboxCompany         = "Inmobiliaria Demo Andina S.A.S."
	SandboxNIT             = "901.234.567-8"
	SandboxAdminEmail      = "admin@sandbox.pqr-mcp-audit.dev"
	SandboxSpecialistEmail = "mantenimiento@sandbox.pqr-mcp-audit.dev"
)

// EnsureSandbox seeds the evaluator workspace (idempotent) and returns the
// requested user. Passwords are never returned to the browser.
func (d *Deps) EnsureSandbox(ctx context.Context, role domain.Role) (domain.UserAccount, *APIError) {
	if !d.Config.SandboxEnabled || d.Config.SandboxPassword == "" {
		return domain.UserAccount{}, apiErr(http.StatusNotFound, "sandbox_disabled", "The interactive sandbox is not enabled on this deployment.")
	}
	admin, err := d.Store.GetUserByEmailIndex(ctx, d.Hasher.EmailIndex(SandboxAdminEmail))
	if errors.Is(err, repository.ErrNotFound) {
		_, a, aerr := d.SignUp(ctx, SignUpInput{CompanyName: SandboxCompany, NitOrTaxID: SandboxNIT, FullName: "Administrador Demo",
			Email: SandboxAdminEmail, Password: d.Config.SandboxPassword}, "sandbox-seed")
		if aerr != nil {
			return domain.UserAccount{}, aerr
		}
		admin = a
		areas, _ := d.Store.ListAreas(ctx, a.TenantID)
		for _, ar := range areas {
			if ar.Kind == domain.AreaMaintenance {
				if _, aerr := d.InviteUser(ctx, auth.FromUser(a), InviteInput{FullName: "Coordinadora de Mantenimiento",
					Email: SandboxSpecialistEmail, AreaID: ar.ID, Role: domain.RoleSpecialist, Password: d.Config.SandboxPassword}, "sandbox-seed"); aerr != nil {
					log.Printf("sandbox: specialist seed: %v", aerr)
				}
			}
		}
	} else if err != nil {
		return domain.UserAccount{}, apiErr(500, "internal", "sandbox lookup failed")
	}
	if role == domain.RoleAdmin {
		return admin, nil
	}
	u, err := d.Store.GetUserByEmailIndex(ctx, d.Hasher.EmailIndex(SandboxSpecialistEmail))
	if err != nil {
		return domain.UserAccount{}, apiErr(404, "not_found", "sandbox specialist not available")
	}
	return u, nil
}

// SandboxEmail returns the login email of a sandbox role.
func SandboxEmail(role domain.Role) string {
	if role == domain.RoleAdmin {
		return SandboxAdminEmail
	}
	return SandboxSpecialistEmail
}

// ActorLabel renders the non-identifying approver label used in audit subjects.
func ActorLabel(role domain.Role, userID string) string {
	label := "Especialista"
	if role == domain.RoleAdmin {
		label = "Administrador"
	}
	return fmt.Sprintf("%s (ID: %s)", label, security.ShortUserID(userID))
}
