package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/ai"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/auth"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/repository"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/security"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/sla"
)

// ---- Public lookup PIN (anonymous petitions, Ley 1755/2015 art. 16 núm. 2) ------------------------------

// pinAlphabet has no 0/O/1/I/L, so a PIN read aloud or from paper is unambiguous
// (31^6 ≈ 887 million combinations per radicado).
const pinAlphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"

// PinLength is the length of the public lookup PIN.
const PinLength = 6

func newLookupPin() string {
	var b [PinLength]byte
	_, _ = rand.Read(b[:])
	out := make([]byte, PinLength)
	for i, v := range b {
		out[i] = pinAlphabet[int(v)%len(pinAlphabet)] // 256 % 31 bias is negligible for a lookup PIN
	}
	return string(out)
}

// NormalizePin uppercases and strips separators users type ("ab3-k9z" -> "AB3K9Z").
func NormalizePin(pin string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' {
			return -1
		}
		if r >= 'a' && r <= 'z' {
			return r - 32
		}
		return r
	}, strings.TrimSpace(pin))
}

// NormalizeRadicado uppercases a tracking code ("pqr-2026-00012" -> "PQR-2026-00012").
func NormalizeRadicado(r string) string { return strings.ToUpper(strings.TrimSpace(r)) }

// lookupKey is the keyed hash that indexes a case for the public portal. Radicado
// numbers are per tenant, so the PIN is what makes the pair globally unique.
func (d *Deps) lookupKey(radicado, pin string) string {
	return d.Hasher.EmailIndex("pqr-lookup:" + NormalizeRadicado(radicado) + "|" + NormalizePin(pin))
}

// assignLookupPin gives the case a PIN and reserves its lookup marker.
func (d *Deps) assignLookupPin(ctx context.Context, c *domain.PqrCase) error {
	for i := 0; i < 5; i++ {
		pin := newLookupPin()
		key := d.lookupKey(c.RadicadoNumber, pin)
		err := d.Store.PutLookupMarker(ctx, key, c.TenantID, c.ID)
		if errors.Is(err, repository.ErrConflict) {
			continue
		}
		if err != nil {
			return err
		}
		c.LookupPin, c.LookupKey = pin, key
		return nil
	}
	return errors.New("could not reserve a unique lookup PIN")
}

// LookupURL is the public portal address for a case (empty when the site URL is unknown).
func (d *Deps) LookupURL(radicado string) string {
	if d.Config.PublicSiteURL == "" {
		return ""
	}
	return d.Config.PublicSiteURL + "/consulta?radicado=" + url.QueryEscape(radicado)
}

// ---- Signed follow-up token (email links) --------------------------------------------------------

const (
	feedbackTokenVersion = "v2"
	// FeedbackTokenTTL bounds how long an emailed follow-up bearer link stays
	// cryptographically valid (covers the 5-business-day conformity window plus
	// reading grace, while preventing indefinite public-status tracking if a
	// forwarded email link leaks months later).
	FeedbackTokenTTL = 30 * 24 * time.Hour
	minFeedbackKey   = 32

	publicRateWindow         = 15 * time.Minute
	publicRateMaxPerIP       = 10
	publicRateMaxPerRadicado = 15
)

