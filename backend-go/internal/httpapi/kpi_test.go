package httpapi

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/service"
)

type kpiResp struct {
	Scope       string
	PackID      string
	GeneratedAt time.Time
	Org         *struct{ Total, Pending, PiiRedactions, CasesWithPii int }
	Departments []struct {
		AreaID, Name, Status string
		ActiveKpis           []string
		Stats                struct{ Total int }
	}
}

func TestKPIEndpointsRBACConfigAndSnapshot(t *testing.T) {
	e := newEnv(t)
	clock := time.Now().UTC()
	e.deps.Now = func() time.Time { return clock }
	admin := e.signup("Conjunto Altos del Río", "900.555.123-4", "admin@altos.co")

	var mint struct {
		RawAPIKey string `json:"rawApiKey"`
	}
	e.call("POST", "/v1/console/apikeys", admin, "", map[string]string{"label": "web"}, 201, &mint)
	withPII := map[string]any{
		"remitterName": "Luis Díaz", "remitterEmail": "luis@example.co", "subject": "Cobro duplicado en la factura",
		"body": "Me cobraron dos veces la cuota. Mi cédula es 1.020.345.678 y mi celular 300 123 4567, solicito el reembolso.",
	}
	var ing service.IngestResult
	e.call("POST", "/v1/pqr/ingest", "", mint.RawAPIKey, withPII, 202, &ing)
	e.call("POST", "/v1/pqr/ingest", "", mint.RawAPIKey, pazYSalvo, 202, nil)

	var k kpiResp
	raw := e.call("GET", "/v1/console/kpis", admin, "", nil, 200, &k)
	if k.Scope != "organization" || k.PackID != "CO-LEGAL-001" || k.Org == nil || k.Org.Total != 2 || k.Org.Pending != 2 {
		t.Fatalf("admin view: %+v org=%+v", k, k.Org)
	}
	if k.Org.PiiRedactions != 2 || k.Org.CasesWithPii != 1 {
		t.Errorf("pii redactions: %+v (want the ID and the phone)", k.Org)
	}
	b, _ := json.Marshal(raw)
	for _, leak := range []string{"luis", "Luis", "1.020.345.678", "300 123", "paz y salvo", ing.RadicadoNumber, ing.CaseID} {
		if strings.Contains(string(b), leak) {
			t.Fatalf("KPI view must hold counts only, found %q", leak)
		}
	}
	areaTotal, billing := 0, ""
	for _, d := range k.Departments {
		areaTotal += d.Stats.Total
		if len(d.ActiveKpis) != 6 && d.Status == service.KPIDeptActive {
			t.Errorf("new departments show every KPI: %+v", d)
		}
		if strings.Contains(strings.ToLower(d.Name), "factur") || strings.Contains(strings.ToLower(d.Name), "cartera") {
			billing = d.AreaID
		}
	}
	if areaTotal != k.Org.Total {
		t.Errorf("departments add up to %d, org says %d", areaTotal, k.Org.Total)
	}
	if billing == "" {
		billing = k.Departments[0].AreaID
	}

	// Department KPI configuration (validated, persisted, reflected immediately).
	e.call("PUT", "/v1/console/areas/"+billing+"/kpis", admin, "", map[string]any{"activeKpis": []string{"nps"}}, 400, nil)
	var upd struct {
		Area struct{ ActiveKpis []string } `json:"area"`
	}
	e.call("PUT", "/v1/console/areas/"+billing+"/kpis", admin, "", map[string]any{"activeKpis": []string{"pending_backlog", "deadline_compliance"}}, 200, &upd)
	if strings.Join(upd.Area.ActiveKpis, ",") != "deadline_compliance,pending_backlog" {
		t.Fatalf("active kpis: %v", upd.Area.ActiveKpis)
	}
	e.call("GET", "/v1/console/kpis", admin, "", nil, 200, &k)
	for _, d := range k.Departments {
		if d.AreaID == billing && len(d.ActiveKpis) != 2 {
			t.Errorf("config not reflected: %+v", d)
		}
	}
	// Editing the department elsewhere keeps its KPI choice.
	e.call("PUT", "/v1/console/areas/"+billing, admin, "", map[string]any{"name": "Cartera", "kind": "BILLING", "specialistName": "Ana", "slaBusinessDays": 10}, 200, &upd)
	if len(upd.Area.ActiveKpis) != 2 {
		t.Errorf("area edit dropped the KPI config: %v", upd.Area.ActiveKpis)
	}

	// Snapshot: shared and reused while fresh; manual refresh is rate-limited.
	first := k.GeneratedAt
	e.call("POST", "/v1/pqr/ingest", "", mint.RawAPIKey, multiArea, 202, nil)
	e.call("GET", "/v1/console/kpis?refresh=1", admin, "", nil, 200, &k)
	if k.Org.Total != 2 || !k.GeneratedAt.Equal(first) {
		t.Fatalf("refresh within %s must reuse the snapshot: total %d", 30*time.Second, k.Org.Total)
	}
	clock = clock.Add(31 * time.Second)
	e.call("GET", "/v1/console/kpis?refresh=1", admin, "", nil, 200, &k)
	if k.Org.Total != 3 {
		t.Fatalf("manual refresh after the interval must rebuild: total %d", k.Org.Total)
	}
	clock = clock.Add(6 * time.Minute)
	e.call("GET", "/v1/console/kpis?window=all", admin, "", nil, 200, &k)
	if !k.GeneratedAt.Equal(clock) {
		t.Error("a stale snapshot must be rebuilt on read")
	}
	e.call("GET", "/v1/console/kpis?window=7d", admin, "", nil, 400, nil)

	// Specialist: own department only, no organization totals, no catalog admin.
	e.call("POST", "/v1/console/team", admin, "", map[string]string{"fullName": "Pedro Pérez", "email": "pedro@altos.co",
		"areaId": billing, "role": "SPECIALIST", "temporaryPassword": "Temp-Passw0rd"}, 201, nil)
	var spec struct{ Token string }
	e.call("POST", "/v1/auth/login", "", "", map[string]string{"email": "pedro@altos.co", "password": "Temp-Passw0rd"}, 200, &spec)
	var ks kpiResp
	e.call("GET", "/v1/console/kpis", spec.Token, "", nil, 200, &ks)
	if ks.Scope != "department" || ks.Org != nil || len(ks.Departments) != 1 || ks.Departments[0].AreaID != billing {
		t.Fatalf("specialist view: %+v", ks)
	}
	e.call("PUT", "/v1/console/areas/"+billing+"/kpis", spec.Token, "", map[string]any{"activeKpis": []string{}}, 403, nil)
	e.call("GET", "/v1/console/jurisdictions", spec.Token, "", nil, 403, nil)

	var cat struct {
		ActivePackID string `json:"activePackId"`
		Packs        []struct {
			PackID, Status string `json:"-"`
		}
	}
	rawCat := e.call("GET", "/v1/console/jurisdictions", admin, "", nil, 200, &cat)
	packs := rawCat["packs"].([]any)
	if cat.ActivePackID != "CO-LEGAL-001" || len(packs) < 3 || packs[0].(map[string]any)["status"] != "approved" {
		t.Fatalf("catalog: %v", rawCat)
	}
}
