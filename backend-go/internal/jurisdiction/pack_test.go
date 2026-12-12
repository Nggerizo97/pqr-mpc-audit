package jurisdiction

import (
	"encoding/json"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
)

func TestBuiltinCatalogIsValid(t *testing.T) {
	c, err := LoadFS(packFiles)
	if err != nil {
		t.Fatalf("embedded catalog: %v", err)
	}
	if len(c.Packs) < 3 {
		t.Fatalf("want CO + example packs, got %d", len(c.Packs))
	}
	if c.Packs[0].PackID != DefaultPackID || c.Packs[0].Status != StatusApproved {
		t.Fatalf("approved default pack must sort first, got %s (%s)", c.Packs[0].PackID, c.Packs[0].Status)
	}
	for _, p := range c.Packs[1:] {
		if p.Status == StatusApproved {
			t.Errorf("%s: only CO-LEGAL-001 is approved today; example packs must stay draft/under_review", p.PackID)
		}
		for _, s := range p.LegalSources {
			if s.Verified {
				t.Errorf("%s: example pack source %q must not claim verification", p.PackID, s.Name)
			}
		}
	}
}

// The default pack drives deadlines: every legal type the classifier can emit
// must have its statutory term (Ley 1755 de 2015 art. 14; Ley 142 de 1994 art. 158).
func TestDefaultPackCoversEveryLegalTypeWithStatutoryTerms(t *testing.T) {
	want := map[domain.LegalType]int{
		domain.LegalPeticion: 15, domain.LegalPeticionDocumentos: 10, domain.LegalConsulta: 30,
		domain.LegalQueja: 15, domain.LegalReclamo: 15, domain.LegalRecurso: 15,
	}
	got := Default().BusinessDaysByLegalType()
	if len(got) != len(want) {
		t.Fatalf("legal types: got %v want %v", got, want)
	}
	for lt, d := range want {
		if got[lt] != d {
			t.Errorf("%s: got %d business days, want %d", lt, got[lt], d)
		}
	}
}

func validPack() Pack {
	return Pack{
		PackID: "PE-LEGAL-001", Country: "PE", CountryName: "Perú", Language: "es-PE", Version: "1.0.0",
		Status: StatusApproved, Summary: "test",
		Procedures: []Procedure{{
			ID: "PETICION", Name: "Petición", LegalType: domain.LegalPeticion, StatutoryBusinessDays: 15,
			LegalBasis: "Ley X art. 1", WorkflowStates: []string{"RECEIVED", "CLOSED_CONFIRMED"},
			AIAssignment:   AIAssignment{Mode: AssignmentSuggested, HumanOverride: true},
			DefaultMetrics: []string{"deadline_compliance"},
		}},
		LegalSources: []LegalSource{{Name: "Ley X", ReferenceURL: "https://example.gob/ley-x", Verified: true, ReviewedBy: "Counsel", VerifiedOn: "2026-12-01"}},
		Governance: Governance{
			SubmittedBy:         "Contributor",
			TechnicalValidation: Check{Status: ValidationPassed, By: "CI", On: "2026-12-01"},
			LegalValidation:     Check{Status: ValidationPassed, By: "Counsel", On: "2026-12-01"},
			ApprovedBy:          "Platform", ApprovedOn: "2026-12-02",
		},
	}
}

