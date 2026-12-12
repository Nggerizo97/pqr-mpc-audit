package kpi

import (
	"slices"
	"testing"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/jurisdiction"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/sla"
)

var now = time.Date(2026, 11, 25, 17, 0, 0, 0, time.UTC)

func ago(d time.Duration) *time.Time { t := now.Add(-d); return &t }

const day = 24 * time.Hour

// scenario covers every branch: on time, late + objected, overdue, paused,
// rejected, outside the 30-day window, and a lazily expired conformity window.
func scenario() []domain.CaseFacts {
	return []domain.CaseFacts{
		{ID: "c1", PrimaryAreaID: "billing", LegalType: domain.LegalPeticion, Status: domain.StatusClosedConfirmed,
			CreatedAt: *ago(20 * day), ProposedAt: ago(10 * day), SlaDeadline: ago(5 * day), ClosedAt: ago(3 * day)},
		{ID: "c2", PrimaryAreaID: "billing", LegalType: domain.LegalPeticionDocumentos, Status: domain.StatusObjected, ReopenCount: 1,
			CreatedAt: *ago(40 * day), ProposedAt: ago(20 * day), SlaDeadline: ago(25 * day)},
		{ID: "c3", PrimaryAreaID: "legal", LegalType: domain.LegalConsulta, Status: domain.StatusReadyForReview,
			CreatedAt: *ago(5 * day), SlaDeadline: ago(time.Hour)},
		{ID: "c4", PrimaryAreaID: "legal", LegalType: domain.LegalQueja, Status: domain.StatusAwaitingInfo, IsAnonymous: true,
			CreatedAt: *ago(2 * day), SlaDeadline: ago(day)},
		{ID: "c5", Status: domain.StatusRejectedIrrelevant, CreatedAt: *ago(day)},
		{ID: "c6", PrimaryAreaID: "billing", LegalType: domain.LegalPeticion, Status: domain.StatusClosedExpired,
			CreatedAt: *ago(100 * day), ProposedAt: ago(95 * day), SlaDeadline: ago(80 * day), ClosedAt: ago(85 * day)},
		{ID: "c7", PrimaryAreaID: "legal", LegalType: domain.LegalReclamo, Status: domain.StatusProposedResolution, PiiRedactions: 3,
			CreatedAt: *ago(12 * day), ProposedAt: ago(6 * day), SlaDeadline: ago(day), ConformityDeadline: ago(time.Hour)},
	}
}

func rate(p *float64) float64 {
	if p == nil {
		return -1
	}
	return *p
}

func TestOrganizationOverview(t *testing.T) {
	r := Build(scenario(), jurisdiction.Default(), now)
	o := r.Windows[Window30d].Org
	check := func(name string, got, want int) {
		t.Helper()
		if got != want {
			t.Errorf("30d %s = %d, want %d", name, got, want)
		}
	}
	check("total", o.Total, 4) // c1 c3 c4 c7 (c2, c6 filed earlier; c5 rejected)
	check("rejected", o.Rejected, 1)
	check("pending", o.Pending, 3) // c2 objected, c3, c4
	check("overdue", o.Overdue, 1) // c3 only: c4's term is paused
	check("awaitingInfo", o.AwaitingInfo, 1)
	check("inConformity", o.InConformity, 0) // c7's window expired: settled lazily
	check("secondReviewPending", o.SecondReviewPending, 1)
	check("answered", o.Answered, 3)             // c1 c2 c7 answered in the window
	check("answeredOnTime", o.AnsweredOnTime, 2) // c2 was late
	check("complianceBase", o.ComplianceBase, 4) // 3 answered + 1 overdue now
	check("proposed", o.Proposed, 3)
	check("objected", o.Objected, 1)
	check("reopenEvents", o.ReopenEvents, 1)
	check("piiRedactions", o.PiiRedactions, 3)
	check("casesWithPii", o.CasesWithPii, 1)
	if rate(o.ComplianceRate) != 0.5 {
		t.Errorf("compliance = %v, want 0.5", rate(o.ComplianceRate))
	}
	if got := rate(o.ObjectionRate); got < 0.333 || got > 0.334 {
		t.Errorf("objection rate = %v, want 1/3", got)
	}
	days := []int{
		sla.BusinessDaysBetween(*ago(20 * day), *ago(10 * day)),
		sla.BusinessDaysBetween(*ago(40 * day), *ago(20 * day)),
		sla.BusinessDaysBetween(*ago(12 * day), *ago(6 * day)),
	}
	slices.Sort(days)
	wantAvg := float64(days[0]+days[1]+days[2]) / 3
	if o.AvgResolutionDays == nil || *o.AvgResolutionDays != wantAvg || *o.MedianResolutionDays != float64(days[1]) {
		t.Errorf("resolution avg/median = %v/%v, want %v/%v", o.AvgResolutionDays, o.MedianResolutionDays, wantAvg, days[1])
	}

	all := r.Windows[WindowAll].Org
	if all.Total != 6 || all.Answered != 4 || all.AnsweredOnTime != 3 || rate(all.ComplianceRate) != 0.6 {
		t.Errorf("all-time: total %d answered %d onTime %d rate %v", all.Total, all.Answered, all.AnsweredOnTime, rate(all.ComplianceRate))
	}
	if all.Pending != o.Pending || all.Overdue != o.Overdue {
		t.Error("current-state metrics must not depend on the window")
	}
}

