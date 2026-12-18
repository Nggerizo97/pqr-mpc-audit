package httpapi

import (
	"context"
	"testing"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/service"
)

// A removed department leaves the console but keeps its name in analytics,
// so two removed departments are never shown as identical rows.
func TestDeletedDepartmentKeepsItsNameInAnalytics(t *testing.T) {
	e := newEnv(t)
	clock := time.Now().UTC()
	e.deps.Now = func() time.Time { return clock }
	admin := e.signup("Conjunto Altos del Río", "900.555.123-4", "admin@altos.co")

	var mint struct {
		RawAPIKey string `json:"rawApiKey"`
	}
	e.call("POST", "/v1/console/apikeys", admin, "", map[string]string{"label": "web"}, 201, &mint)
	e.call("POST", "/v1/pqr/ingest", "", mint.RawAPIKey, pazYSalvo, 202, nil)

	var k kpiResp
	e.call("GET", "/v1/console/kpis", admin, "", nil, 200, &k)
	target, name := "", ""
	for _, d := range k.Departments {
		if d.Status == service.KPIDeptActive && d.Stats.Total > 0 {
			target, name = d.AreaID, d.Name
		}
	}
	if target == "" {
		t.Fatalf("no routed department: %+v", k.Departments)
	}

	e.call("DELETE", "/v1/console/areas/"+target, admin, "", nil, 200, nil)
	e.call("DELETE", "/v1/console/areas/"+target, admin, "", nil, 404, nil)
	e.call("PUT", "/v1/console/areas/"+target, admin, "", map[string]any{"name": "X", "kind": "GENERAL", "specialistName": "Ana", "slaBusinessDays": 10}, 404, nil)

	var list struct{ Items []struct{ ID string } }
	e.call("GET", "/v1/console/areas", admin, "", nil, 200, &list)
	for _, a := range list.Items {
		if a.ID == target {
			t.Fatal("a removed department must leave the console list")
		}
	}

	retired, err := e.store.ListRetiredAreas(context.Background(), tenantOf(t, e, admin))
	if err != nil || len(retired) != 1 || retired[0].ID != target || retired[0].Name != name {
		t.Fatalf("retired record: %+v err=%v", retired, err)
	}
	if r := retired[0]; r.SpecialistName != "" || r.SpecialistEmailEnc != "" || r.SpecialistEmailMasked != "" || r.RetiredAt == nil {
		t.Errorf("a retired department keeps only its id, name and kind: %+v", r)
	}

	clock = clock.Add(6 * time.Minute) // past the snapshot TTL
	e.call("GET", "/v1/console/kpis", admin, "", nil, 200, &k)
	found := false
	for _, d := range k.Departments {
		if d.AreaID == target {
			found = true
			if d.Status != service.KPIDeptDeleted || d.Name != name || d.Stats.Total != 1 {
				t.Errorf("removed department row: %+v (want DELETED, %q, 1 case)", d, name)
			}
		}
	}
	if !found {
		t.Fatal("the removed department's cases must still be reported")
	}
}

func tenantOf(t *testing.T, e *env, token string) string {
	t.Helper()
	var me struct{ Tenant struct{ ID string } }
	e.call("GET", "/v1/console/me", token, "", nil, 200, &me)
	if me.Tenant.ID == "" {
		t.Fatal("no tenant id in /v1/console/me")
	}
	return me.Tenant.ID
}
