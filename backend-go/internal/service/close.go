package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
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

// ApproveAndClose approves the response a human reviewed and sends it. It no
// longer closes the case: the case moves to PROPOSED_RESOLUTION, the legal SLA
// clock stops (the response was issued) and the petitioner gets a conformity
// window of domain.ConformityWindowBusinessDays to confirm or object. It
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
	deadline := sla.AddBusinessDays(now, domain.ConformityWindowBusinessDays)
	c.FinalResponse, c.DraftResponse = final, final
	c.ProposedAt, c.ConformityDeadline = &now, &deadline
	c.ClosedByUserID, c.ClosedByLabel = p.UserID, ActorLabel(p.Role, p.UserID) // the approver
	c.AuditReportKey = fmt.Sprintf("tenants/%s/audit/%s.json", p.TenantID, c.ID)
	c.NotifiedAt, c.NotificationStatus = nil, "QUEUED"
	if c.SlaDeadline != nil { // frozen from here on: the response was issued within this many days
		c.BusinessDaysRemaining = sla.BusinessDaysBetween(now, *c.SlaDeadline)
	}
	if e := d.transition(ctx, &c, domain.StatusProposedResolution); e != nil {
		if e.Code == "conflict" {
			return CloseResult{}, apiErr(http.StatusConflict, "invalid_state", "case was already approved")
		}
		return CloseResult{}, e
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
	var origClosure string
	var origReopen int
	claimed := false
	for i := 0; i < 3; i++ {
		if !c.Status.ResponseIssued() || c.FinalResponse == "" {
			return res, fmt.Errorf("case %s has no issued response (status %s)", caseID, c.Status)
		}
		if c.NotifiedAt != nil || c.NotificationStatus == "SENDING" {
			res.Status = c.NotificationStatus
			return res, nil
		}
		origClosure, origReopen = c.ClosureReason, c.ReopenCount
		c.NotificationStatus = "SENDING"
		err = d.Store.UpdatePqrCase(ctx, &c, c.Status)
		if err == nil {
			claimed = true
			break
		}
		if !errors.Is(err, repository.ErrConflict) {
			return res, err
		}
		if c, err = d.Store.GetPqrCase(ctx, tenantID, caseID); err != nil {
			return res, err
		}
	}
	if !claimed {
		res.Status = c.NotificationStatus
		return res, nil
	}
	tenant, _ := d.Store.GetTenant(ctx, tenantID)
	areas, _ := d.Store.ListAreas(ctx, tenantID)
	byID := map[string]domain.DepartmentArea{}
	for _, a := range areas {
		byID[a.ID] = a
	}

	// Anonymous petitions (or no email given) have no address: the response is
	// published on the lookup portal instead, and that is not a delivery failure.
	anonymous := c.IsAnonymous || c.RemitterEmailEnc == ""
	var remitterEmail, remitterName string
	if !anonymous {
		var err1, err2 error
		remitterEmail, err1 = d.PII.Open(ctx, c.RemitterEmailEnc, security.AAD(tenantID, "pqr.remitterEmail"))
		if c.RemitterNameEnc != "" {
			remitterName, err2 = d.PII.Open(ctx, c.RemitterNameEnc, security.AAD(tenantID, "pqr.remitterName"))
		}
		if err1 != nil || err2 != nil {
			res.Errors = append(res.Errors, "REMITTER_DECRYPT_FAILED")
		}
	}
	if strings.TrimSpace(remitterName) == "" {
		remitterName = "Peticionario(a)"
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
	deadline := "n/a"
	if c.SlaDeadline != nil {
		deadline = c.SlaDeadline.In(sla.Bogota).Format("2006-01-02 15:04 MST")
	}
	issuedAt := d.now()
	if c.ProposedAt != nil {
		issuedAt = *c.ProposedAt
	}
	if c.ClosureReason == domain.ClosureSecondReview && c.ClosedAt != nil {
		issuedAt = *c.ClosedAt
	}
	mails := []notify.Email{}
	if anonymous {
		log.Printf("close-notifier: case=%s notice=ANONYMOUS_SKIP_REMITTER_EMAIL", c.ID)
	} else if remitterEmail != "" {
		m := d.responseEmail(c, company, remitterName)
		m.To = []string{remitterEmail}
		mails = append(mails, m)
	}
	if len(specialists) > 0 {
		what := "respuesta propuesta (ventana de conformidad abierta)"
		if c.ClosureReason == domain.ClosureSecondReview {
			what = "respuesta complementaria de segunda revisión (caso cerrado)"
		} else if c.Status == domain.StatusClosed {
			what = "caso cerrado"
		}
		petitioner := c.RemitterNameMasked + " <" + c.RemitterEmailMasked + ">"
		if anonymous {
			petitioner = "anónimo / sin correo (respuesta publicada en el portal de consulta)"
		}
		mails = append(mails, notify.Email{
			Kind: "SPECIALIST_AUDIT", To: specialists,
			Subject: fmt.Sprintf("[Auditoría] PQR %s: %s — %s", c.RadicadoNumber, what, c.ClosedByLabel),
			Text: fmt.Sprintf("Caso %s (%s): %s, emitida el %s por %s.\nRemitente: %s\nEnrutamiento: %s\nVencimiento legal: %s (días hábiles restantes al emitir la respuesta: %d)\nVentana de conformidad hasta: %s\nObjeciones del peticionario: %d\nReporte de auditoría: %s\n\nRespuesta enviada (nombre del remitente omitido):\n%s\n\n---\nPreferencias de notificación: este buzón recibe copias operativas del área asignada. Un administrador del espacio de trabajo puede actualizar o retirar este correo en Configuración -> Áreas de enrutamiento.",
				c.RadicadoNumber, c.LegalType, what, issuedAt.In(sla.Bogota).Format("2006-01-02 15:04"), c.ClosedByLabel,
				petitioner, strings.Join(routed, ", "), deadline, c.BusinessDaysRemaining, fmtDeadline(c.ConformityDeadline), c.ReopenCount,
				c.AuditReportKey, notify.MarkdownToText(c.FinalResponse)),
		})
	}
	mailer, suppressed := d.mailerFor(tenant), d.emailSuppressed(tenant)
	remitterFailed := false
	for _, e := range mails {
		e.Tags = notify.CaseTags(c.TenantID, c.ID, e.Kind)
		sent, err := mailer.Send(ctx, e)
		if err != nil {
			res.Errors = append(res.Errors, e.Kind+": "+notify.Describe(err))
			if e.Kind == "REMITTER_RESPONSE" {
				remitterFailed = true
			}
			continue
		}
		res.Emails = append(res.Emails, sent)
	}
	if !anonymous && remitterEmail == "" {
		remitterFailed = true
	}
	// Plaintext copies go out of scope here; nothing decrypted is persisted.
	remitterEmail, remitterName, specialists = "", "", nil

	switch {
	case suppressed && len(res.Errors) == 0:
		res.Status = NoticeSkippedSandbox // built and archived for the audit, never handed to SES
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
	// Abort if the case transitioned to OBJECTED or a new review phase meanwhile.
	for i := 0; i < 5; i++ {
		if !c.Status.ResponseIssued() || c.ReopenCount != origReopen ||
			(c.ClosureReason == domain.ClosureSecondReview) != (origClosure == domain.ClosureSecondReview) {
			break
		}
		c.NotifiedAt, c.NotificationStatus = &now, res.Status
		err := d.Store.UpdatePqrCase(ctx, &c, c.Status)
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
	if !anonymous && (suppressed || remitterFailed) {
		d.recordSmsFallbackIfNeeded(ctx, c, suppressed)
	}
	return res, nil
}

// auditCaseView is the archived case: masked identity only, no ciphertext.
func auditCaseView(c domain.PqrCase) map[string]any {
	return map[string]any{
		"id": c.ID, "radicadoNumber": c.RadicadoNumber, "status": c.Status, "legalType": c.LegalType,
		"remitterNameMasked": c.RemitterNameMasked, "remitterEmailMasked": c.RemitterEmailMasked,
		"remitterPhoneMasked": c.RemitterPhoneMasked, "customerRef": c.CustomerRef,
		"subject": c.Subject, "areaRouting": c.AreaRouting, "slaDeadline": c.SlaDeadline, "slaBusinessDays": c.SlaBusinessDays,
		"aiSummary": c.AiSummary, "finalResponse": c.FinalResponse, "securityFlags": c.SecurityFlags,
		"closedByUserId": c.ClosedByUserID, "closedByLabel": c.ClosedByLabel, "createdAt": c.CreatedAt, "closedAt": c.ClosedAt,
		"isAnonymous": c.IsAnonymous, "proposedAt": c.ProposedAt, "conformityDeadline": c.ConformityDeadline,
		"reopenCount": c.ReopenCount, "objectionReason": c.ObjectionReason, "objectedAt": c.ObjectedAt,
		"secondReviewCompleted": c.SecondReviewCompleted, "priorResponses": c.PriorResponses, "closureReason": c.ClosureReason,
	}
}

// responseEmail builds the petitioner's response email: the approved Markdown
// rendered as clean HTML plus a plain-text part without markup and, while the
// conformity window is open, the two follow-up links. Untrusted remitterName
// is substituted only AFTER Markdown rendering and HTML-escaped so petitioner-
// supplied names cannot inject HTML tags, Markdown headings, or phishing links.
func (d *Deps) responseEmail(c domain.PqrCase, company, remitterName string) notify.Email {
	safeName := security.CleanSingleLine(remitterName, 120)
	if safeName == "" {
		safeName = "Peticionario(a)"
	}
	safeCompany := security.CleanSingleLine(company, 120)
	subject := fmt.Sprintf("Respuesta a su PQR %s — %s", c.RadicadoNumber, safeCompany)
	footer := "Radicado: " + c.RadicadoNumber + "\nEsta respuesta fue revisada y aprobada por un especialista de " + safeCompany + "."
	var actions []notify.Action
	switch {
	case c.ClosureReason == domain.ClosureSecondReview:
		subject = fmt.Sprintf("Respuesta complementaria a su PQR %s — %s", c.RadicadoNumber, safeCompany)
		footer += "\nEsta respuesta complementaria atiende la inconformidad que usted manifestó y cierra el trámite de su solicitud."
	case c.Status == domain.StatusProposedResolution:
		confirm, object := d.FeedbackURLs(c)
		if confirm != "" {
			actions = []notify.Action{
				{Label: "Confirmar conformidad y cerrar el caso", URL: confirm, Color: "#059669"},
				{Label: "Presentar objeción / Solicitar aclaración", URL: object, Color: "#b45309"},
			}
			footer += fmt.Sprintf("\nTiene hasta el %s para confirmar su conformidad o presentar una objeción. Si no recibimos respuesta en ese plazo, el caso se cerrará.",
				fmtDeadline(c.ConformityDeadline))
		}
	}
	footer += "\nNotificación transaccional obligatoria sobre su PQR (Ley 1755 de 2015). Para ejercer derechos de Habeas Data (Ley 1581 de 2012), contacte directamente a " + safeCompany + "."
	text := strings.ReplaceAll(notify.MarkdownToText(c.FinalResponse), ai.RemitterPlaceholder, safeName)
	for _, a := range actions {
		text += "\n\n" + a.Label + ":\n" + a.URL
	}
	text += "\n\n---\n" + footer
	bodyHTML := strings.ReplaceAll(notify.MarkdownToHTML(c.FinalResponse), ai.RemitterPlaceholder, html.EscapeString(safeName))
	return notify.Email{
		Kind: "REMITTER_RESPONSE", Subject: subject, Text: text,
		HTML: notify.Layout(subject, bodyHTML, actions, footer),
	}
}
