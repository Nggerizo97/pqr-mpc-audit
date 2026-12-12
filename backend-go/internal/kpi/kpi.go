// Package kpi is the hierarchical KPI engine behind the Executive Analytics
// view. It aggregates PII-free case facts (domain.CaseFacts) into three levels:
//
//  1. Organization overview (one Stats).
//  2. Department breakdown: every case counts once, under its primary area, so
//     the departments add up to the organization (no double counting of
//     multi-area routing).
//  3. Procedure breakdown (statutory type of the active Country Pack), plus
//     special tracks (anonymous petitions, objected / second review) that are
//     overlapping subsets and are never summed into the totals.
//
// Every rate carries its own numerator and denominator and is nil when the
// denominator is zero, so a department with no answered cases shows "n/a"
// instead of a misleading 0% or 100%. Rates are never averaged across rows.
package kpi

import (
	"fmt"
	"slices"
	"sort"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/jurisdiction"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/sla"
)

// Metric is one configurable KPI of the catalog.
type Metric string

const (
	ResolutionTime     Metric = "resolution_time"
	DeadlineCompliance Metric = "deadline_compliance"
	ReopenedCases      Metric = "reopened_cases"
	PendingBacklog     Metric = "pending_backlog"
	ObjectionRate      Metric = "objection_rate"
	PIIRedactionEvents Metric = "pii_redaction_events"
)

// Catalog is the predefined list of department KPIs, in display order.
var Catalog = []Metric{DeadlineCompliance, ResolutionTime, PendingBacklog, ObjectionRate, ReopenedCases, PIIRedactionEvents}

// ValidMetric reports whether m is in the catalog.
func ValidMetric(m string) bool { return slices.Contains(Catalog, Metric(m)) }

// ActiveFor returns the catalog KPIs a department shows, given the ones it disabled.
func ActiveFor(disabled []string) []Metric {
	out := make([]Metric, 0, len(Catalog))
	for _, m := range Catalog {
		if !slices.Contains(disabled, string(m)) {
			out = append(out, m)
		}
	}
	return out
}

// DisabledFrom converts a requested active list into the stored exclusions,
// rejecting unknown metrics.
func DisabledFrom(active []string) ([]string, error) {
	for _, m := range active {
		if !ValidMetric(m) {
			return nil, fmt.Errorf("unknown KPI %q", m)
		}
	}
	var disabled []string
	for _, m := range Catalog {
		if !slices.Contains(active, string(m)) {
			disabled = append(disabled, string(m))
		}
	}
	return disabled, nil
}

// Window is a reporting period. Flow metrics are anchored to their own event
// (filed, answered, proposed) inside the window; current-state metrics
// (pending, overdue, in conformity) always describe "now".
type Window string

const (
	Window30d Window = "30d"
	Window90d Window = "90d"
	// shortcut: "all" reaches back only as far as CASE_RETENTION_DAYS; add monthly count rollups if trends must outlive cases.
	WindowAll Window = "all"
)

// Windows lists the supported periods.
var Windows = []Window{Window30d, Window90d, WindowAll}

func (w Window) since(now time.Time) time.Time {
	switch w {
	case Window30d:
		return now.AddDate(0, 0, -30)
	case Window90d:
		return now.AddDate(0, 0, -90)
	}
	return time.Time{}
}

// Tracks are overlapping subsets reported beside the procedures.
const (
	TrackAnonymous    = "ANONYMOUS"     // Ley 1755/2015 art. 16 núm. 2 (C-951/2014)
	TrackSecondReview = "SECOND_REVIEW" // objected to the proposed resolution
)

// Stats is the KPI set of one slice. Each rate names its denominator.
type Stats struct {
	// Volume, by filing date in the window. Total excludes automatic rejections.
	Total    int `json:"total"`
	Rejected int `json:"rejected"` // security or irrelevant (spam) rejections

	// Current state (independent of the window).
	Pending             int `json:"pending"`             // the team still owes work (pending_backlog)
	Overdue             int `json:"overdue"`             // pending, not paused, past the legal deadline
	AwaitingInfo        int `json:"awaitingInfo"`        // term paused waiting for the petitioner (art. 17)
	InConformity        int `json:"inConformity"`        // answered, petitioner's conformity window open
	SecondReviewPending int `json:"secondReviewPending"` // objected, supplemental response not issued yet

	// deadline_compliance = AnsweredOnTime / ComplianceBase, where the base is every
	// case answered in the window with a legal deadline plus every case overdue now.
	Answered       int      `json:"answered"`
	AnsweredOnTime int      `json:"answeredOnTime"`
	ComplianceBase int      `json:"complianceBase"`
	ComplianceRate *float64 `json:"complianceRate"`

	// resolution_time: Colombian business days from filing to the first response,
	// over the cases answered in the window.
	AvgResolutionDays    *float64 `json:"avgResolutionDays"`
	MedianResolutionDays *float64 `json:"medianResolutionDays"`

	// objection_rate = Objected / Proposed, over responses proposed in the window.
	Proposed      int      `json:"proposed"`
	Objected      int      `json:"objected"`
	ObjectionRate *float64 `json:"objectionRate"`
	// reopened_cases: objections lodged against those responses (a case can be reopened once per proposal).
	ReopenEvents int `json:"reopenEvents"`

	// pii_redaction_events: identifiers masked before the AI, on cases filed in the window.
	PiiRedactions int `json:"piiRedactions"`
	CasesWithPii  int `json:"casesWithPii"`
}

