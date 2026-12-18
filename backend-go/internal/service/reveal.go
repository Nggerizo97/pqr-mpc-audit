package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/auth"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/privacy"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/repository"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/security"
)

// NoticeStatusReady marks an informational fallback capability (never a live SMS dispatch).
const NoticeStatusReady = "READY"

// RevealedContact is the minimal plaintext returned across the pqr-close-notifier KMS boundary.
type RevealedContact struct {
	RemitterEmail string `json:"remitterEmail,omitempty"`
	RemitterPhone string `json:"remitterPhone,omitempty"`
}

// ContactRevealResult is returned by POST /v1/console/cases/{id}/reveal-contact.
type ContactRevealResult struct {
	CaseID         string `json:"caseId"`
	RadicadoNumber string `json:"radicadoNumber"`
	RemitterEmail  string `json:"remitterEmail,omitempty"`
	RemitterPhone  string `json:"remitterPhone,omitempty"`
	Reason         string `json:"reason"`
	ConfirmURL     string `json:"confirmUrl,omitempty"`
	ObjectURL      string `json:"objectUrl,omitempty"`
	LookupURL      string `json:"lookupUrl,omitempty"`
	ManualMessage  string `json:"manualMessage,omitempty"`
}

// CaseHasDeliveryFailure reports whether any notification on the case failed, bounced or received a complaint.
func CaseHasDeliveryFailure(c domain.PqrCase) bool {
	if c.NotificationStatus == "FAILED" || c.NotificationStatus == "PARTIAL" {
		return true
	}
	for _, n := range c.Notices {
		if n.Status == "FAILED" || n.Status == NoticeBounced || n.Status == NoticeComplained {
			return true
		}
	}
	return false
}

// ResponseDeliveryFailed reports whether the official response email failed, bounced or was complained about.
func ResponseDeliveryFailed(c domain.PqrCase) bool {
	if c.NotificationStatus == "FAILED" || c.NotificationStatus == "PARTIAL" {
		return true
	}
	for _, n := range c.Notices {
		if n.Kind == "REMITTER_RESPONSE" && (n.Status == "FAILED" || n.Status == NoticeBounced || n.Status == NoticeComplained) {
			return true
		}
	}
	return false
}

func isPetitionerNoticeKind(kind string) bool {
	return kind != domain.NoticeObjectionAlert && kind != "SPECIALIST_AUDIT" && !strings.HasPrefix(kind, NoticeSlaPrefix)
}

// recordSmsFallbackIfNeeded appends a single informational SMS_FALLBACK_READY notice when a case has
// an encrypted petitioner phone and email delivery failed/bounced (or runs in a demo workspace).
// Live SNS/Pinpoint SMS is intentionally disabled (SMS Sandbox + Denial-of-Wallet protection).
func (d *Deps) recordSmsFallbackIfNeeded(ctx context.Context, c domain.PqrCase, suppressed bool) {
	if c.RemitterPhoneEnc == "" {
		return
	}
	status := NoticeStatusReady
	detail := "SMS fallback ready (" + c.RemitterPhoneMasked + "); live SMS dispatch is disabled"
	if suppressed {
		status = NoticeSkippedSandbox
		detail = "SMS fallback ready (" + c.RemitterPhoneMasked + "); not sent (demo workspace)"
	}
	notice := domain.CaseNotice{Kind: domain.NoticeSmsFallbackReady, Status: status, At: d.now(), Detail: detail}
	for i := 0; i < 3; i++ {
		cur, err := d.Store.GetPqrCase(ctx, c.TenantID, c.ID)
		if err != nil || cur.RemitterPhoneEnc == "" {
			return
		}
		for _, n := range cur.Notices {
			if n.Kind == domain.NoticeSmsFallbackReady {
				return
			}
		}
		cur.Notices = append(cur.Notices, notice)
		err = d.Store.UpdatePqrCase(ctx, &cur, cur.Status)
		if !errors.Is(err, repository.ErrConflict) {
			return
		}
	}
}

// DecryptCaseContact runs inside the pqr-close-notifier KMS boundary (the sole holder of kms:Decrypt
// on PqrPiiKey). It re-verifies break-glass eligibility before opening remitterEmail / remitterPhone.
func (d *Deps) DecryptCaseContact(ctx context.Context, tenantID, caseID string, adminOverride bool) (RevealedContact, error) {
	c, err := d.Store.GetPqrCase(ctx, tenantID, caseID)
	if err != nil {
		return RevealedContact{}, err
	}
	if c.RemitterEmailEnc == "" && c.RemitterPhoneEnc == "" {
		return RevealedContact{}, errors.New("case has no encrypted petitioner contact")
	}
	if !CaseHasDeliveryFailure(c) && !adminOverride {
		return RevealedContact{}, errors.New("contact reveal requires a delivery failure or admin justification")
	}
	var out RevealedContact
	if c.RemitterEmailEnc != "" {
		email, err := d.PII.Open(ctx, c.RemitterEmailEnc, security.AAD(tenantID, "pqr.remitterEmail"))
		if err != nil {
			return RevealedContact{}, fmt.Errorf("decrypt remitterEmail: %w", err)
		}
		out.RemitterEmail = email
	}
	if c.RemitterPhoneEnc != "" {
		phone, err := d.PII.Open(ctx, c.RemitterPhoneEnc, security.AAD(tenantID, "pqr.remitterPhone"))
		if err != nil {
			return RevealedContact{}, fmt.Errorf("decrypt remitterPhone: %w", err)
		}
		out.RemitterPhone = phone
	}
	return out, nil
}

