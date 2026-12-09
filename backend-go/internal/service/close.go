package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/notify"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/repository"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/security"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/sla"
)

// CloseResult is returned after Approve & Close.
type CloseResult struct {
	Case   domain.PqrCase `json:"case"`
	Emails []notify.Sent  `json:"emails"`
	Errors []string       `json:"errors"`
}

// ApproveAndClose is the only path that sends email or closes a case. It must
// be reached by an authenticated human (Cognito / dev session), never by MCP
// tools or model output. The conditional status transition makes double-clicks
// and retries safe: only one caller can move READY_FOR_REVIEW → CLOSED.
func (d *Deps) ApproveAndClose(ctx context.Context, tenantID, caseID, finalResponse, approver string) (CloseResult, *APIError) {
	c, err := d.Store.GetPqrCase(ctx, tenantID, caseID)
	if errors.Is(err, repository.ErrNotFound) {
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
	tenant, _ := d.Store.GetTenant(ctx, tenantID)
	areas, _ := d.Store.ListAreas(ctx, tenantID)

	now := d.now()
	c.FinalResponse, c.Status, c.ClosedAt, c.ClosedBy = final, domain.StatusClosed, &now, approver
	c.AuditReportKey = fmt.Sprintf("tenants/%s/audit/%s.json", tenantID, c.ID)
	c.BusinessDaysRemaining = 0
	if c.SlaDeadline != nil {
		c.BusinessDaysRemaining = sla.BusinessDaysBetween(now, *c.SlaDeadline)
	}
	if err := d.Store.UpdatePqrCase(ctx, c, domain.StatusReadyForReview); err != nil {
		if errors.Is(err, repository.ErrConflict) {
			return CloseResult{}, apiErr(http.StatusConflict, "invalid_state", "case was already closed")
		}
		return CloseResult{}, apiErr(500, "internal", "could not close case")
	}

	res := CloseResult{Case: c, Errors: []string{}}
	company := tenant.CompanyName
	remitter := notify.Email{
		Kind: "REMITTER_RESPONSE", To: []string{c.RemitterEmail},
		Subject: fmt.Sprintf("Respuesta a su PQR %s — %s", c.RadicadoNumber, company),
		Text:    final + "\n\n---\nRadicado: " + c.RadicadoNumber + "\nEste mensaje fue revisado y aprobado por un especialista de " + company + ".",
	}
	var specialists []string
	var routed []string
	byID := map[string]domain.DepartmentArea{}
	for _, a := range areas {
		byID[a.ID] = a
	}
	for _, r := range c.AreaRouting {
		if a, ok := byID[r.AreaID]; ok && security.ValidEmail(a.SpecialistEmail) {
			specialists = append(specialists, a.SpecialistEmail)
		}
		routed = append(routed, fmt.Sprintf("%s %d%%", r.Area, r.Weight))
	}
	deadline := "n/a"
	if c.SlaDeadline != nil {
		deadline = c.SlaDeadline.In(sla.Bogota).Format("2006-01-02 15:04 MST")
	}
	audit := notify.Email{
		Kind: "SPECIALIST_AUDIT", To: specialists,
		Subject: fmt.Sprintf("[Auditoría] PQR %s cerrada por %s", c.RadicadoNumber, approver),
		Text: fmt.Sprintf("Caso %s (%s) cerrado el %s por %s.\nRemitente: %s <%s>\nEnrutamiento: %s\nVencimiento legal: %s (días hábiles restantes al cierre: %d)\nReporte de auditoría: %s\n\nRespuesta enviada:\n%s",
			c.RadicadoNumber, c.LegalType, now.In(sla.Bogota).Format("2006-01-02 15:04"), approver, c.RemitterName, c.RemitterEmail,
			strings.Join(routed, ", "), deadline, c.BusinessDaysRemaining, c.AuditReportKey, final),
	}
	for _, e := range []notify.Email{remitter, audit} {
		if len(e.To) == 0 {
			continue
		}
		sent, err := d.Mailer.Send(ctx, e)
		if err != nil {
			res.Errors = append(res.Errors, e.Kind+": "+err.Error())
			continue
		}
		res.Emails = append(res.Emails, sent)
	}

	traces, _ := d.Store.ListMcpTraces(ctx, tenantID, c.ID)
	report, _ := json.MarshalIndent(map[string]any{
		"case": c, "mcpTraces": traces, "emails": res.Emails, "emailErrors": res.Errors, "approvedBy": approver, "generatedAt": now,
	}, "", "  ")
	if err := d.Blob.Put(ctx, c.AuditReportKey, "application/json", report); err != nil {
		log.Printf("close: audit archive failed for %s: %v", c.ID, err)
		res.Errors = append(res.Errors, "AUDIT_ARCHIVE: "+err.Error())
	}
	return res, nil
}