// ProcedureRow is one Level 3 row.
type ProcedureRow struct {
	ProcedureID   string           `json:"procedureId"`
	LegalType     domain.LegalType `json:"legalType,omitempty"`
	StatutoryDays int              `json:"statutoryDays"`
	Stats         Stats            `json:"stats"`
}

// TrackRow is one special-track row (overlapping subset).
type TrackRow struct {
	Track string `json:"track"`
	Stats Stats  `json:"stats"`
}

// DepartmentRow is one Level 2 row with its own Level 3 breakdown. AreaID ""
// collects cases that were never routed (still analyzing, or no areas).
type DepartmentRow struct {
	AreaID     string         `json:"areaId"`
	Stats      Stats          `json:"stats"`
	Procedures []ProcedureRow `json:"procedures"`
	Tracks     []TrackRow     `json:"tracks"`
}

// Slice is the full hierarchy for one window.
type Slice struct {
	Org         Stats           `json:"org"`
	Procedures  []ProcedureRow  `json:"procedures"`
	Tracks      []TrackRow      `json:"tracks"`
	Departments []DepartmentRow `json:"departments"`
}

// Report is the precomputed KPI snapshot of a tenant (counts only: no case ids,
// names, subjects or any personal data).
type Report struct {
	GeneratedAt time.Time        `json:"generatedAt"`
	PackID      string           `json:"packId"`
	CaseCount   int              `json:"caseCount"`
	Windows     map[Window]Slice `json:"windows"`
}

// acc accumulates one slice; durations are kept to compute the median.
type acc struct {
	s    Stats
	days []int
}

func (a *acc) finish() Stats {
	s := a.s
	ratio := func(n, d int) *float64 {
		if d == 0 {
			return nil
		}
		v := float64(n) / float64(d)
		return &v
	}
	s.ComplianceRate = ratio(s.AnsweredOnTime, s.ComplianceBase)
	s.ObjectionRate = ratio(s.Objected, s.Proposed)
	if n := len(a.days); n > 0 {
		sort.Ints(a.days)
		sum := 0
		for _, d := range a.days {
			sum += d
		}
		avg := float64(sum) / float64(n)
		med := float64(a.days[n/2])
		if n%2 == 0 {
			med = float64(a.days[n/2-1]+a.days[n/2]) / 2
		}
		s.AvgResolutionDays, s.MedianResolutionDays = &avg, &med
	}
	return s
}

// key identifies one slice: dept "*" and proc "*" mean "all".
type key struct {
	w          Window
	dept, proc string
	track      string
}

const all = "*"

// responseAt is when the petitioner got the first response, if they did.
func responseAt(f domain.CaseFacts) *time.Time {
	if f.ProposedAt != nil {
		return f.ProposedAt
	}
	switch f.Status { // legacy CLOSED cases predate the conformity window
	case domain.StatusClosed, domain.StatusClosedConfirmed, domain.StatusClosedExpired:
		return f.ClosedAt
	}
	return nil
}

// effectiveStatus applies the lazy conformity settlement: a proposal whose
// window has passed is closed (CLOSED_EXPIRED) even before anyone opens it.
func effectiveStatus(f domain.CaseFacts, now time.Time) domain.CaseStatus {
	if f.Status == domain.StatusProposedResolution && f.ConformityDeadline != nil && now.After(*f.ConformityDeadline) {
		return domain.StatusClosedExpired
	}
	return f.Status
}

func in(t *time.Time, since time.Time) bool { return t != nil && !t.Before(since) }

