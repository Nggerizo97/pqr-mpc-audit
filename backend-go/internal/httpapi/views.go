package httpapi

import (
	"net"
	"net/http"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/kpi"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/notify"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/security"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/service"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/sla"
)

// View models: the only shapes the console API ever returns. They carry masked
// PII only; ciphertext, hashes and password digests never leave the server.

type UserView struct {
	ID             string      `json:"id"`
	ShortID        string      `json:"shortId"`
	Role           domain.Role `json:"role"`
	AreaID         string      `json:"areaId,omitempty"`
	AreaName       string      `json:"areaName,omitempty"`
	EmailMasked    string      `json:"emailMasked"`
	FullNameMasked string      `json:"fullNameMasked"`
	IsActive       bool        `json:"isActive"`
	CreatedAt      time.Time   `json:"createdAt"`
	LastLoginAt    *time.Time  `json:"lastLoginAt,omitempty"`
}

func userView(u domain.UserAccount, areas []domain.DepartmentArea) UserView {
	v := UserView{ID: u.ID, ShortID: security.ShortUserID(u.ID), Role: u.Role, AreaID: u.AreaID, EmailMasked: u.EmailMasked,
		FullNameMasked: u.FullNameMasked, IsActive: u.IsActive, CreatedAt: u.CreatedAt, LastLoginAt: u.LastLoginAt}
	for _, a := range areas {
		if a.ID == u.AreaID {
			v.AreaName = a.Name
		}
	}
	return v
}

type TenantView struct {
	ID                string      `json:"id"`
	CompanyName       string      `json:"companyName"`
	NitOrTaxID        string      `json:"nitOrTaxId,omitempty"`
	Plan              domain.Plan `json:"plan,omitempty"`
	CreditsBalance    *int        `json:"creditsBalance,omitempty"`
	TotalProcessed    *int        `json:"totalProcessed,omitempty"`
	McpEndpointMasked string      `json:"mcpEndpointMasked,omitempty"`
	McpConfigured     bool        `json:"mcpConfigured"`
	AutoTopUpEnabled  bool        `json:"autoTopUpEnabled"`
	AccountStatus     string      `json:"accountStatus"`
	CreatedAt         *time.Time  `json:"createdAt,omitempty"`
}

// tenantView exposes billing and integration fields to admins only.
func tenantView(t domain.Tenant, admin bool) TenantView {
	v := TenantView{ID: t.ID, CompanyName: t.CompanyName, AccountStatus: t.Status()}
	if admin {
		v.NitOrTaxID, v.Plan, v.CreditsBalance, v.TotalProcessed = t.NitOrTaxID, t.Plan, &t.CreditsBalance, &t.TotalProcessed
		v.McpEndpointMasked, v.McpConfigured, v.AutoTopUpEnabled, v.CreatedAt = t.McpEndpointMasked, t.McpEndpointEnc != "", t.AutoTopUpEnabled, &t.CreatedAt
	}
	return v
}

type AreaView struct {
	ID                    string       `json:"id"`
	Name                  string       `json:"name"`
	Kind                  string       `json:"kind"`
	SpecialistName        string       `json:"specialistName"`
	SpecialistEmailMasked string       `json:"specialistEmailMasked"`
	SlaBusinessDays       int          `json:"slaBusinessDays"`
	ActiveKpis            []kpi.Metric `json:"activeKpis"`
}

func areaView(a domain.DepartmentArea) AreaView {
	return AreaView{a.ID, a.Name, a.Kind, a.SpecialistName, a.SpecialistEmailMasked, a.SlaBusinessDays, kpi.ActiveFor(a.DisabledKpis)}
}

func areaViews(as []domain.DepartmentArea) []AreaView {
	out := make([]AreaView, 0, len(as))
	for _, a := range as {
		out = append(out, areaView(a))
	}
	return out
}