// RevealCaseContact enforces RBAC and break-glass preconditions, delegates PII decryption to
// CloseNotifier, appends an immutable CONTACT_REVEALED audit record (failing closed if auditing fails),
// and includes signed /consulta feedback links when a PROPOSED_RESOLUTION response email failed/bounced.
func (d *Deps) RevealCaseContact(ctx context.Context, p auth.Principal, caseID, rawReason, source string) (ContactRevealResult, *APIError) {
	c, e := d.loadAccessibleCase(ctx, p, caseID)
	if e != nil {
		return ContactRevealResult{}, e
	}
	d.SettleConformity(ctx, &c)
	if c.RemitterEmailEnc == "" && c.RemitterPhoneEnc == "" {
		return ContactRevealResult{}, apiErr(http.StatusConflict, "invalid_state", "this case has no encrypted petitioner contact data to reveal")
	}
	hasFailure := CaseHasDeliveryFailure(c)
	reason := privacy.SanitizePII(security.RedactEmails(security.CleanSingleLine(rawReason, 240)))
	if !hasFailure {
		if !p.IsAdmin() {
			return ContactRevealResult{}, apiErr(http.StatusForbidden, "forbidden", "contact can only be revealed when a notification has bounced or failed")
		}
		if len([]rune(reason)) < 5 {
			return ContactRevealResult{}, apiErr(http.StatusBadRequest, "validation_error", "provide a reason (at least 5 characters) to reveal contact")
		}
	} else if reason == "" {
		reason = "delivery_failure"
	}
	if d.Notifier == nil {
		return ContactRevealResult{}, apiErr(http.StatusServiceUnavailable, "unavailable", "contact decryption boundary is not configured")
	}
	revealed, err := d.Notifier.RevealContact(ctx, c.TenantID, c.ID, p.IsAdmin() && !hasFailure)
	if err != nil {
		return ContactRevealResult{}, apiErr(http.StatusInternalServerError, "internal", "could not decrypt petitioner contact")
	}
	auditEntry := domain.SecurityAuditLog{
		ID:               repository.NewID(),
		TenantID:         p.TenantID,
		ActorUserID:      p.UserID,
		ActorMaskedEmail: p.MaskedEmail,
		Action:           domain.AuditContactRevealed,
		TargetResourceID: c.ID,
		IPOrSource:       source,
		Reason:           reason,
		Timestamp:        d.now(),
	}
	if err := d.Store.AppendAudit(ctx, auditEntry); err != nil {
		return ContactRevealResult{}, apiErr(http.StatusInternalServerError, "internal", "could not record mandatory audit entry")
	}

	res := ContactRevealResult{
		CaseID:         c.ID,
		RadicadoNumber: c.RadicadoNumber,
		RemitterEmail:  revealed.RemitterEmail,
		RemitterPhone:  revealed.RemitterPhone,
		Reason:         reason,
	}
	windowOpen := c.Status == domain.StatusProposedResolution && c.ConformityDeadline != nil && !d.now().After(*c.ConformityDeadline)
	if windowOpen && ResponseDeliveryFailed(c) {
		confirmURL, objectURL := d.FeedbackURLs(c)
		if confirmURL != "" {
			tok := d.FeedbackToken(c)
			lookupURL := d.Config.PublicSiteURL + "/consulta?radicado=" + url.QueryEscape(c.RadicadoNumber) + "&token=" + url.QueryEscape(tok)
			company := "la organización"
			if t, err := d.Store.GetTenant(ctx, c.TenantID); err == nil && strings.TrimSpace(t.CompanyName) != "" {
				company = security.CleanSingleLine(t.CompanyName, 120)
			}
			res.ConfirmURL = confirmURL
			res.ObjectURL = objectURL
			res.LookupURL = lookupURL
			res.ManualMessage = fmt.Sprintf(
				"Cordial saludo. %s emitió la respuesta oficial a su PQR %s. Tiene hasta el %s para revisar la respuesta y confirmar su conformidad o presentar una objeción:\n\n"+
					"Consultar respuesta y responder:\n%s\n\nConfirmar conformidad:\n%s\n\nPresentar objeción:\n%s",
				company, c.RadicadoNumber, fmtDeadline(c.ConformityDeadline), lookupURL, confirmURL, objectURL,
			)
		}
	}
	return res, nil
}
