package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/auth"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/notify"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/repository"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/security"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/sla"
)

var legalTypeES = map[domain.LegalType]string{
	domain.LegalPeticion: "petición", domain.LegalQueja: "queja", domain.LegalReclamo: "reclamo", domain.LegalRecurso: "recurso",
}

func legalNameES(t domain.LegalType) string {
	if n, ok := legalTypeES[t]; ok {
		return n
	}
	return "solicitud"
}

func fmtDateES(c domain.PqrCase, which string) string {
	switch which {
	case "created":
		return c.CreatedAt.In(sla.Bogota).Format("02/01/2006")
	case "due":
		if c.SlaDeadline != nil {
			return c.SlaDeadline.In(sla.Bogota).Format("02/01/2006")
		}
	}
	return "—"
}

// noticeEmail builds the Spanish email for a petitioner notice. ok=false when
// the case is not in a state where that notice makes sense.
func noticeEmail(kind string, c domain.PqrCase, company, name string) (notify.Email, bool) {
	greeting := "Estimado(a) " + name + ":"
	if strings.TrimSpace(name) == "" {
		greeting = "Estimado(a) peticionario(a):"
	}
	tipo := legalNameES(c.LegalType)
	switch kind {
	case domain.NoticeReceipt:
		switch c.Status {
		case domain.StatusReceived, domain.StatusAnalyzing, domain.StatusRejectedSecurity, domain.StatusRejectedIrrelevant:
			return notify.Email{}, false
		}
		due := fmtDateES(c, "due")
		days := ""
		if c.SlaBusinessDays > 0 {
			days = fmt.Sprintf(" (%d días hábiles, Ley 1755 de 2015)", c.SlaBusinessDays)
		}
		return notify.Email{
			Kind:    "REMITTER_RECEIPT",
			Subject: fmt.Sprintf("Radicado %s: recibimos su %s — %s", c.RadicadoNumber, tipo, company),
			Text: fmt.Sprintf("%s\n\n%s recibió su %s el %s.\n\nNúmero de radicado: %s\nAsunto: %s\nFecha máxima de respuesta: %s%s\n\n"+
				"Conserve este número de radicado para cualquier consulta sobre su solicitud.\n\nEste es un mensaje automático de constancia de radicación.",
				greeting, company, tipo, fmtDateES(c, "created"), c.RadicadoNumber, c.Subject, due, days),
		}, true
	case domain.NoticeClarification:
		if c.Status != domain.StatusAwaitingInfo || len(c.Clarifications) == 0 {
			return notify.Email{}, false
		}
		r := c.Clarifications[len(c.Clarifications)-1]
		return notify.Email{
			Kind:    "REMITTER_CLARIFICATION",
			Subject: fmt.Sprintf("Radicado %s: necesitamos información adicional — %s", c.RadicadoNumber, company),
			Text: fmt.Sprintf("%s\n\nPara poder resolver su %s radicada el %s con el número %s, %s necesita que complete la siguiente información:\n\n%s\n\n"+
				"Por favor envíe la información por el mismo canal en que radicó su solicitud, indicando el número de radicado, a más tardar el %s.\n\n"+
				"De acuerdo con el artículo 17 de la Ley 1755 de 2015, el término para responder su solicitud queda suspendido hasta que recibamos la información. "+
				"Si no la recibimos dentro de ese plazo, se entenderá que ha desistido de su solicitud, sin perjuicio de que pueda presentarla nuevamente.",
				greeting, tipo, fmtDateES(c, "created"), c.RadicadoNumber, company, r.Message, r.RespondBy.In(sla.Bogota).Format("02/01/2006")),
		}, true
	case domain.NoticeWithdrawn:
		if c.Status != domain.StatusWithdrawn || len(c.Clarifications) == 0 {
			return notify.Email{}, false
		}
		r := c.Clarifications[len(c.Clarifications)-1]
		return notify.Email{
			Kind:    "REMITTER_WITHDRAWN",
			Subject: fmt.Sprintf("Radicado %s: cierre por desistimiento — %s", c.RadicadoNumber, company),
			Text: fmt.Sprintf("%s\n\nEl %s le solicitamos completar la información de su %s radicada con el número %s. "+
				"Como no la recibimos dentro del plazo de un mes, su solicitud se cerró por desistimiento tácito (artículo 17 de la Ley 1755 de 2015).\n\n"+
				"Puede presentar nuevamente su solicitud en cualquier momento con la información completa.",
				greeting, r.RequestedAt.In(sla.Bogota).Format("02/01/2006"), tipo, c.RadicadoNumber),
		}, true
	}
	return notify.Email{}, false
}

// alreadySent reports whether this notice was delivered before (idempotency for
// retried async invokes). A clarification counts once per round.
func alreadySent(c domain.PqrCase, kind string) bool {
	sent := 0
	for _, n := range c.Notices {
		if n.Kind == kind && n.Status == "SENT" {
			sent++
		}
	}
	if kind == domain.NoticeClarification {
		return sent >= len(c.Clarifications)
	}
	return sent > 0
}