func (d *Deps) rateKey(raw string) string {
	if d.Hasher != nil {
		return d.Hasher.EmailIndex(raw)
	}
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// CheckPublicRateLimit checks distributed store-backed throttling for public
// lookup and feedback endpoints by both client IP and target radicado, so
// multi-IP or multi-container brute-force attempts cannot bypass in-memory limits.
func (d *Deps) CheckPublicRateLimit(ctx context.Context, ip, radicado string) bool {
	if d.Store == nil {
		return false
	}
	now := d.now()
	if ip = strings.TrimSpace(ip); ip != "" {
		if blocked, err := d.Store.RateLimitBlocked(ctx, d.rateKey("rl:ip:"+ip), publicRateMaxPerIP, publicRateWindow, now); err == nil && blocked {
			return true
		}
	}
	if rad := NormalizeRadicado(radicado); rad != "" && len(rad) <= 40 {
		if blocked, err := d.Store.RateLimitBlocked(ctx, d.rateKey("rl:rad:"+rad), publicRateMaxPerRadicado, publicRateWindow, now); err == nil && blocked {
			return true
		}
	}
	return false
}

// RecordPublicRateFailure records a failed public lookup or feedback attempt
// against both the caller IP and the target radicado in the backing store.
func (d *Deps) RecordPublicRateFailure(ctx context.Context, ip, radicado string) {
	if d.Store == nil {
		return
	}
	now := d.now()
	if ip = strings.TrimSpace(ip); ip != "" {
		_, _ = d.Store.RateLimitFail(ctx, d.rateKey("rl:ip:"+ip), publicRateWindow, now)
	}
	if rad := NormalizeRadicado(radicado); rad != "" && len(rad) <= 40 {
		_, _ = d.Store.RateLimitFail(ctx, d.rateKey("rl:rad:"+rad), publicRateWindow, now)
	}
}

func (d *Deps) feedbackMAC(tenantID, caseID, radicado, expStr string) []byte {
	m := hmac.New(sha256.New, d.Config.FeedbackTokenSecret)
	m.Write([]byte("pqr-feedback/" + feedbackTokenVersion + "|" + tenantID + "|" + caseID + "|" + NormalizeRadicado(radicado) + "|" + expStr))
	return m.Sum(nil)
}

// FeedbackToken signs (tenant, case, radicado, expUnix) with HMAC-SHA256. It
// grants read access to that one case's public view and lets the petitioner
// confirm or object while the conformity window is open. Empty when no >=32B
// secret is configured.
func (d *Deps) FeedbackToken(c domain.PqrCase) string {
	if len(d.Config.FeedbackTokenSecret) < minFeedbackKey {
		return ""
	}
	exp := d.now().Add(FeedbackTokenTTL)
	if c.ConformityDeadline != nil {
		if minExp := c.ConformityDeadline.Add(14 * 24 * time.Hour); minExp.After(exp) {
			exp = minExp
		}
	}
	expStr := strconv.FormatInt(exp.Unix(), 10)
	b64 := base64.RawURLEncoding
	return feedbackTokenVersion + "." + b64.EncodeToString([]byte(c.TenantID+"|"+c.ID+"|"+expStr)) + "." +
		b64.EncodeToString(d.feedbackMAC(c.TenantID, c.ID, c.RadicadoNumber, expStr))
}

func (d *Deps) verifyFeedbackToken(token, radicado string) (tenantID, caseID string, ok bool) {
	if len(d.Config.FeedbackTokenSecret) < minFeedbackKey || len(token) > 360 {
		return "", "", false
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != feedbackTokenVersion {
		return "", "", false
	}
	// Strict: RawURLEncoding ignores the unused low bits of the last character, so
	// "…XZU" and "…XZX" would decode to the same MAC. A token must have one spelling.
	b64 := base64.RawURLEncoding.Strict()
	ids, err1 := b64.DecodeString(parts[1])
	mac, err2 := b64.DecodeString(parts[2])
	if err1 != nil || err2 != nil {
		return "", "", false
	}
	fields := strings.Split(string(ids), "|")
	if len(fields) != 3 || fields[0] == "" || fields[1] == "" || fields[2] == "" {
		return "", "", false
	}
	tenantID, caseID, expStr := fields[0], fields[1], fields[2]
	if !hmac.Equal(mac, d.feedbackMAC(tenantID, caseID, radicado, expStr)) {
		return "", "", false
	}
	expUnix, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil || d.now().Unix() > expUnix {
		return "", "", false
	}
	return tenantID, caseID, true
}

// FeedbackURLs are the two footer links of the response email. They open the
// public page, which asks for a click: mail scanners that prefetch links
// cannot confirm or object on the petitioner's behalf.
func (d *Deps) FeedbackURLs(c domain.PqrCase) (confirm, object string) {
	tok := d.FeedbackToken(c)
	if tok == "" || d.Config.PublicSiteURL == "" {
		return "", ""
	}
	base := d.Config.PublicSiteURL + "/consulta?radicado=" + url.QueryEscape(c.RadicadoNumber) + "&token=" + url.QueryEscape(tok)
	return base + "&action=confirm", base + "&action=object"
}

// ---- Public view ---------------------------------------------------------------------------------

// PublicCaseView is everything the petitioner may see: status, dates and the
// approved response. No audit notes, AI output, routing, specialists, PII or
// the original text.
type PublicCaseView struct {
	RadicadoNumber        string     `json:"radicadoNumber"`
	Status                string     `json:"status"` // IN_REVIEW | AWAITING_INFO | PROPOSED_RESOLUTION | OBJECTED | CLOSED_CONFIRMED | CLOSED_EXPIRED | CLOSED | WITHDRAWN | NOT_PROCESSED
	LegalType             string     `json:"legalType,omitempty"`
	Subject               string     `json:"subject"`
	Company               string     `json:"company"`
	FiledAt               time.Time  `json:"filedAt"`
	SlaDeadline           *time.Time `json:"slaDeadline,omitempty"`
	SlaBusinessDays       int        `json:"slaBusinessDays,omitempty"`
	BusinessDaysRemaining *int       `json:"businessDaysRemaining,omitempty"`
	// Set while the petitioner was asked to complete the request (art. 17).
	ClarificationRequest *PublicClarification `json:"clarificationRequest,omitempty"`
	Response             string               `json:"response,omitempty"`
	ResponseIssuedAt     *time.Time           `json:"responseIssuedAt,omitempty"`
	PreviousResponse     string               `json:"previousResponse,omitempty"` // the response a second review replaced
	ConformityDeadline   *time.Time           `json:"conformityDeadline,omitempty"`
	ObjectedAt           *time.Time           `json:"objectedAt,omitempty"`
	ClosedAt             *time.Time           `json:"closedAt,omitempty"`
	ClosureReason        string               `json:"closureReason,omitempty"`
	CanGiveFeedback      bool                 `json:"canGiveFeedback"`
	// FeedbackToken lets the portal confirm/object without the PIN in every call.
	FeedbackToken string `json:"feedbackToken,omitempty"`
}

// PublicClarification is the information the organization asked for.
type PublicClarification struct {
	Message   string    `json:"message"`
	RespondBy time.Time `json:"respondBy"`
}

// publicLetter never decrypts the petitioner's name: the portal shows a neutral salutation.
func publicLetter(s string) string {
	return strings.ReplaceAll(s, ai.RemitterPlaceholder, "Peticionario(a)")
}

func (d *Deps) publicView(ctx context.Context, c domain.PqrCase) PublicCaseView {
	v := PublicCaseView{
		RadicadoNumber: c.RadicadoNumber, LegalType: legalNameES(c.LegalType), Subject: c.Subject, FiledAt: c.CreatedAt,
		SlaDeadline: c.SlaDeadline, SlaBusinessDays: c.SlaBusinessDays, Status: string(c.Status),
		ConformityDeadline: c.ConformityDeadline, ObjectedAt: c.ObjectedAt, ClosedAt: c.ClosedAt, ClosureReason: c.ClosureReason,
	}
	if t, err := d.Store.GetTenant(ctx, c.TenantID); err == nil {
		v.Company = t.CompanyName
	}
	switch c.Status {
	case domain.StatusReceived, domain.StatusAnalyzing, domain.StatusReadyForReview:
		v.Status = "IN_REVIEW"
		if c.SlaDeadline != nil {
			n := sla.BusinessDaysBetween(d.now(), *c.SlaDeadline)
			v.BusinessDaysRemaining = &n
		}
	case domain.StatusRejectedSecurity, domain.StatusRejectedIrrelevant:
		v.Status, v.Subject, v.SlaDeadline, v.LegalType = "NOT_PROCESSED", "", nil, ""
	case domain.StatusAwaitingInfo:
		if n := len(c.Clarifications); n > 0 {
			r := c.Clarifications[n-1]
			v.ClarificationRequest = &PublicClarification{Message: r.Message, RespondBy: r.RespondBy}
		}
	}
	if c.Status.ResponseIssued() && c.FinalResponse != "" {
		v.Response = publicLetter(c.FinalResponse)
		v.ResponseIssuedAt = c.ProposedAt
		if c.ClosureReason == domain.ClosureSecondReview {
			v.ResponseIssuedAt = c.ClosedAt
			if n := len(c.PriorResponses); n > 0 {
				v.PreviousResponse = publicLetter(c.PriorResponses[n-1].Text)
			}
		}
		if v.ResponseIssuedAt == nil {
			v.ResponseIssuedAt = c.ClosedAt
		}
	}
	if c.Status == domain.StatusProposedResolution && c.ConformityDeadline != nil && !d.now().After(*c.ConformityDeadline) {
		v.CanGiveFeedback = true
		v.FeedbackToken = d.FeedbackToken(c)
	}
	return v
}

var errLookupFailed = apiErr(http.StatusNotFound, "not_found", "No case matches that tracking number and PIN.")

// LookupPublicCase resolves radicado + PIN (anonymous petitioners) or radicado +
// signed token (email links) to the public view of one case.
func (d *Deps) LookupPublicCase(ctx context.Context, radicado, pin, token string) (PublicCaseView, *APIError) {
	c, e := d.resolvePublicCase(ctx, radicado, pin, token)
	if e != nil {
		return PublicCaseView{}, e
	}
	d.SettleConformity(ctx, &c)
	return d.publicView(ctx, c), nil
}

func (d *Deps) resolvePublicCase(ctx context.Context, radicado, pin, token string) (domain.PqrCase, *APIError) {
	radicado = NormalizeRadicado(radicado)
	if radicado == "" || len(radicado) > 40 {
		return domain.PqrCase{}, apiErr(400, "validation_error", "Enter the tracking number (radicado).")
	}
	var tenantID, caseID string
	switch {
	case token != "":
		var ok bool
		if tenantID, caseID, ok = d.verifyFeedbackToken(token, radicado); !ok {
			return domain.PqrCase{}, apiErr(http.StatusUnauthorized, "invalid_token", "This link is not valid for that tracking number.")
		}
	default:
		pin = NormalizePin(pin)
		if len(pin) != PinLength {
			return domain.PqrCase{}, apiErr(400, "validation_error", "The PIN has 6 letters and numbers.")
		}
		var err error
		if tenantID, caseID, err = d.Store.GetLookupMarker(ctx, d.lookupKey(radicado, pin)); err != nil {
			return domain.PqrCase{}, errLookupFailed
		}
	}
	c, err := d.Store.GetPqrCase(ctx, tenantID, caseID)
	if err != nil {
		return c, errLookupFailed
	}
	// Defense in depth: the stored case must match what was asked for.
	if c.RadicadoNumber != radicado || (token == "" && subtle.ConstantTimeCompare([]byte(c.LookupPin), []byte(NormalizePin(pin))) != 1) {
		return domain.PqrCase{}, errLookupFailed
	}
	return c, nil
}

// ---- State machine -------------------------------------------------------------------------------

// transition saves c in status `to`, enforcing the state machine. It retries on
// a concurrent save only through the caller (re-read), never blindly.
func (d *Deps) transition(ctx context.Context, c *domain.PqrCase, to domain.CaseStatus) *APIError {
	from := c.Status
	if !domain.CanTransition(from, to) {
		return apiErr(http.StatusConflict, "invalid_state", "a case in "+string(from)+" cannot move to "+string(to))
	}
	c.Status = to
	if e := d.saveCase(ctx, c, from); e != nil {
		c.Status = from
		return e
	}
	return nil
}

// SettleConformity closes a PROPOSED_RESOLUTION case whose conformity window
// ended without an objection (CLOSED_EXPIRED). It runs lazily wherever a case
// is read (console, public portal) and is safe to call concurrently. Reports
// whether the case changed.
func (d *Deps) SettleConformity(ctx context.Context, c *domain.PqrCase) bool {
	if c.Status != domain.StatusProposedResolution {
		return false
	}
	if ok, _ := c.ClosureAllowed(d.now()); !ok {
		return false
	}
	closedAt := *c.ConformityDeadline
	next := *c
	next.ClosedAt, next.ClosureReason = &closedAt, domain.ClosureWindowExpired
	if e := d.transition(ctx, &next, domain.StatusClosedExpired); e != nil {
		if fresh, err := d.Store.GetPqrCase(ctx, c.TenantID, c.ID); err == nil {
			*c = fresh // someone else settled it (or the petitioner acted) first
		}
		return false
	}
	*c = next
	d.Audit(ctx, c.TenantID, "system", "system", domain.AuditConformityExpired, c.ID, "conformity-window")
	return true
}

// FeedbackAction is what the petitioner decided about a proposed resolution.
type FeedbackAction string

const (
	FeedbackConfirm FeedbackAction = "CONFIRM"
	FeedbackObject  FeedbackAction = "OBJECT"
)

// SubmitFeedback records the petitioner's answer to a proposed resolution:
// CONFIRM closes it (CLOSED_CONFIRMED); OBJECT reopens it as OBJECTED, alerts
// the department and queues an automated review of the objection.
func (d *Deps) SubmitFeedback(ctx context.Context, radicado, token string, action FeedbackAction, reason, source string) (PublicCaseView, *APIError) {
	if token == "" {
		return PublicCaseView{}, apiErr(http.StatusUnauthorized, "invalid_token", "A valid follow-up token is required.")
	}
	c, e := d.resolvePublicCase(ctx, radicado, "", token)
	if e != nil {
		return PublicCaseView{}, e
	}
	if t, err := d.Store.GetTenant(ctx, c.TenantID); err != nil || t.Status() != domain.AccountActive {
		return PublicCaseView{}, apiErr(http.StatusConflict, "service_unavailable", "This organization no longer receives answers through this portal.")
	}
	d.SettleConformity(ctx, &c)
	now := d.now()
	switch action {
	case FeedbackConfirm:
		if c.Status == domain.StatusClosedConfirmed && c.ClosureReason == domain.ClosureCitizenConfirmed {
			return d.publicView(ctx, c), nil // idempotent: a double click confirms once
		}
		if c.Status != domain.StatusProposedResolution {
			return d.publicView(ctx, c), feedbackStateErr(c)
		}
		c.ClosedAt, c.ClosureReason = &now, domain.ClosureCitizenConfirmed
		if e := d.transition(ctx, &c, domain.StatusClosedConfirmed); e != nil {
			return PublicCaseView{}, e
		}
		d.Audit(ctx, c.TenantID, "petitioner", "petitioner", domain.AuditCitizenConfirmed, c.ID, source)
	case FeedbackObject:
		reason = security.RedactEmails(security.CleanText(reason, 4000))
		if len([]rune(reason)) < 15 {
			return PublicCaseView{}, apiErr(400, "validation_error", "Tell us what you disagree with or what is still unresolved (at least 15 characters).")
		}
		if c.Status != domain.StatusProposedResolution {
			return d.publicView(ctx, c), feedbackStateErr(c)
		}
		c.ReopenCount++
		c.ObjectionReason, c.ObjectedAt = reason, &now
		c.SecondReviewCompleted, c.ObjectionReview = false, nil
		if e := d.transition(ctx, &c, domain.StatusObjected); e != nil {
			return PublicCaseView{}, e
		}
		d.Audit(ctx, c.TenantID, "petitioner", "petitioner", domain.AuditCitizenObjected, c.ID, source)
		d.notice(ctx, c, domain.NoticeObjectionAlert)
		if d.Dispatcher != nil {
			if err := d.Dispatcher.DispatchObjectionAudit(ctx, c.TenantID, c.ID); err != nil {
				log.Printf("objection audit for %s not queued: %v", c.ID, err)
			}
		}
	default:
		return PublicCaseView{}, apiErr(400, "validation_error", `action must be "CONFIRM" or "OBJECT"`)
	}
	if fresh, err := d.Store.GetPqrCase(ctx, c.TenantID, c.ID); err == nil {
		c = fresh
	}
	return d.publicView(ctx, c), nil
}

func feedbackStateErr(c domain.PqrCase) *APIError {
	switch c.Status {
	case domain.StatusClosedExpired:
		return apiErr(http.StatusConflict, "window_closed", "The period to confirm or object to this response has ended; the case is closed.")
	case domain.StatusObjected:
		return apiErr(http.StatusConflict, "already_objected", "Your objection was already received and is under a second review.")
	case domain.StatusClosedConfirmed:
		return apiErr(http.StatusConflict, "already_closed", "This case is already closed.")
	}
	return apiErr(http.StatusConflict, "invalid_state", "This case is not waiting for your confirmation.")
}

// CompleteSecondReview issues the motivated supplemental response to an
// objection. This is the only way an OBJECTED case can reach final closure:
// it records second_review_completed = true, keeps the disputed response in the
// history, closes the case (CLOSED_CONFIRMED, reason SECOND_REVIEW) and sends
// the supplemental response to the petitioner and the department.
func (d *Deps) CompleteSecondReview(ctx context.Context, p auth.Principal, caseID, response, source string) (domain.PqrCase, *APIError) {
	c, e := d.loadAccessibleCase(ctx, p, caseID)
	if e != nil {
		return c, e
	}
	if c.Status != domain.StatusObjected {
		return c, apiErr(http.StatusConflict, "invalid_state", "a second review applies only to objected cases (current: "+string(c.Status)+")")
	}
	text := security.CleanText(response, 10000)
	if text == "" {
		text = c.DraftResponse
	}
	if len([]rune(text)) < 40 {
		return c, apiErr(400, "validation_error", "write the motivated supplemental response (at least 40 characters)")
	}
	if strings.TrimSpace(text) == strings.TrimSpace(c.FinalResponse) {
		return c, apiErr(400, "validation_error", "the supplemental response must address the objection; it is identical to the disputed response")
	}
	now := d.now()
	issuedBy := ActorLabel(p.Role, p.UserID)
	c.PriorResponses = append(c.PriorResponses, domain.IssuedResponse{Kind: "PROPOSED", Text: c.FinalResponse, IssuedAt: deref(c.ProposedAt, now), IssuedBy: c.ClosedByLabel})
	c.FinalResponse, c.DraftResponse = text, text
	c.SecondReviewCompleted = true
	if ok, why := c.ClosureAllowed(now); !ok { // invariant: closure only after the second review
		return c, apiErr(http.StatusConflict, why, "final closure is blocked")
	}
	c.ClosedAt, c.ClosureReason = &now, domain.ClosureSecondReview
	c.ClosedByUserID, c.ClosedByLabel = p.UserID, issuedBy
	c.NotifiedAt, c.NotificationStatus = nil, "QUEUED"
	if e := d.transition(ctx, &c, domain.StatusClosedConfirmed); e != nil {
		return c, e
	}
	d.AuditAs(ctx, p, domain.AuditSecondReviewCompleted, c.ID, source)
	if d.Notifier != nil {
		if _, err := d.Notifier.Notify(ctx, c.TenantID, c.ID); err != nil {
			log.Printf("second review emails for %s: %v", c.ID, err)
		}
		if fresh, err := d.Store.GetPqrCase(ctx, c.TenantID, c.ID); err == nil {
			c = fresh
		}
	}
	return c, nil
}

// FinalizeCase is the staff's explicit "close" action. It succeeds only where
// the state machine allows final closure: an expired conformity window
// (CLOSED_EXPIRED) or an objection whose second review is complete.
func (d *Deps) FinalizeCase(ctx context.Context, p auth.Principal, caseID, source string) (domain.PqrCase, *APIError) {
	c, e := d.loadAccessibleCase(ctx, p, caseID)
	if e != nil {
		return c, e
	}
	ok, why := c.ClosureAllowed(d.now())
	if !ok {
		msg := map[string]string{
			"conformity_window_open": "the petitioner can still confirm or object until " + fmtDeadline(c.ConformityDeadline) + "; the case closes on its own after that",
			"second_review_required": "the petitioner objected: issue the second-review supplemental response before the case can close",
		}[why]
		if msg == "" {
			msg = "this case cannot be closed from " + string(c.Status)
		}
		return c, apiErr(http.StatusConflict, why, msg)
	}
	if c.Status == domain.StatusProposedResolution {
		if !d.SettleConformity(ctx, &c) && c.Status == domain.StatusProposedResolution {
			return c, apiErr(http.StatusConflict, "conflict", "the case changed in the meantime; reload it and try again")
		}
		return c, nil
	}
	// OBJECTED with a completed second review (normally closed by CompleteSecondReview itself).
	now := d.now()
	c.ClosedAt, c.ClosureReason = &now, domain.ClosureSecondReview
	if e := d.transition(ctx, &c, domain.StatusClosedConfirmed); e != nil {
		return c, e
	}
	d.AuditAs(ctx, p, domain.AuditSecondReviewCompleted, c.ID, source)
	return c, nil
}

func fmtDeadline(t *time.Time) string {
	if t == nil {
		return "the end of the window"
	}
	return t.In(sla.Bogota).Format("02/01/2006")
}

func deref(t *time.Time, def time.Time) time.Time {
	if t == nil {
		return def
	}
	return *t
}
