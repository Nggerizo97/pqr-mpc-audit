package service

import (
	"context"
	"log"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/auth"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/jurisdiction"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/kpi"
)

// Department row statuses in the KPI view.
const (
	KPIDeptActive   = "ACTIVE"
	KPIDeptDeleted  = "DELETED"  // the area was removed; its retained cases still count
	KPIDeptUnrouted = "UNROUTED" // cases with no primary area (analyzing or rejected)
)

// KPIDepartment is a Level 2 row joined with the department's current settings.
type KPIDepartment struct {
	kpi.DepartmentRow
	Name       string       `json:"name"`
	Kind       string       `json:"kind,omitempty"`
	Status     string       `json:"status"`
	ActiveKpis []kpi.Metric `json:"activeKpis"`
}

// KPIView is the Executive Analytics payload for one window. Admins get the
// whole organization; specialists get only their own department.
type KPIView struct {
	GeneratedAt   time.Time          `json:"generatedAt"`
	NextRefreshAt time.Time          `json:"nextRefreshAt"`
	PackID        string             `json:"packId"`
	Window        kpi.Window         `json:"window"`
	Scope         string             `json:"scope"` // organization | department
	Catalog       []kpi.Metric       `json:"catalog"`
	Org           *kpi.Stats         `json:"org,omitempty"`
	Procedures    []kpi.ProcedureRow `json:"procedures"`
	Tracks        []kpi.TrackRow     `json:"tracks"`
	Departments   []KPIDepartment    `json:"departments"`
}

// kpiReport serves the tenant's shared snapshot while it is fresh and rebuilds
// it otherwise (or on a manual refresh, at most once per MinRefreshInterval).
// Cost per dashboard view: one small GetItem; per rebuild: one lean index query
// plus one PutItem of a few KB, whatever the number of users.
func (d *Deps) kpiReport(ctx context.Context, tenantID string, refresh bool) (kpi.Report, error) {
	now := d.now()
	if b, generated, err := d.Store.GetKpiSnapshot(ctx, tenantID); err == nil && kpi.Fresh(generated, now) &&
		(!refresh || now.Sub(generated) < kpi.MinRefreshInterval) {
		if r, err := kpi.Decode(b); err == nil {
			return r, nil
		}
	}
	facts, err := d.Store.ListCaseFacts(ctx, tenantID)
	if err != nil {
		return kpi.Report{}, err
	}
	r := kpi.Build(facts, jurisdiction.Default(), now)
	if b, err := kpi.Encode(r); err == nil {
		if err := d.Store.PutKpiSnapshot(ctx, tenantID, b, r.GeneratedAt); err != nil {
			log.Printf("kpi snapshot for tenant %s not stored: %v", tenantID, err) // served anyway
		}
	}
	return r, nil
}

// KPIs returns the analytics view for window w, scoped by role.
func (d *Deps) KPIs(ctx context.Context, p auth.Principal, w kpi.Window, refresh bool) (KPIView, *APIError) {
	valid := false
	for _, x := range kpi.Windows {
		valid = valid || x == w
	}
	if !valid {
		return KPIView{}, apiErr(400, "validation_error", "window must be 30d, 90d or all")
	}
	r, err := d.kpiReport(ctx, p.TenantID, refresh)
	if err != nil {
		return KPIView{}, apiErr(500, "internal", "could not compute KPIs")
	}
	areas, err := d.Store.ListAreas(ctx, p.TenantID)
	if err != nil {
		return KPIView{}, apiErr(500, "internal", "storage error")
	}
	sl := r.Windows[w]
	retiredNames := map[string]string{}
	if p.IsAdmin() {
		retired, err := d.Store.ListRetiredAreas(ctx, p.TenantID)
		if err != nil {
			return KPIView{}, apiErr(500, "internal", "storage error")
		}
		for _, a := range retired {
			retiredNames[a.ID] = a.Name
		}
	}
	v := KPIView{
		GeneratedAt: r.GeneratedAt, NextRefreshAt: r.GeneratedAt.Add(kpi.MinRefreshInterval), PackID: r.PackID,
		Window: w, Catalog: kpi.Catalog, Procedures: []kpi.ProcedureRow{}, Tracks: []kpi.TrackRow{}, Departments: []KPIDepartment{},
	}

	rows := map[string]kpi.DepartmentRow{}
	for _, dr := range sl.Departments {
		rows[dr.AreaID] = dr
	}
	join := func(a domain.DepartmentArea) KPIDepartment {
		dr, ok := rows[a.ID]
		if !ok {
			dr = kpi.DepartmentRow{AreaID: a.ID}
		}
		delete(rows, a.ID)
		if dr.Procedures == nil {
			dr.Procedures = []kpi.ProcedureRow{}
		}
		if dr.Tracks == nil {
			dr.Tracks = []kpi.TrackRow{}
		}
		return KPIDepartment{DepartmentRow: dr, Name: a.Name, Kind: a.Kind, Status: KPIDeptActive, ActiveKpis: kpi.ActiveFor(a.DisabledKpis)}
	}

	if !p.IsAdmin() {
		v.Scope = "department"
		for _, a := range areas {
			if p.AreaID != "" && a.ID == p.AreaID {
				dept := join(a)
				v.Departments = append(v.Departments, dept)
				v.Procedures, v.Tracks = dept.Procedures, dept.Tracks
			}
		}
		return v, nil
	}

	v.Scope = "organization"
	org := sl.Org
	v.Org = &org
	if sl.Procedures != nil {
		v.Procedures = sl.Procedures
	}
	if sl.Tracks != nil {
		v.Tracks = sl.Tracks
	}
	for _, a := range areas {
		v.Departments = append(v.Departments, join(a))
	}
	for _, dr := range sl.Departments { // remaining rows: unrouted, or areas deleted since
		if _, left := rows[dr.AreaID]; !left {
			continue
		}
		if dr.Procedures == nil {
			dr.Procedures = []kpi.ProcedureRow{}
		}
		if dr.Tracks == nil {
			dr.Tracks = []kpi.TrackRow{}
		}
		status := KPIDeptDeleted
		if dr.AreaID == "" {
			status = KPIDeptUnrouted
		}
		// Name stays empty for areas removed before retirement kept their records.
		v.Departments = append(v.Departments, KPIDepartment{DepartmentRow: dr, Name: retiredNames[dr.AreaID], Status: status, ActiveKpis: kpi.Catalog})
	}
	return v, nil
}