// SendCaseNotice emails the petitioner a receipt, clarification request or
// withdrawal notice and records the outcome on the case. Like
// SendCloseNotifications it is the only place that decrypts the address,
// right before handing it to the mailer.
func (d *Deps) SendCaseNotice(ctx context.Context, tenantID, caseID, kind string) error {
	c, err := d.Store.GetPqrCase(ctx, tenantID, caseID)
	if err != nil {
		return err
	}
	if alreadySent(c, kind) {
		return nil
	}
	tenant, _ := d.Store.GetTenant(ctx, tenantID)
	email, _ := d.PII.Open(ctx, c.RemitterEmailEnc, security.AAD(tenantID, "pqr.remitterEmail"))
	name, _ := d.PII.Open(ctx, c.RemitterNameEnc, security.AAD(tenantID, "pqr.remitterName"))
	msg, ok := noticeEmail(kind, c, tenant.CompanyName, name)
	if !ok {
		return nil // case moved on (or was rejected); nothing to tell the petitioner
	}
	notice := domain.CaseNotice{Kind: kind, At: d.now()}
	retry := false
	if !security.ValidEmail(email) {
		notice.Status, notice.Detail = "SKIPPED_NO_EMAIL", "the request has no valid petitioner email"
	} else {
		msg.To = []string{email}
		if _, err := d.Mailer.Send(ctx, msg); err != nil {
			notice.Status, notice.Detail = "FAILED", notify.Describe(err)
			retry = notify.Retryable(err)
		} else {
			notice.Status = "SENT"
		}
	}
	email, name, msg = "", "", notify.Email{} // plaintext goes out of scope; nothing decrypted is stored

	// Record it without clobbering concurrent changes (staff may act meanwhile).
	for i := 0; i < 3; i++ {
		cur, err := d.Store.GetPqrCase(ctx, tenantID, caseID)
		if err != nil {
			return err
		}
		cur.Notices = append(cur.Notices, notice)
		err = d.Store.UpdatePqrCase(ctx, &cur, cur.Status)
		if !errors.Is(err, repository.ErrConflict) {
			if err != nil {
				log.Printf("notice: could not record %s for %s: %v", kind, caseID, err)
			}
			break
		}
	}
	if notice.Status == "FAILED" && retry { // transient: let the async invoke retry
		return fmt.Errorf("notice %s for %s: %s", kind, caseID, notice.Detail)
	}
	return nil
}

// ResendNotice sends a petitioner notice again after a failure (for example
// once the SES sender is verified). A notice that was delivered is not resent.
func (d *Deps) ResendNotice(ctx context.Context, p auth.Principal, caseID, kind string) (domain.PqrCase, *APIError) {
	c, e := d.loadAccessibleCase(ctx, p, caseID)
	if e != nil {
		return c, e
	}
	switch kind {
	case domain.NoticeReceipt, domain.NoticeClarification, domain.NoticeWithdrawn:
	default:
		return c, apiErr(400, "validation_error", "unknown notice")
	}
	if alreadySent(c, kind) {
		return c, apiErr(409, "already_sent", "this email was already delivered")
	}
	if _, ok := noticeEmail(kind, c, "", ""); !ok {
		return c, apiErr(409, "invalid_state", "this email does not apply to the case in its current state")
	}
	if d.Notifier == nil {
		return c, apiErr(503, "unavailable", "email delivery is not configured")
	}
	if err := d.Notifier.SendNotice(ctx, c.TenantID, c.ID, kind); err != nil {
		log.Printf("resend %s for %s: %v", kind, c.ID, err)
	}
	c, _ = d.Store.GetPqrCase(ctx, c.TenantID, c.ID) // in-process delivery may have recorded the outcome
	return c, nil
}

// ResendCloseNotifications retries the response and audit emails of a closed
// case when none were delivered. Partial deliveries are not resent (no duplicates).
func (d *Deps) ResendCloseNotifications(ctx context.Context, p auth.Principal, caseID string) (domain.PqrCase, *APIError) {
	c, e := d.loadAccessibleCase(ctx, p, caseID)
	if e != nil {
		return c, e
	}
	// Resendable: every email failed, or the result was never recorded (stuck
	// "QUEUED" for over 2 minutes, e.g. lost before versioned saves existed).
	stuck := c.NotificationStatus == "QUEUED" && c.NotifiedAt == nil && c.ClosedAt != nil && d.now().Sub(*c.ClosedAt) > 2*time.Minute
	if c.Status != domain.StatusClosed || (c.NotificationStatus != "FAILED" && !stuck) {
		return c, apiErr(409, "invalid_state", "only closed cases whose emails all failed (or never reported back) can be resent")
	}
	c.NotifiedAt, c.NotificationStatus = nil, "QUEUED"
	if e := d.saveCase(ctx, &c, domain.StatusClosed); e != nil {
		return c, e
	}
	if d.Notifier != nil {
		if _, err := d.Notifier.Notify(ctx, c.TenantID, c.ID); err != nil {
			log.Printf("resend close emails for %s: %v", c.ID, err)
		}
	}
	c, _ = d.Store.GetPqrCase(ctx, c.TenantID, c.ID)
	return c, nil
}