// add folds one case into a slice for window w.
func (a *acc) add(f domain.CaseFacts, st domain.CaseStatus, since, now time.Time) {
	s := &a.s
	rejected := st == domain.StatusRejectedSecurity || st == domain.StatusRejectedIrrelevant
	if in(&f.CreatedAt, since) {
		if rejected {
			s.Rejected++
		} else {
			s.Total++
			s.PiiRedactions += f.PiiRedactions
			if f.PiiRedactions > 0 {
				s.CasesWithPii++
			}
		}
	}
	if rejected {
		return
	}

	overdue := false
	switch st {
	case domain.StatusReceived, domain.StatusAnalyzing, domain.StatusReadyForReview:
		s.Pending++
		if f.SlaDeadline != nil && now.After(*f.SlaDeadline) {
			s.Overdue++
			overdue = true
		}
	case domain.StatusAwaitingInfo:
		s.Pending++
		s.AwaitingInfo++
	case domain.StatusObjected:
		s.Pending++
		s.SecondReviewPending++
	case domain.StatusProposedResolution:
		s.InConformity++
	}

	if r := responseAt(f); in(r, since) {
		s.Answered++
		a.days = append(a.days, max(0, sla.BusinessDaysBetween(f.CreatedAt, *r)))
		if f.SlaDeadline != nil {
			s.ComplianceBase++
			if !r.After(*f.SlaDeadline) {
				s.AnsweredOnTime++
			}
		}
	}
	if overdue {
		s.ComplianceBase++
	}
	if in(f.ProposedAt, since) {
		s.Proposed++
		if f.ReopenCount > 0 || st == domain.StatusObjected {
			s.Objected++
			s.ReopenEvents += max(f.ReopenCount, 1)
		}
	}
}

// Build aggregates the facts of one tenant at instant now under pack.
func Build(facts []domain.CaseFacts, pack jurisdiction.Pack, now time.Time) Report {
	now = now.UTC()
	accs := map[key]*acc{}
	get := func(k key) *acc {
		a := accs[k]
		if a == nil {
			a = &acc{}
			accs[k] = a
		}
		return a
	}
	depts := map[string]bool{}
	procOf := map[domain.LegalType]jurisdiction.Procedure{}
	for _, p := range pack.Procedures {
		if p.LegalType != "" {
			procOf[p.LegalType] = p
		}
	}
	procID := func(t domain.LegalType) string {
		if p, ok := procOf[t]; ok {
			return p.ID
		}
		return "UNCLASSIFIED" // still analyzing, or rejected before classification
	}

	for _, f := range facts {
		st := effectiveStatus(f, now)
		dept, proc := f.PrimaryAreaID, procID(f.LegalType)
		depts[dept] = true
		var tracks []string
		if f.IsAnonymous {
			tracks = append(tracks, TrackAnonymous)
		}
		if f.ReopenCount > 0 || st == domain.StatusObjected {
			tracks = append(tracks, TrackSecondReview)
		}
		for _, w := range Windows {
			since := w.since(now)
			for _, d := range []string{all, dept} {
				for _, p := range []string{all, proc} {
					get(key{w, d, p, ""}).add(f, st, since, now)
				}
				for _, t := range tracks {
					get(key{w, d, all, t}).add(f, st, since, now)
				}
			}
		}
	}

	procRows := func(w Window, d string) []ProcedureRow {
		var rows []ProcedureRow
		for _, p := range pack.Procedures {
			if a, ok := accs[key{w, d, p.ID, ""}]; ok {
				rows = append(rows, ProcedureRow{ProcedureID: p.ID, LegalType: p.LegalType, StatutoryDays: p.StatutoryBusinessDays, Stats: a.finish()})
			}
		}
		if a, ok := accs[key{w, d, "UNCLASSIFIED", ""}]; ok {
			rows = append(rows, ProcedureRow{ProcedureID: "UNCLASSIFIED", Stats: a.finish()})
		}
		return rows
	}
	trackRows := func(w Window, d string) []TrackRow {
		var rows []TrackRow
		for _, t := range []string{TrackAnonymous, TrackSecondReview} {
			if a, ok := accs[key{w, d, all, t}]; ok {
				rows = append(rows, TrackRow{Track: t, Stats: a.finish()})
			}
		}
		return rows
	}
	deptIDs := make([]string, 0, len(depts))
	for d := range depts {
		deptIDs = append(deptIDs, d)
	}
	sort.Strings(deptIDs)

	r := Report{GeneratedAt: now, PackID: pack.PackID, CaseCount: len(facts), Windows: map[Window]Slice{}}
	for _, w := range Windows {
		sl := Slice{Org: get(key{w, all, all, ""}).finish(), Procedures: procRows(w, all), Tracks: trackRows(w, all)}
		for _, d := range deptIDs {
			sl.Departments = append(sl.Departments, DepartmentRow{
				AreaID: d, Stats: accs[key{w, d, all, ""}].finish(), Procedures: procRows(w, d), Tracks: trackRows(w, d),
			})
		}
		r.Windows[w] = sl
	}
	return r
}
