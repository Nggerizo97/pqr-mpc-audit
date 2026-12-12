// Package jurisdiction is the platform-governed catalog of Country Packs: the
// statutory procedures, terms, workflow states and verified legal sources of one
// jurisdiction. Packs are JSON files embedded in the binary (packs/*.json), so a
// new or changed pack only reaches production through a reviewed pull request
// that passes Validate (go test) — contributors propose, the platform approves.
//
// The default pack (CO-LEGAL-001) is the single source of truth for the
// Colombian SLA engine: sla.LegalBusinessDays is derived from it at start-up.
package jurisdiction

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
)

// Status is the governance state of a pack. Only approved packs may drive
// deadlines; the others are shown as "coming soon / under legal review".
type Status string

const (
	StatusApproved    Status = "approved"
	StatusUnderReview Status = "under_review"
	StatusDraft       Status = "draft"
)

// Validation outcomes of one governance step.
const (
	ValidationPassed  = "passed"
	ValidationPending = "pending"
)

// AssignmentMode says how the AI participates in routing a procedure. A human
// can always override it (HumanOverride must be true in every pack).
type AssignmentMode string

const (
	// AssignmentSuggested: the AI proposes legal type and weighted areas; a human
	// reviews and is the only one who can approve and send the response.
	AssignmentSuggested AssignmentMode = "ai_suggested"
	// AssignmentManual: the procedure is catalogued but not auto-classified yet.
	AssignmentManual AssignmentMode = "manual"
)

// AIAssignment is the AI policy of a procedure.
type AIAssignment struct {
	Mode          AssignmentMode `json:"mode"`
	HumanOverride bool           `json:"human_override"`
}

// Procedure is one statutory request type with its legal term.
type Procedure struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	NameEn string `json:"name_en,omitempty"`
	// LegalType links the procedure to the classifier's enum; empty when the
	// engine does not auto-classify it yet (AssignmentManual).
	LegalType domain.LegalType `json:"legal_type,omitempty"`
	// StatutoryBusinessDays is the legal response term; 0 only in draft packs
	// whose term is still being researched (TermNote says so).
	StatutoryBusinessDays int `json:"statutory_business_days"`
	// MaxExtensionBusinessDays: extra business days the law allows after the first
	// term, when it states them as a fixed number (Ley 1581 arts. 14-15).
	MaxExtensionBusinessDays int          `json:"max_extension_business_days,omitempty"`
	TermNote                 string       `json:"term_note,omitempty"`
	LegalBasis               string       `json:"legal_basis"`
	WorkflowStates           []string     `json:"workflow_states"`
	AIAssignment             AIAssignment `json:"ai_assignment"`
	DefaultMetrics           []string     `json:"default_metrics"`
}

// LegalSource is an official reference the pack relies on. Verified means a
// named reviewer checked the reference against the official publication.
type LegalSource struct {
	Name         string   `json:"name"`
	ReferenceURL string   `json:"reference_url"`
	Articles     []string `json:"articles,omitempty"`
	Verified     bool     `json:"verified"`
	ReviewedBy   string   `json:"reviewed_by,omitempty"`
	VerifiedOn   string   `json:"verified_on,omitempty"` // YYYY-MM-DD
}

// Check is one governance step (technical or legal validation).
type Check struct {
	Status string `json:"status"` // passed | pending
	By     string `json:"by,omitempty"`
	On     string `json:"on,omitempty"` // YYYY-MM-DD
	Notes  string `json:"notes,omitempty"`
}

// Governance records who validated and approved the pack.
type Governance struct {
	SubmittedBy         string `json:"submitted_by"`
	TechnicalValidation Check  `json:"technical_validation"`
	LegalValidation     Check  `json:"legal_validation"`
	ApprovedBy          string `json:"approved_by,omitempty"`
	ApprovedOn          string `json:"approved_on,omitempty"`
}

