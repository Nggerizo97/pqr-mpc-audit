package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/ai"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/auth"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/notify"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/repository"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/security"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/sla"
)

// NotificationResult reports close-out delivery (recipients masked).
type NotificationResult struct {
	Status string        `json:"status"` // SENT | PARTIAL | FAILED | QUEUED
	Emails []notify.Sent `json:"emails"`
	Errors []string      `json:"errors"`
}

// CloseResult is returned after Approve & Close.
type CloseResult struct {
	Case         domain.PqrCase     `json:"case"`
	Notification NotificationResult `json:"notification"`
}

// CanAccessCase enforces RBAC: admins see every case of their tenant;
// specialists only cases routed (with any weight) to their own area.
func CanAccessCase(p auth.Principal, c domain.PqrCase) bool {
	if c.TenantID != p.TenantID {
		return false
	}
	if p.IsAdmin() {
		return true
	}
	if c.Status == domain.StatusRejectedIrrelevant { // never in specialist queues
		return false
	}
	return p.Role == domain.RoleSpecialist && p.AreaID != "" && c.RoutedTo(p.AreaID)
}

// ApproveAndClose is the only path that closes a case and triggers email. It
// requires an authenticated human with access to the case; the conditional
// status transition makes double-clicks and retries safe.
func (d *Deps) ApproveAndClose(ctx context.Context, p auth.Principal, caseID, finalResponse, source string) (CloseResult, *APIError) {
	c, err := d.Store.GetPqrCase(ctx, p.TenantID, caseID)
	if errors.Is(err, repository.ErrNotFound) || (err == nil && !CanAccessCase(p, c)) {
		return CloseResult{}, apiErr(http.StatusNotFound, "not_found", "case not found")
	}
	if err != nil {
		return CloseResult{}, apiErr(500, "internal", "could not load case")
	}
	if c.Status != domain.StatusReadyForReview {
		return CloseResult{}, apiErr(http.StatusConflict, "invalid_state", "only READY_FOR_REVIEW cases can be approved (current: "+string(c.Status)+")")
	}
	final := security.CleanText(finalResponse, 10000)
	if final == "" {
		final = c.DraftResponse
	}
	if len(final) < 20 {
		return CloseResult{}, apiErr(400, "validation_error", "final response is too short")
	}
	now := d.now()
	c.FinalResponse, c.Status, c.ClosedAt = final, domain.StatusClosed, &now
	c.ClosedByUserID, c.ClosedByLabel = p.UserID, ActorLabel(p.Role, p.UserID)
	c.AuditReportKey = fmt.Sprintf("tenants/%s/audit/%s.json", p.TenantID, c.ID)
	c.NotificationStatus = "QUEUED"
	if c.SlaDeadline != nil {
		c.BusinessDaysRemaining = sla.BusinessDaysBetween(now, *c.SlaDeadline)
	}
	if err := d.Store.UpdatePqrCase(ctx, &c, domain.StatusReadyForReview); err != nil {
		if errors.Is(err, repository.ErrConflict) {
			return CloseResult{}, apiErr(http.StatusConflict, "invalid_state", "case was already closed")
		}
		return CloseResult{}, apiErr(500, "internal", "could not close case")
	}
	d.AuditAs(ctx, p, domain.AuditPqrApproved, c.ID, source)

	res := CloseResult{Case: c, Notification: NotificationResult{Status: "QUEUED", Emails: []notify.Sent{}, Errors: []string{}}}
	if d.Notifier != nil {
		n, err := d.Notifier.Notify(ctx, p.TenantID, c.ID)
		if err != nil {
			n = NotificationResult{Status: "FAILED", Errors: []string{err.Error()}}
		}
		res.Notification = n
		if updated, err := d.Store.GetPqrCase(ctx, p.TenantID, c.ID); err == nil {
			res.Case = updated
		}
	}
	return res, nil
}

