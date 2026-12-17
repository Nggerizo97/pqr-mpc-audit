package service

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/notify"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/repository"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/security"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/sla"
)

// SLA reminder thresholds, least to most severe.
const (
	SlaWarning3D = "WARNING_3D" // <= 3 business days left
	SlaUrgent1D  = "URGENT_1D"  // <= 1 business day left (due today or tomorrow)
	SlaOverdue   = "OVERDUE"    // the deadline has passed
)

var slaLevels = []string{SlaWarning3D, SlaUrgent1D, SlaOverdue}

// NoticeSlaPrefix marks department SLA reminders among CaseNotice kinds ("SLA_URGENT_1D").
const NoticeSlaPrefix = "SLA_"

// NoticeSkippedSandbox records a delivery deliberately not made in a demo
// workspace (the built-in sandbox or one listed in Config.DemoWorkspaceNITs).
// The value keeps its original name so existing records still read correctly.
const NoticeSkippedSandbox = "SKIPPED_SANDBOX"

// emailSuppressed reports whether a workspace's case emails must never reach SES.
func (d *Deps) emailSuppressed(t domain.Tenant) bool {
	if t.NitKey == "" {
		return false
	}
	if t.NitKey == repository.NitKey(SandboxNIT) {
		return true
	}
	for _, k := range d.Config.DemoWorkspaceNITs { // either side may include the DIAN check digit
		if k == t.NitKey || k == t.NitKey[:len(t.NitKey)-1] || (k != "" && k[:len(k)-1] == t.NitKey) {
			return true
		}
	}
	return false
}

// mailerFor returns the tenant's mailer: SuppressedMailer for demo workspaces.
func (d *Deps) mailerFor(t domain.Tenant) notify.Mailer {
	if d.emailSuppressed(t) {
		return notify.SuppressedMailer{}
	}
	return d.Mailer
}

// SlaCheck is the reminder a case needs now.
type SlaCheck struct {
	Level     string
	Key       string   // Level, prefixed "R<n>_" in objection round n
	Blockers  []string // more severe keys of the same round: if claimed, this one is moot
	Due       time.Time
	Remaining int // Colombian business days until Due (0 = due today; negative when overdue)
}

// slaDue is the deadline a reminder tracks. An objection is reviewed against the
// statutory term of its procedure counted again from the objection (an internal
// reminder basis: the original term was already met by the proposed response).
func slaDue(c domain.SlaCandidate) (time.Time, bool) {
	if c.Status == domain.StatusObjected {
		if c.ObjectedAt == nil {
			return time.Time{}, false
		}
		return sla.ComputeDeadline(*c.ObjectedAt, c.LegalType, 0).DueAt, true
	}
	if c.SlaDeadline != nil {
		return *c.SlaDeadline, true
	}
	return sla.ComputeDeadline(c.CreatedAt, c.LegalType, 0).DueAt, true // not classified yet: general term
}

// SlaLevel returns the reminder threshold a case has reached at now, if any.
func SlaLevel(c domain.SlaCandidate, now time.Time) (SlaCheck, bool) {
	if !c.Status.SlaActionable() {
		return SlaCheck{}, false
	}
	due, ok := slaDue(c)
	if !ok {
		return SlaCheck{}, false
	}
	chk := SlaCheck{Due: due, Remaining: sla.BusinessDaysBetween(now, due)}
	switch {
	case now.After(due):
		chk.Level = SlaOverdue
	case chk.Remaining <= 1:
		chk.Level = SlaUrgent1D
	case chk.Remaining <= 3:
		chk.Level = SlaWarning3D
	default:
		return SlaCheck{}, false
	}
	prefix := ""
	if c.Status == domain.StatusObjected {
		prefix = "R" + strconv.Itoa(max(c.ReopenCount, 1)) + "_"
	}
	chk.Key = prefix + chk.Level
	for i, l := range slaLevels {
		if l == chk.Level {
			for _, more := range slaLevels[i+1:] {
				chk.Blockers = append(chk.Blockers, prefix+more)
			}
		}
	}
	return chk, true
}

// SlaRunResult summarizes one scheduled run (counts only).
type SlaRunResult struct {
	Scanned, Due, Claimed, AlreadySent, Errors int
	SkippedHoliday                             bool
}