type CaseView struct {
	ID                    string              `json:"id"`
	RadicadoNumber        string              `json:"radicadoNumber"`
	Status                domain.CaseStatus   `json:"status"`
	LegalType             domain.LegalType    `json:"legalType,omitempty"`
	RemitterNameMasked    string              `json:"remitterNameMasked"`
	RemitterEmailMasked   string              `json:"remitterEmailMasked"`
	RemitterPhoneMasked   string              `json:"remitterPhoneMasked,omitempty"`
	CustomerRef           string              `json:"customerRef,omitempty"`
	SourceChannel         string              `json:"sourceChannel,omitempty"`
	SourceFormat          string              `json:"sourceFormat,omitempty"`
	Subject               string              `json:"subject"`
	RawBody               string              `json:"rawBody"`
	AttachmentKeys        []string            `json:"attachmentKeys"`
	PrimaryAreaID         string              `json:"primaryAreaId,omitempty"`
	AreaRouting           []domain.AreaWeight `json:"areaRouting"`
	SlaDeadline           *time.Time          `json:"slaDeadline,omitempty"`
	SlaBusinessDays       int                 `json:"slaBusinessDays,omitempty"`
	BusinessDaysRemaining int                 `json:"businessDaysRemaining"`
	AiSummary             string              `json:"aiSummary,omitempty"`
	DraftResponse         string              `json:"draftResponse,omitempty"`
	FinalResponse         string              `json:"finalResponse,omitempty"`
	SecurityFlags         []string            `json:"securityFlags"`
	ClosedByLabel         string              `json:"closedByLabel,omitempty"`
	AuditReportKey        string              `json:"auditReportKey,omitempty"`
	NotificationStatus    string              `json:"notificationStatus,omitempty"`
	CreatedAt             time.Time           `json:"createdAt"`
	ClosedAt              *time.Time          `json:"closedAt,omitempty"`
	// Petitioner notices (receipt, clarification, withdrawal) and art. 17 rounds.
	Notices        []domain.CaseNotice         `json:"notices"`
	Clarifications []domain.ClarificationRound `json:"clarifications"`
	// ClarificationOpenUntil: last day a clarification may still be requested.
	ClarificationOpenUntil *time.Time `json:"clarificationOpenUntil,omitempty"`
	// Anonymous petitions: the petitioner follows the case on the public portal.
	IsAnonymous bool   `json:"isAnonymous"`
	LookupPin   string `json:"lookupPin,omitempty"`
	// Conformity window, objection and second review.
	ProposedAt            *time.Time              `json:"proposedAt,omitempty"`
	ConformityDeadline    *time.Time              `json:"conformityDeadline,omitempty"`
	ReopenCount           int                     `json:"reopenCount"`
	ObjectionReason       string                  `json:"objectionReason,omitempty"`
	ObjectedAt            *time.Time              `json:"objectedAt,omitempty"`
	SecondReviewCompleted bool                    `json:"secondReviewCompleted"`
	ObjectionReview       *domain.ObjectionReview `json:"objectionReview,omitempty"`
	PriorResponses        []domain.IssuedResponse `json:"priorResponses"`
	ClosureReason         string                  `json:"closureReason,omitempty"`
	// ExpiresAt: when DynamoDB deletes the closed case (retention policy).
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
}

// noticeViews re-cleans stored failure details: records written before
// notify.CleanDetail existed can quote a recipient address.
func noticeViews(ns []domain.CaseNotice) []domain.CaseNotice {
	out := make([]domain.CaseNotice, 0, len(ns))
	for _, n := range ns {
		n.Detail = notify.CleanDetail(n.Detail)
		out = append(out, n)
	}
	return out
}

func caseView(c domain.PqrCase) CaseView {
	c.LoadRoutingJSON()
	routing := c.AreaRouting
	if routing == nil {
		routing = []domain.AreaWeight{}
	}
	return CaseView{c.ID, c.RadicadoNumber, c.Status, c.LegalType, c.RemitterNameMasked, c.RemitterEmailMasked, c.RemitterPhoneMasked, c.CustomerRef,
		c.SourceChannel, c.SourceFormat,
		c.Subject, c.RawBody, c.AttachmentKeys, c.PrimaryAreaID, routing, c.SlaDeadline, c.SlaBusinessDays, c.BusinessDaysRemaining,
		c.AiSummary, c.DraftResponse, c.FinalResponse, c.SecurityFlags, c.ClosedByLabel, c.AuditReportKey, c.NotificationStatus,
		c.CreatedAt, c.ClosedAt, noticeViews(c.Notices), nonNil(c.Clarifications), clarificationOpenUntil(c),
		c.IsAnonymous, c.LookupPin, c.ProposedAt, c.ConformityDeadline, c.ReopenCount, c.ObjectionReason, c.ObjectedAt,
		c.SecondReviewCompleted, c.ObjectionReview, nonNil(c.PriorResponses), c.ClosureReason, expiry(c.ExpiresAt)}
}

func expiry(epoch int64) *time.Time {
	if epoch == 0 {
		return nil
	}
	t := time.Unix(epoch, 0).UTC()
	return &t
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func clarificationOpenUntil(c domain.PqrCase) *time.Time {
	if c.Status != domain.StatusReadyForReview {
		return nil
	}
	t := sla.AddBusinessDays(c.CreatedAt, service.ClarificationWindowBusinessDays)
	return &t
}

// liveRemaining refreshes BusinessDaysRemaining for display: counting down while
// the case is open, frozen while the term is paused, untouched once a response
// was issued (PROPOSED_RESOLUTION, OBJECTED: the legal term was met) or closed.
func liveRemaining(c *domain.PqrCase) {
	if c.Status.IsFinal() || c.Status.ResponseIssued() {
		return
	}
	switch c.Status {
	case domain.StatusAwaitingInfo:
		if n := len(c.Clarifications); n > 0 {
			c.BusinessDaysRemaining = c.Clarifications[n-1].PausedDaysLeft
		}
		return
	}
	if c.SlaDeadline != nil {
		c.BusinessDaysRemaining = sla.BusinessDaysBetween(timeNow(), *c.SlaDeadline)
	}
}

type KeyView struct {
	ID         string     `json:"id"`
	KeyPrefix  string     `json:"keyPrefix"`
	Label      string     `json:"label"`
	IsActive   bool       `json:"isActive"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
	CreatedAt  time.Time  `json:"createdAt"`
}

func keyView(k domain.ApiKey) KeyView {
	return KeyView{k.ID, k.KeyPrefix, k.Label, k.IsActive, k.LastUsedAt, k.CreatedAt}
}

// clientSource describes where a request came from for the audit log. The
// remote address is the TCP peer locally and the Function URL source IP in AWS
// (X-Forwarded-For is client-controlled and therefore ignored).
func clientSource(r *http.Request, channel string) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if host == "" {
		host = "unknown"
	}
	return host + " · " + channel
}