// SendCloseNotifications is the pqr-close-notifier worker. It is the only code
// path that decrypts remitter and specialist emails, and it does so right
// before handing them to the mailer. It is idempotent (NotifiedAt guard).
func (d *Deps) SendCloseNotifications(ctx context.Context, tenantID, caseID string) (NotificationResult, error) {
	res := NotificationResult{Emails: []notify.Sent{}, Errors: []string{}}
	c, err := d.Store.GetPqrCase(ctx, tenantID, caseID)
	if err != nil {
		return res, err
	}
	if c.Status != domain.StatusClosed {
		return res, fmt.Errorf("case %s is not closed", caseID)
	}
	if c.NotifiedAt != nil {
		res.Status = c.NotificationStatus
		return res, nil
	}
	tenant, _ := d.Store.GetTenant(ctx, tenantID)
	areas, _ := d.Store.ListAreas(ctx, tenantID)
	byID := map[string]domain.DepartmentArea{}
	for _, a := range areas {
		byID[a.ID] = a
	}

	remitterEmail, err1 := d.PII.Open(ctx, c.RemitterEmailEnc, security.AAD(tenantID, "pqr.remitterEmail"))
	remitterName, err2 := d.PII.Open(ctx, c.RemitterNameEnc, security.AAD(tenantID, "pqr.remitterName"))
	if err1 != nil || err2 != nil {
		res.Errors = append(res.Errors, "REMITTER_DECRYPT_FAILED")
	}
	var specialists, routed []string
	for _, r := range c.AreaRouting {
		routed = append(routed, fmt.Sprintf("%s %d%%", r.Area, r.Weight))
		if a, ok := byID[r.AreaID]; ok && a.SpecialistEmailEnc != "" {
			e, err := d.PII.Open(ctx, a.SpecialistEmailEnc, security.AAD(tenantID, "area.specialistEmail"))
			if err == nil && security.ValidEmail(e) {
				specialists = append(specialists, e)
			} else {
				res.Errors = append(res.Errors, "SPECIALIST_DECRYPT_FAILED:"+a.ID)
			}
		}
	}

	company := tenant.CompanyName
	letter := strings.ReplaceAll(c.FinalResponse, ai.RemitterPlaceholder, remitterName)
	deadline := "n/a"
	if c.SlaDeadline != nil {
		deadline = c.SlaDeadline.In(sla.Bogota).Format("2006-01-02 15:04 MST")
	}
	closedAt := d.now()
	if c.ClosedAt != nil {
		closedAt = *c.ClosedAt
	}
	mails := []notify.Email{}
	if remitterEmail != "" {
		mails = append(mails, notify.Email{
			Kind: "REMITTER_RESPONSE", To: []string{remitterEmail},
			Subject: fmt.Sprintf("Respuesta a su PQR %s — %s", c.RadicadoNumber, company),
			Text:    letter + "\n\n---\nRadicado: " + c.RadicadoNumber + "\nEsta respuesta fue revisada y aprobada por un especialista de " + company + ".",
		})
	}
	if len(specialists) > 0 {
		mails = append(mails, notify.Email{
			Kind: "SPECIALIST_AUDIT", To: specialists,
			Subject: fmt.Sprintf("[Auditoría] PQR %s cerrada por %s", c.RadicadoNumber, c.ClosedByLabel),
			Text: fmt.Sprintf("Caso %s (%s) cerrado el %s por %s.\nRemitente: %s <%s>\nEnrutamiento: %s\nVencimiento legal: %s (días hábiles restantes al cierre: %d)\nReporte de auditoría: %s\n\nRespuesta enviada (nombre del remitente omitido):\n%s",
				c.RadicadoNumber, c.LegalType, closedAt.In(sla.Bogota).Format("2006-01-02 15:04"), c.ClosedByLabel,
				c.RemitterNameMasked, c.RemitterEmailMasked, strings.Join(routed, ", "), deadline, c.BusinessDaysRemaining, c.AuditReportKey, c.FinalResponse),
		})
	}
	for _, e := range mails {
		sent, err := d.Mailer.Send(ctx, e)
		if err != nil {
			res.Errors = append(res.Errors, e.Kind+": "+notify.Describe(err))
			continue
		}
		res.Emails = append(res.Emails, sent)
	}
	// Plaintext copies go out of scope here; nothing decrypted is persisted.
	remitterEmail, remitterName, letter, specialists = "", "", "", nil

	switch {
	case len(res.Emails) == len(mails) && len(res.Errors) == 0:
		res.Status = "SENT"
	case len(res.Emails) > 0:
		res.Status = "PARTIAL"
	default:
		res.Status = "FAILED"
	}

	traces, _ := d.Store.ListMcpTraces(ctx, tenantID, c.ID)
	report, _ := json.MarshalIndent(map[string]any{
		"case": auditCaseView(c), "mcpTraces": traces, "emails": res.Emails, "emailErrors": res.Errors, "generatedAt": d.now(),
	}, "", "  ")
	if err := d.Blob.Put(ctx, c.AuditReportKey, "application/json", report); err != nil {
		log.Printf("close: audit archive failed for %s: %v", c.ID, err)
		res.Errors = append(res.Errors, "AUDIT_ARCHIVE_FAILED")
	}
	now := d.now()
	// Record the outcome; if another writer (e.g. a receipt resend) saved the case
	// meanwhile, re-read it and apply only our fields so neither change is lost.
	for i := 0; i < 5; i++ {
		c.NotifiedAt, c.NotificationStatus = &now, res.Status
		err := d.Store.UpdatePqrCase(ctx, &c, domain.StatusClosed)
		if !errors.Is(err, repository.ErrConflict) {
			if err != nil {
				log.Printf("close: could not record notification status for %s: %v", c.ID, err)
			}
			break
		}
		if c, err = d.Store.GetPqrCase(ctx, tenantID, caseID); err != nil {
			log.Printf("close: reload %s: %v", caseID, err)
			break
		}
	}
	return res, nil
}

// auditCaseView is the archived case: masked identity only, no ciphertext.
func auditCaseView(c domain.PqrCase) map[string]any {
	return map[string]any{
		"id": c.ID, "radicadoNumber": c.RadicadoNumber, "status": c.Status, "legalType": c.LegalType,
		"remitterNameMasked": c.RemitterNameMasked, "remitterEmailMasked": c.RemitterEmailMasked, "customerRef": c.CustomerRef,
		"subject": c.Subject, "areaRouting": c.AreaRouting, "slaDeadline": c.SlaDeadline, "slaBusinessDays": c.SlaBusinessDays,
		"aiSummary": c.AiSummary, "finalResponse": c.FinalResponse, "securityFlags": c.SecurityFlags,
		"closedByUserId": c.ClosedByUserID, "closedByLabel": c.ClosedByLabel, "createdAt": c.CreatedAt, "closedAt": c.ClosedAt,
	}
}