func TestValidateRules(t *testing.T) {
	if err := validPack().Validate(); err != nil {
		t.Fatalf("baseline pack must be valid: %v", err)
	}
	cases := []struct {
		name   string
		mutate func(p *Pack)
		want   string
	}{
		{"bad id", func(p *Pack) { p.PackID = "peru-1" }, "pack_id"},
		{"id/country mismatch", func(p *Pack) { p.Country = "CL" }, "must start with its country"},
		{"bad language", func(p *Pack) { p.Language = "Spanish" }, "language"},
		{"bad version", func(p *Pack) { p.Version = "v1" }, "semver"},
		{"bad status", func(p *Pack) { p.Status = "live" }, "status"},
		{"no procedures", func(p *Pack) { p.Procedures = nil }, "at least one procedure"},
		{"ai without human override", func(p *Pack) { p.Procedures[0].AIAssignment.HumanOverride = false }, "human_override"},
		{"ai_suggested without legal type", func(p *Pack) { p.Procedures[0].LegalType = "" }, "need a legal_type"},
		{"unknown legal type", func(p *Pack) { p.Procedures[0].LegalType = "TUTELA" }, "unknown legal_type"},
		{"duplicate legal type", func(p *Pack) {
			dup := p.Procedures[0]
			dup.ID = "PETICION_2"
			p.Procedures = append(p.Procedures, dup)
		}, "mapped twice"},
		{"zero days when approved", func(p *Pack) { p.Procedures[0].StatutoryBusinessDays = 0; p.Procedures[0].TermNote = "tbd" }, "0 days"},
		{"unknown workflow state", func(p *Pack) { p.Procedures[0].WorkflowStates = []string{"ESCALATED"} }, "not a state"},
		{"metric outside catalog", func(p *Pack) { p.Procedures[0].DefaultMetrics = []string{"nps"} }, "KPI catalog"},
		{"unverified source in approved pack", func(p *Pack) { p.LegalSources[0].Verified = false }, "must be verified"},
		{"verified source without reviewer", func(p *Pack) { p.LegalSources[0].ReviewedBy = "" }, "reviewed_by"},
		{"relative source url", func(p *Pack) { p.LegalSources[0].ReferenceURL = "/ley-x" }, "reference_url"},
		{"approved with pending legal validation", func(p *Pack) { p.Governance.LegalValidation = Check{Status: ValidationPending} }, "legal_validation must be passed"},
		{"approved without approver", func(p *Pack) { p.Governance.ApprovedBy = "" }, "approved_by"},
		{"draft naming an approver", func(p *Pack) {
			p.Status = StatusDraft
		}, "only approved packs may name an approver"},
	}
	for _, tc := range cases {
		p := validPack()
		tc.mutate(&p)
		err := p.Validate()
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want error containing %q", tc.name, err, tc.want)
		}
	}
}

func TestDraftPackMayLeaveTermsOpen(t *testing.T) {
	p := validPack()
	p.Status = StatusDraft
	p.Governance = Governance{SubmittedBy: "Contributor", TechnicalValidation: Check{Status: ValidationPending}, LegalValidation: Check{Status: ValidationPending}}
	p.LegalSources[0] = LegalSource{Name: "Ley X", ReferenceURL: "https://example.gob/ley-x"}
	p.Procedures[0].StatutoryBusinessDays, p.Procedures[0].TermNote = 0, "pending legal research"
	if err := p.Validate(); err != nil {
		t.Fatalf("draft with open terms should validate: %v", err)
	}
	p.Procedures[0].TermNote = ""
	if err := p.Validate(); err == nil {
		t.Fatal("a 0-day term must explain itself in term_note")
	}
}

func TestLoadRejectsUnknownFieldsDuplicatesAndTwoApprovedPacks(t *testing.T) {
	co, _ := packFiles.ReadFile("packs/co-legal-001.json")
	pe, _ := json.Marshal(validPack())

	typo := strings.Replace(string(pe), `"statutory_business_days"`, `"statutory_bussiness_days"`, 1)
	if _, err := LoadFS(fstest.MapFS{"packs/co.json": {Data: co}, "packs/pe.json": {Data: []byte(typo)}}); err == nil ||
		!strings.Contains(err.Error(), "unknown field") {
		t.Errorf("typo'd field: got %v", err)
	}

	if _, err := LoadFS(fstest.MapFS{"packs/co.json": {Data: co}, "packs/co2.json": {Data: co}}); err == nil ||
		!strings.Contains(err.Error(), "duplicate pack_id") {
		t.Errorf("duplicate id: got %v", err)
	}

	co2 := validPack()
	co2.PackID, co2.Country = "CO-LEGAL-002", "CO"
	b, _ := json.Marshal(co2)
	if _, err := LoadFS(fstest.MapFS{"packs/co.json": {Data: co}, "packs/co2.json": {Data: b}}); err == nil ||
		!strings.Contains(err.Error(), "both approved") {
		t.Errorf("two approved packs for CO: got %v", err)
	}

	if _, err := LoadFS(fstest.MapFS{"packs/pe.json": {Data: pe}}); err == nil || !strings.Contains(err.Error(), "default pack") {
		t.Errorf("missing default: got %v", err)
	}
}
