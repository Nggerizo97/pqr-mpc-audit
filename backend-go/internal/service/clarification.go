package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/auth"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/repository"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/security"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/sla"
)

// Ley 1755 de 2015, art. 17 (peticiones incompletas): within 10 days of filing
// the organization may ask the petitioner to complete the request; the term to
// answer is suspended until the information arrives; after one month without
// it, the request may be closed for desistimiento tácito.
const ClarificationWindowBusinessDays = 10

func (d *Deps) loadAccessibleCase(ctx context.Context, p auth.Principal, caseID string) (domain.PqrCase, *APIError) {
	c, err := d.Store.GetPqrCase(ctx, p.TenantID, caseID)
	if errors.Is(err, repository.ErrNotFound) || (err == nil && !CanAccessCase(p, c)) {
		return c, apiErr(http.StatusNotFound, "not_found", "case not found")
	}
	if err != nil {
		return c, apiErr(500, "internal", "could not load case")
	}
	return c, nil
}

func (d *Deps) saveCase(ctx context.Context, c *domain.PqrCase, expected domain.CaseStatus) *APIError {
	err := d.Store.UpdatePqrCase(ctx, c, expected)
	if errors.Is(err, repository.ErrConflict) {
		return apiErr(http.StatusConflict, "conflict", "the case changed in the meantime; reload it and try again")
	}
	if err != nil {
		return apiErr(500, "internal", "could not save the case")
	}
	return nil
}

func (d *Deps) notice(ctx context.Context, c domain.PqrCase, kind string) {
	if d.Notifier == nil {
		return
	}
	if err := d.Notifier.SendNotice(ctx, c.TenantID, c.ID, kind); err != nil {
		log.Printf("notice %s for %s not sent: %v", kind, c.ID, err)
	}
}

// RequestClarification pauses the legal term and asks the petitioner to
// complete the request.
func (d *Deps) RequestClarification(ctx context.Context, p auth.Principal, caseID, message, source string) (domain.PqrCase, *APIError) {
	c, e := d.loadAccessibleCase(ctx, p, caseID)
	if e != nil {
		return c, e
	}
	if c.Status != domain.StatusReadyForReview {
		return c, apiErr(http.StatusConflict, "invalid_state", "clarification can only be requested while the case is ready for review (current: "+string(c.Status)+")")
	}
	now := d.now()
	if elapsed := sla.BusinessDaysBetween(c.CreatedAt, now); elapsed > ClarificationWindowBusinessDays {
		return c, apiErr(http.StatusConflict, "clarification_window_closed", fmt.Sprintf(
			"The legal window to ask the petitioner to complete the request (%d business days after filing, Ley 1755 art. 17) has passed. Answer with the information you have; you can still contact the petitioner, but the deadline does not pause.",
			ClarificationWindowBusinessDays))
	}
	msg := security.CleanText(message, 4000)
	if len([]rune(msg)) < 20 {
		return c, apiErr(400, "validation_error", "describe what information the petitioner must provide (at least 20 characters)")
	}
	left := 0
	if c.SlaDeadline != nil {
		if left = sla.BusinessDaysBetween(now, *c.SlaDeadline); left < 0 {
			left = 0
		}
	}
	c.Clarifications = append(c.Clarifications, domain.ClarificationRound{
		Message: msg, RequestedAt: now, RequestedBy: p.MaskedEmail, RespondBy: now.AddDate(0, 1, 0), PausedDaysLeft: left,
	})
	c.Status = domain.StatusAwaitingInfo
	c.BusinessDaysRemaining = left
	if e := d.saveCase(ctx, &c, domain.StatusReadyForReview); e != nil {
		return c, e
	}
	d.AuditAs(ctx, p, domain.AuditClarificationRequested, c.ID, source)
	d.notice(ctx, c, domain.NoticeClarification)
	return c, nil
}

// ClarificationReceived records what the petitioner sent, appends it to the
// case and resumes the legal term with the business days that were left.
func (d *Deps) ClarificationReceived(ctx context.Context, p auth.Principal, caseID, information, source string) (domain.PqrCase, *APIError) {
	c, e := d.loadAccessibleCase(ctx, p, caseID)
	if e != nil {
		return c, e
	}
	if c.Status != domain.StatusAwaitingInfo || len(c.Clarifications) == 0 {
		return c, apiErr(http.StatusConflict, "invalid_state", "the case is not waiting for the petitioner (current: "+string(c.Status)+")")
	}
	info := security.RedactEmails(security.CleanText(information, 20000))
	if len([]rune(info)) < 5 {
		return c, apiErr(400, "validation_error", "paste the information the petitioner sent")
	}
	now := d.now()
	r := &c.Clarifications[len(c.Clarifications)-1]
	r.ReceivedAt, r.ReceivedBy = &now, p.MaskedEmail
	c.RawBody = security.CleanText(c.RawBody+fmt.Sprintf("\n\n--- Información aportada por el peticionario el %s ---\n%s", now.In(sla.Bogota).Format("02/01/2006"), info), 32000)
	// Art. 17: the term resumes the day after the information arrives.
	due := sla.AddBusinessDays(now, r.PausedDaysLeft)
	c.SlaDeadline, c.BusinessDaysRemaining = &due, r.PausedDaysLeft
	c.Status = domain.StatusReadyForReview
	if e := d.saveCase(ctx, &c, domain.StatusAwaitingInfo); e != nil {
		return c, e
	}
	d.AuditAs(ctx, p, domain.AuditClarificationReceived, c.ID, source)
	return c, nil
}

// WithdrawCase closes a case for desistimiento tácito once the one-month
// window to complete it has passed without an answer. A human decides.
func (d *Deps) WithdrawCase(ctx context.Context, p auth.Principal, caseID, source string) (domain.PqrCase, *APIError) {
	c, e := d.loadAccessibleCase(ctx, p, caseID)
	if e != nil {
		return c, e
	}
	if c.Status != domain.StatusAwaitingInfo || len(c.Clarifications) == 0 {
		return c, apiErr(http.StatusConflict, "invalid_state", "only cases waiting for the petitioner can be closed as withdrawn (current: "+string(c.Status)+")")
	}
	now := d.now()
	r := c.Clarifications[len(c.Clarifications)-1]
	if now.Before(r.RespondBy) {
		return c, apiErr(http.StatusConflict, "respond_window_open", "the petitioner has until "+r.RespondBy.In(sla.Bogota).Format("02/01/2006")+" to send the information; the case can be closed as withdrawn after that date")
	}
	c.Status = domain.StatusWithdrawn
	c.ClosedAt, c.ClosedByUserID, c.ClosedByLabel = &now, p.UserID, p.MaskedEmail+" (desistimiento tácito)"
	if e := d.saveCase(ctx, &c, domain.StatusAwaitingInfo); e != nil {
		return c, e
	}
	d.AuditAs(ctx, p, domain.AuditCaseWithdrawn, c.ID, source)
	d.notice(ctx, c, domain.NoticeWithdrawn)
	return c, nil
}