// Level 2 never double counts: departments add up to the organization.
func TestDepartmentsAddUpToTheOrganization(t *testing.T) {
	r := Build(scenario(), jurisdiction.Default(), now)
	for _, w := range Windows {
		sl := r.Windows[w]
		var sum Stats
		for _, d := range sl.Departments {
			sum.Total += d.Stats.Total
			sum.Rejected += d.Stats.Rejected
			sum.Pending += d.Stats.Pending
			sum.Overdue += d.Stats.Overdue
			sum.Answered += d.Stats.Answered
			sum.ComplianceBase += d.Stats.ComplianceBase
			sum.Proposed += d.Stats.Proposed
			sum.PiiRedactions += d.Stats.PiiRedactions
		}
		o := sl.Org
		if sum.Total != o.Total || sum.Rejected != o.Rejected || sum.Pending != o.Pending || sum.Overdue != o.Overdue ||
			sum.Answered != o.Answered || sum.ComplianceBase != o.ComplianceBase || sum.Proposed != o.Proposed || sum.PiiRedactions != o.PiiRedactions {
			t.Errorf("%s: departments %+v do not add up to org %+v", w, sum, o)
		}
		var procTotal int
		for _, p := range sl.Procedures {
			procTotal += p.Stats.Total + p.Stats.Rejected
		}
		if procTotal != o.Total+o.Rejected {
			t.Errorf("%s: procedures add up to %d, want %d", w, procTotal, o.Total+o.Rejected)
		}
	}

	byID := map[string]DepartmentRow{}
	for _, d := range r.Windows[Window30d].Departments {
		byID[d.AreaID] = d
	}
	legal := byID["legal"].Stats
	if legal.Total != 3 || legal.Overdue != 1 || legal.Answered != 1 || legal.ComplianceBase != 2 || rate(legal.ComplianceRate) != 0.5 {
		t.Errorf("legal: %+v", legal)
	}
	billing := byID["billing"].Stats
	if billing.Total != 1 || billing.ObjectionRate == nil || rate(billing.ObjectionRate) != 0.5 {
		t.Errorf("billing: total %d objection %v", billing.Total, rate(billing.ObjectionRate))
	}
	if byID[""].Stats.Rejected != 1 || byID[""].Stats.Total != 0 {
		t.Errorf("unrouted bucket: %+v", byID[""].Stats)
	}
	if len(byID["legal"].Procedures) != 3 {
		t.Errorf("legal procedures: %+v", byID["legal"].Procedures)
	}
}