// RunSlaAlerts claims every reminder that is due and asks pqr-close-notifier
// (the only PII reader) to email the department. The claim is a conditional
// write, so retries, overlapping runs and manual re-runs never send the same
// threshold twice. Runs on non-business days do nothing (no deadline moves).
func (d *Deps) RunSlaAlerts(ctx context.Context) (SlaRunResult, error) {
	var r SlaRunResult
	now := d.now()
	if !sla.IsBusinessDay(now) {
		r.SkippedHoliday = true
		return r, nil
	}
	cands, err := d.Store.ListSlaCandidates(ctx)
	if err != nil {
		return r, err
	}
	r.Scanned = len(cands)
	for _, c := range cands {
		chk, ok := SlaLevel(c, now)
		if !ok {
			continue
		}
		r.Due++
		if containsAny(c.SlaAlertsSent, append([]string{chk.Key}, chk.Blockers...)) {
			r.AlreadySent++
			continue
		}
		err := d.Store.ClaimSlaAlert(ctx, c.TenantID, c.ID, c.Status, chk.Key, chk.Blockers)
		switch {
		case errors.Is(err, repository.ErrConflict): // claimed by another run, or the case moved on
			r.AlreadySent++
			continue
		case err != nil:
			r.Errors++
			log.Printf("sla-alerter: claim failed case_id=%s threshold=%s: %v", c.ID, chk.Key, err)
			continue
		}
		r.Claimed++
		if d.Notifier != nil {
			if err := d.Notifier.SendNotice(ctx, c.TenantID, c.ID, NoticeSlaPrefix+chk.Key); err != nil {
				r.Errors++
				log.Printf("sla-alerter: dispatch failed case_id=%s threshold=%s: %v", c.ID, chk.Key, err)
			}
		}
		log.Printf("sla-alerter: case_id=%s radicado=%s threshold=%s department=%s remaining_bd=%d",
			c.ID, c.RadicadoNumber, chk.Key, c.PrimaryAreaID, chk.Remaining)
	}
	return r, nil
}

func containsAny(set, keys []string) bool {
	for _, k := range keys {
		for _, s := range set {
			if s == k {
				return true
			}
		}
	}
	return false
}

// slaLevelOf extracts the threshold from a notice kind ("SLA_R1_OVERDUE" -> "OVERDUE").
func slaLevelOf(kind string) (string, bool) {
	key := strings.TrimPrefix(kind, NoticeSlaPrefix)
	for _, l := range slaLevels {
		if key == l || (strings.HasPrefix(key, "R") && strings.HasSuffix(key, "_"+l)) {
			return l, true
		}
	}
	return "", false
}

var statusES = map[domain.CaseStatus]string{
	domain.StatusReceived: "Recibida", domain.StatusAnalyzing: "En análisis", domain.StatusReadyForReview: "Lista para revisión",
	domain.StatusObjected: "Objetada (2.ª revisión pendiente)",
}