// Pack is a Country Pack.
type Pack struct {
	PackID       string        `json:"pack_id"`
	Country      string        `json:"country"` // ISO 3166-1 alpha-2, or EU
	CountryName  string        `json:"country_name"`
	Language     string        `json:"language"` // BCP 47, e.g. es-CO
	Version      string        `json:"version"`  // semver
	Status       Status        `json:"status"`
	Summary      string        `json:"summary"`
	SummaryEn    string        `json:"summary_en,omitempty"`
	Procedures   []Procedure   `json:"procedures"`
	LegalSources []LegalSource `json:"legal_sources"`
	Governance   Governance    `json:"governance"`
}

var (
	packIDRe   = regexp.MustCompile(`^([A-Z]{2})-[A-Z0-9]+-\d{3}$`)
	countryRe  = regexp.MustCompile(`^[A-Z]{2}$`)
	languageRe = regexp.MustCompile(`^[a-z]{2}(-[A-Z]{2})?$`)
	semverRe   = regexp.MustCompile(`^\d+\.\d+\.\d+$`)
	procIDRe   = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,47}$`)
)

// knownStates are the case states a workflow may reference.
var knownStates = map[string]bool{}

func init() {
	for _, s := range []domain.CaseStatus{
		domain.StatusReceived, domain.StatusAnalyzing, domain.StatusReadyForReview, domain.StatusAwaitingInfo,
		domain.StatusProposedResolution, domain.StatusObjected, domain.StatusClosedConfirmed, domain.StatusClosedExpired,
		domain.StatusWithdrawn, domain.StatusClosed, domain.StatusRejectedSecurity, domain.StatusRejectedIrrelevant,
	} {
		knownStates[string(s)] = true
	}
}

// metricCatalog mirrors kpi.Catalog (kept here to avoid an import cycle; a test
// in package kpi asserts both lists are equal).
var metricCatalog = map[string]bool{
	"resolution_time": true, "deadline_compliance": true, "reopened_cases": true,
	"pending_backlog": true, "objection_rate": true, "pii_redaction_events": true,
}

func validDate(s string) bool {
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

// Validate checks a pack against the platform rules. Every pack must be
// well-formed and keep a human in control of AI routing; an approved pack must
// also have complete terms, verified sources and both validations passed.
func (p Pack) Validate() error {
	var errs []error
	fail := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }

	m := packIDRe.FindStringSubmatch(p.PackID)
	switch {
	case m == nil:
		fail("pack_id %q must look like CO-LEGAL-001", p.PackID)
	case m[1] != p.Country:
		fail("pack_id %q must start with its country %q", p.PackID, p.Country)
	}
	if !countryRe.MatchString(p.Country) {
		fail("country %q must be an ISO 3166-1 alpha-2 code (or EU)", p.Country)
	}
	if strings.TrimSpace(p.CountryName) == "" || strings.TrimSpace(p.Summary) == "" {
		fail("country_name and summary are required")
	}
	if !languageRe.MatchString(p.Language) {
		fail("language %q must be a BCP 47 tag such as es-CO", p.Language)
	}
	if !semverRe.MatchString(p.Version) {
		fail("version %q must be semver (1.0.0)", p.Version)
	}
	switch p.Status {
	case StatusApproved, StatusUnderReview, StatusDraft:
	default:
		fail("status %q must be approved, under_review or draft", p.Status)
	}
	approved := p.Status == StatusApproved

	if len(p.Procedures) == 0 {
		fail("at least one procedure is required")
	}
	seenProc, seenType := map[string]bool{}, map[domain.LegalType]bool{}
	for _, pr := range p.Procedures {
		where := fmt.Sprintf("procedure %q", pr.ID)
		if !procIDRe.MatchString(pr.ID) {
			fail("%s: id must be UPPER_SNAKE_CASE", where)
		}
		if seenProc[pr.ID] {
			fail("%s: duplicate id", where)
		}
		seenProc[pr.ID] = true
		if strings.TrimSpace(pr.Name) == "" || strings.TrimSpace(pr.LegalBasis) == "" {
			fail("%s: name and legal_basis are required", where)
		}
		if !pr.AIAssignment.HumanOverride {
			fail("%s: ai_assignment.human_override must be true (a person always decides)", where)
		}
		switch pr.AIAssignment.Mode {
		case AssignmentSuggested:
			if pr.LegalType == "" {
				fail("%s: ai_suggested procedures need a legal_type the classifier emits", where)
			}
		case AssignmentManual:
		default:
			fail("%s: ai_assignment.mode %q must be ai_suggested or manual", where, pr.AIAssignment.Mode)
		}
		if pr.LegalType != "" {
			if !domain.ValidLegalType(pr.LegalType) {
				fail("%s: unknown legal_type %q", where, pr.LegalType)
			}
			if seenType[pr.LegalType] {
				fail("%s: legal_type %q is mapped twice", where, pr.LegalType)
			}
			seenType[pr.LegalType] = true
		}
		if pr.StatutoryBusinessDays < 0 || pr.StatutoryBusinessDays > 120 {
			fail("%s: statutory_business_days must be between 1 and 120", where)
		}
		if pr.StatutoryBusinessDays == 0 && (approved || strings.TrimSpace(pr.TermNote) == "") {
			fail("%s: a term of 0 days is only allowed in non-approved packs, with a term_note", where)
		}
		if pr.MaxExtensionBusinessDays < 0 {
			fail("%s: max_extension_business_days cannot be negative", where)
		}
		if len(pr.WorkflowStates) == 0 {
			fail("%s: workflow_states are required", where)
		}
		for _, s := range pr.WorkflowStates {
			if approved && !knownStates[s] {
				fail("%s: workflow state %q is not a state of the case engine", where, s)
			}
		}
		if len(pr.DefaultMetrics) == 0 {
			fail("%s: default_metrics are required", where)
		}
		for _, k := range pr.DefaultMetrics {
			if !metricCatalog[k] {
				fail("%s: default metric %q is not in the KPI catalog", where, k)
			}
		}
	}

	if len(p.LegalSources) == 0 {
		fail("at least one legal source is required")
	}
	for _, s := range p.LegalSources {
		u, err := url.Parse(s.ReferenceURL)
		if strings.TrimSpace(s.Name) == "" || err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			fail("legal source %q: name and an absolute http(s) reference_url are required", s.Name)
		}
		if s.Verified && (strings.TrimSpace(s.ReviewedBy) == "" || !validDate(s.VerifiedOn)) {
			fail("legal source %q: verified sources need reviewed_by and verified_on (YYYY-MM-DD)", s.Name)
		}
		if approved && !s.Verified {
			fail("legal source %q: every source of an approved pack must be verified", s.Name)
		}
	}

	g := p.Governance
	if strings.TrimSpace(g.SubmittedBy) == "" {
		fail("governance.submitted_by is required")
	}
	for name, c := range map[string]Check{"technical_validation": g.TechnicalValidation, "legal_validation": g.LegalValidation} {
		switch c.Status {
		case ValidationPassed:
			if strings.TrimSpace(c.By) == "" || !validDate(c.On) {
				fail("governance.%s: a passed check needs by and on (YYYY-MM-DD)", name)
			}
		case ValidationPending:
			if approved {
				fail("governance.%s must be passed before approval", name)
			}
		default:
			fail("governance.%s.status %q must be passed or pending", name, c.Status)
		}
	}
	if approved && (strings.TrimSpace(g.ApprovedBy) == "" || !validDate(g.ApprovedOn)) {
		fail("governance: approved packs need approved_by and approved_on")
	}
	if !approved && g.ApprovedBy != "" {
		fail("governance: only approved packs may name an approver")
	}
	return errors.Join(errs...)
}

// ProcedureFor returns the procedure mapped to a classifier legal type.
func (p Pack) ProcedureFor(t domain.LegalType) (Procedure, bool) {
	for _, pr := range p.Procedures {
		if pr.LegalType == t && t != "" {
			return pr, true
		}
	}
	return Procedure{}, false
}

// BusinessDaysByLegalType is the statutory term of every auto-classified procedure.
func (p Pack) BusinessDaysByLegalType() map[domain.LegalType]int {
	out := map[domain.LegalType]int{}
	for _, pr := range p.Procedures {
		if pr.LegalType != "" && pr.StatutoryBusinessDays > 0 {
			out[pr.LegalType] = pr.StatutoryBusinessDays
		}
	}
	return out
}