func TestProceduresUseThePackAndTracksOverlap(t *testing.T) {
	r := Build(scenario(), jurisdiction.Default(), now)
	sl := r.Windows[Window30d]
	got := map[string]ProcedureRow{}
	for _, p := range sl.Procedures {
		got[p.ProcedureID] = p
	}
	if p := got["PETICION_DOCUMENTOS"]; p.StatutoryDays != 10 || p.Stats.SecondReviewPending != 1 {
		t.Errorf("PETICION_DOCUMENTOS row: %+v", p)
	}
	if p := got["CONSULTA"]; p.StatutoryDays != 30 || p.Stats.Overdue != 1 {
		t.Errorf("CONSULTA row: %+v", p)
	}
	if p := got["UNCLASSIFIED"]; p.Stats.Rejected != 1 {
		t.Errorf("UNCLASSIFIED row: %+v", p)
	}
	if _, ok := got["HABEAS_DATA_CONSULTA"]; ok {
		t.Error("procedures without cases must be omitted")
	}
	tracks := map[string]Stats{}
	for _, tr := range sl.Tracks {
		tracks[tr.Track] = tr.Stats
	}
	if tracks[TrackAnonymous].Total != 1 || tracks[TrackAnonymous].AwaitingInfo != 1 {
		t.Errorf("anonymous track: %+v", tracks[TrackAnonymous])
	}
	if tracks[TrackSecondReview].SecondReviewPending != 1 || tracks[TrackSecondReview].Objected != 1 {
		t.Errorf("second-review track: %+v", tracks[TrackSecondReview])
	}
}

func TestEmptyTenantHasNoMisleadingRates(t *testing.T) {
	r := Build(nil, jurisdiction.Default(), now)
	o := r.Windows[Window30d].Org
	if o.ComplianceRate != nil || o.ObjectionRate != nil || o.AvgResolutionDays != nil || o.MedianResolutionDays != nil {
		t.Errorf("rates must be nil (n/a) without a denominator: %+v", o)
	}
	if len(r.Windows) != len(Windows) {
		t.Errorf("every window must be present, got %d", len(r.Windows))
	}
}

func TestMetricConfiguration(t *testing.T) {
	if got := ActiveFor(nil); !slices.Equal(got, Catalog) {
		t.Errorf("records without config keep every KPI: %v", got)
	}
	disabled, err := DisabledFrom([]string{"deadline_compliance", "pending_backlog"})
	if err != nil {
		t.Fatal(err)
	}
	active := ActiveFor(disabled)
	if !slices.Equal(active, []Metric{DeadlineCompliance, PendingBacklog}) {
		t.Errorf("active = %v", active)
	}
	if d, _ := DisabledFrom(nil); len(d) != len(Catalog) || len(ActiveFor(d)) != 0 {
		t.Errorf("disabling everything must be representable: %v", d)
	}
	if _, err := DisabledFrom([]string{"nps"}); err == nil {
		t.Error("unknown KPIs must be rejected")
	}
}

// The pack validator keeps its own copy of the catalog (import cycle): they must match.
func TestPackValidatorKnowsTheCatalog(t *testing.T) {
	p := jurisdiction.Default()
	p.Procedures = slices.Clone(p.Procedures)
	for _, m := range Catalog {
		p.Procedures[0].DefaultMetrics = []string{string(m)}
		if err := p.Validate(); err != nil {
			t.Errorf("catalog metric %s rejected by the pack validator: %v", m, err)
		}
	}
}

func TestSnapshotRoundTripIsCompactAndPIIFree(t *testing.T) {
	var facts []domain.CaseFacts
	for i := 0; i < 200; i++ {
		f := scenario()[i%7]
		f.PrimaryAreaID = []string{"a1", "a2", "a3", "a4", "a5", "a6", "a7", "a8"}[i%8]
		facts = append(facts, f)
	}
	r := Build(facts, jurisdiction.Default(), now)
	b, err := Encode(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) > 24<<10 {
		t.Errorf("snapshot for 8 departments is %d bytes; keep it small (read units per view)", len(b))
	}
	back, err := Decode(b)
	if err != nil || back.CaseCount != 200 || back.Windows[Window90d].Org.Total != r.Windows[Window90d].Org.Total {
		t.Fatalf("round trip: %v %+v", err, back.Windows[Window90d].Org)
	}
	if Fresh(now.Add(-SnapshotTTL), now) || !Fresh(now.Add(-time.Minute), now) || Fresh(now.Add(time.Hour), now) {
		t.Error("freshness window")
	}
}