// slaAlertEmail builds the department reminder. It carries no personal data:
// radicado, procedure, status, remaining business days and a console link only
// (never the subject, body or petitioner identity).
func slaAlertEmail(c domain.PqrCase, chk SlaCheck, company, siteURL string) notify.Email {
	var banner, color, subjectTag string
	switch chk.Level {
	case SlaOverdue:
		banner, color, subjectTag = "TÉRMINO VENCIDO: la respuesta está fuera del plazo legal.", "#be123c", "[Vencido]"
	case SlaUrgent1D:
		banner, color, subjectTag = "URGENTE: el término vence en 1 día hábil o menos.", "#c2410c", "[Urgente]"
	default:
		banner, color, subjectTag = "AVISO: quedan 3 días hábiles o menos para responder.", "#b45309", "[Aviso]"
	}
	remaining := fmt.Sprintf("%d días hábiles", chk.Remaining)
	switch {
	case chk.Level == SlaOverdue:
		remaining = fmt.Sprintf("vencido hace %d días hábiles", -chk.Remaining)
	case chk.Remaining == 0:
		remaining = "vence hoy"
	case chk.Remaining == 1:
		remaining = "1 día hábil"
	}
	link := siteURL + "/dashboard?case=" + url.QueryEscape(c.ID)
	basis := "término legal (Ley 1755 de 2015)"
	if c.Status == domain.StatusObjected {
		basis = "revisión de la objeción (término del trámite contado desde la objeción)"
	}
	status := statusES[c.Status]
	if status == "" {
		status = string(c.Status)
	}
	due := chk.Due.In(sla.Bogota).Format("02/01/2006")
	note := "Preferencias de notificación: un administrador puede cambiar o retirar el correo de alertas de esta área en Configuración -> Áreas de enrutamiento."
	rows := [][2]string{
		{"Radicado", c.RadicadoNumber}, {"Tipo de trámite", legalNameES(c.LegalType)}, {"Estado actual", status},
		{"Tiempo restante", remaining}, {"Fecha límite", due + " (" + basis + ")"},
	}
	var text, body strings.Builder
	fmt.Fprintf(&text, "%s\n\n", banner)
	body.WriteString(`<p style="margin:0 0 16px;padding:12px 16px;border-radius:6px;color:#ffffff;font-weight:bold;background:` + color + `">` + html.EscapeString(banner) + `</p><table role="presentation" cellpadding="4" style="font-size:14px">`)
	for _, row := range rows {
		fmt.Fprintf(&text, "%s: %s\n", row[0], row[1])
		body.WriteString(`<tr><td style="color:#475569">` + html.EscapeString(row[0]) + `</td><td style="font-weight:bold;color:#0f172a">` + html.EscapeString(row[1]) + `</td></tr>`)
	}
	body.WriteString(`</table>`)
	fmt.Fprintf(&text, "\nAbrir el caso en la consola: %s\n\n---\n%s", link, note)
	subject := fmt.Sprintf("%s PQR %s: %s — %s", subjectTag, c.RadicadoNumber, remaining, company)
	return notify.Email{
		Kind: "SPECIALIST_SLA_ALERT", Subject: subject, Text: text.String(),
		HTML: notify.Layout(subject, body.String(), []notify.Action{{Label: "Abrir el caso", URL: link, Color: color}}, note),
	}
}

// sendSlaAlert runs in pqr-close-notifier: it decrypts the primary department's
// alert inbox (never the petitioner's address) and records the outcome on the case.
func (d *Deps) sendSlaAlert(ctx context.Context, c domain.PqrCase, tenant domain.Tenant, kind string) error {
	level, ok := slaLevelOf(kind)
	if !ok {
		return nil
	}
	chk, due := SlaLevel(c.SlaCandidate(), d.now())
	if !due { // answered, paused or closed since the claim: nothing to remind
		return nil
	}
	chk.Level = level // keep the claimed wording even if the case crossed another threshold meanwhile
	notice := domain.CaseNotice{Kind: kind, At: d.now()}
	var to string
	if d.emailSuppressed(tenant) {
		notice.Status, notice.Detail = NoticeSkippedSandbox, "demo workspace: reminders are recorded but never emailed"
	} else if c.PrimaryAreaID != "" {
		areas, _ := d.Store.ListAreas(ctx, c.TenantID)
		for _, a := range areas {
			if a.ID == c.PrimaryAreaID && a.SpecialistEmailEnc != "" {
				if e, err := d.PII.Open(ctx, a.SpecialistEmailEnc, security.AAD(c.TenantID, "area.specialistEmail")); err == nil && security.ValidEmail(e) {
					to = e
				}
			}
		}
	}
	retry := false
	switch {
	case notice.Status != "":
	case to == "":
		notice.Status, notice.Detail = "SKIPPED_NO_EMAIL", "the case has no assigned department with an alert inbox"
	default:
		msg := slaAlertEmail(c, chk, tenant.CompanyName, d.Config.PublicSiteURL)
		msg.To = []string{to}
		msg.Tags = notify.CaseTags(c.TenantID, c.ID, kind)
		if _, err := d.Mailer.Send(ctx, msg); err != nil {
			notice.Status, notice.Detail = "FAILED", notify.Describe(err)
			retry = notify.Retryable(err)
		} else {
			notice.Status = "SENT"
		}
	}
	to = ""
	log.Printf("sla-alert: case_id=%s radicado=%s threshold=%s department=%s status=%s", c.ID, c.RadicadoNumber, strings.TrimPrefix(kind, NoticeSlaPrefix), c.PrimaryAreaID, notice.Status)
	return d.recordNotice(ctx, c, notice, retry)
}
