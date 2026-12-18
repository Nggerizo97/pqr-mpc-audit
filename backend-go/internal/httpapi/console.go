package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/auth"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/jurisdiction"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/kpi"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/repository"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/security"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/service"
)

func storeErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, repository.ErrNotFound):
		writeErr(w, bad(404, "not_found", "not found"))
	case errors.Is(err, repository.ErrConflict):
		writeErr(w, bad(409, "conflict", "the item changed state; reload and retry"))
	default:
		writeErr(w, bad(500, "internal", "storage error"))
	}
}

func meResponse(ctx context.Context, d *service.Deps, p auth.Principal) (map[string]any, error) {
	t, err := d.Store.GetTenant(ctx, p.TenantID)
	if err != nil {
		return nil, err
	}
	u, err := d.Store.GetUser(ctx, p.UserID)
	if err != nil {
		return nil, err
	}
	areas, _ := d.Store.ListAreas(ctx, p.TenantID)
	out := map[string]any{"tenant": tenantView(t, p.IsAdmin()), "user": userView(u, areas)}
	if p.IsAdmin() {
		out["areas"] = areaViews(areas)
	}
	return out, nil
}

// loadCase fetches a case and enforces RBAC (404 rather than 403 so a
// specialist cannot probe for other areas' case ids).
func loadCase(w http.ResponseWriter, r *http.Request, d *service.Deps, p auth.Principal) (domain.PqrCase, bool) {
	c, err := d.Store.GetPqrCase(r.Context(), p.TenantID, r.PathValue("id"))
	if err != nil || !service.CanAccessCase(p, c) {
		writeErr(w, bad(404, "not_found", "case not found"))
		return domain.PqrCase{}, false
	}
	return c, true
}

// RegisterConsole mounts the tenant dashboard API (local server and the AWS
// console-api Lambda). Every handler is RBAC-guarded and returns masked views.
func RegisterConsole(mux *http.ServeMux, d *service.Deps, a auth.Authenticator) {
	any_ := func(pattern string, fn authedHandler) { mux.HandleFunc(pattern, withAuth(a, fn)) }
	admin := func(pattern string, fn authedHandler) { mux.HandleFunc(pattern, withAdmin(a, fn)) }

	any_("GET /v1/console/me", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		me, err := meResponse(r.Context(), d, p)
		if err != nil {
			storeErr(w, err)
			return
		}
		writeJSON(w, 200, me)
	})

	any_("GET /v1/console/pqr", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		const maxPageLimit = 200
		const defaultMaxItems = 500
		q := r.URL.Query()
		limit := defaultMaxItems
		if rawLimit := strings.TrimSpace(q.Get("limit")); rawLimit != "" {
			n, err := strconv.Atoi(rawLimit)
			if err != nil || n < 1 {
				writeErr(w, bad(400, "validation_error", "limit must be a positive integer"))
				return
			}
			if n > maxPageLimit {
				n = maxPageLimit
			}
			limit = n
		}
		offset := 0
		if rawOffset := strings.TrimSpace(q.Get("offset")); rawOffset != "" {
			n, err := strconv.Atoi(rawOffset)
			if err != nil || n < 0 {
				writeErr(w, bad(400, "validation_error", "offset must be a non-negative integer"))
				return
			}
			offset = n
		}
		cases, err := d.Store.ListPqrCases(r.Context(), p.TenantID)
		if err != nil {
			storeErr(w, err)
			return
		}
		all := make([]CaseView, 0, len(cases))
		for _, c := range cases {
			if !service.CanAccessCase(p, c) {
				continue
			}
			d.SettleConformity(r.Context(), &c) // close expired conformity windows
			liveRemaining(&c)
			all = append(all, caseView(c))
		}
		total := len(all)
		start := min(offset, total)
		end := min(start+limit, total)
		writeJSON(w, 200, map[string]any{
			"items":   all[start:end],
			"total":   total,
			"limit":   limit,
			"offset":  offset,
			"hasMore": end < total,
		})
	})

	// Executive Analytics. Admins: organization, departments, procedures.
	// Specialists: their own department only. Served from a shared per-tenant
	// snapshot (see service.KPIs), so this endpoint stays cheap as cases grow.
	any_("GET /v1/console/kpis", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		q := r.URL.Query()
		win := kpi.Window(q.Get("window"))
		if win == "" {
			win = kpi.Window30d
		}
		v, e := d.KPIs(r.Context(), p, win, q.Get("refresh") == "1")
		if e != nil {
			writeErr(w, e)
			return
		}
		writeJSON(w, 200, v)
	})

	// Jurisdiction / Country Pack catalog (read-only; packs change only through
	// a reviewed release of the platform).
	admin("GET /v1/console/jurisdictions", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		writeJSON(w, 200, map[string]any{
			"activePackId": jurisdiction.DefaultPackID,
			"packs":        jurisdiction.Builtin().Packs,
			"kpiCatalog":   kpi.Catalog,
		})
	})

	any_("GET /v1/console/pqr/{id}", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		c, ok := loadCase(w, r, d, p)
		if !ok {
			return
		}
		d.SettleConformity(r.Context(), &c)
		liveRemaining(&c)
		traces, _ := d.Store.ListMcpTraces(r.Context(), p.TenantID, c.ID)
		if traces == nil {
			traces = []domain.McpTraceLog{}
		}
		writeJSON(w, 200, map[string]any{"case": caseView(c), "traces": traces})
	})

	any_("PUT /v1/console/pqr/{id}/draft", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var in struct {
			DraftResponse string `json:"draftResponse"`
		}
		if e := decodeJSON(w, r, 64<<10, &in); e != nil {
			writeErr(w, e)
			return
		}
		c, ok := loadCase(w, r, d, p)
		if !ok {
			return
		}
		// READY_FOR_REVIEW: the first response; OBJECTED: the second-review supplemental response.
		if c.Status != domain.StatusReadyForReview && c.Status != domain.StatusObjected {
			writeErr(w, bad(409, "invalid_state", "draft can only be edited while READY_FOR_REVIEW or OBJECTED"))
			return
		}
		c.DraftResponse = security.CleanText(in.DraftResponse, 10000)
		if err := d.Store.UpdatePqrCase(r.Context(), &c, c.Status); err != nil {
			storeErr(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"case": caseView(c)})
	})

	// Ley 1755 art. 17: ask the petitioner to complete the request (pauses the term),
	// record what they sent (resumes it), or close for desistimiento tácito.
	any_("POST /v1/console/pqr/{id}/clarification", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var in struct {
			Message string `json:"message"`
		}
		if e := decodeJSON(w, r, 16<<10, &in); e != nil {
			writeErr(w, e)
			return
		}
		c, e := d.RequestClarification(r.Context(), p, r.PathValue("id"), in.Message, clientSource(r, "console"))
		if e != nil {
			writeErr(w, e)
			return
		}
		liveRemaining(&c)
		writeJSON(w, 200, map[string]any{"case": caseView(c)})
	})
	any_("POST /v1/console/pqr/{id}/clarification/received", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var in struct {
			Information string `json:"information"`
		}
		if e := decodeJSON(w, r, 64<<10, &in); e != nil {
			writeErr(w, e)
			return
		}
		c, e := d.ClarificationReceived(r.Context(), p, r.PathValue("id"), in.Information, clientSource(r, "console"))
		if e != nil {
			writeErr(w, e)
			return
		}
		liveRemaining(&c)
		writeJSON(w, 200, map[string]any{"case": caseView(c)})
	})
	// Resend after a delivery failure (e.g. once the SES sender is verified).
	any_("POST /v1/console/pqr/{id}/notices/{kind}/resend", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		c, e := d.ResendNotice(r.Context(), p, r.PathValue("id"), r.PathValue("kind"))
		if e != nil {
			writeErr(w, e)
			return
		}
		liveRemaining(&c)
		writeJSON(w, 200, map[string]any{"case": caseView(c)})
	})
	any_("POST /v1/console/pqr/{id}/notify/resend", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		c, e := d.ResendCloseNotifications(r.Context(), p, r.PathValue("id"))
		if e != nil {
			writeErr(w, e)
			return
		}
		writeJSON(w, 200, map[string]any{"case": caseView(c)})
	})
	// Audited break-glass contact reveal on bounced/failed notifications (or admin justification).
	any_("POST /v1/console/cases/{id}/reveal-contact", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var in struct {
			Reason string `json:"reason"`
		}
		raw, e := readBody(w, r, 4<<10)
		if e != nil {
			writeErr(w, e)
			return
		}
		if trimmed := bytes.TrimSpace(raw); len(trimmed) > 0 {
			dec := json.NewDecoder(bytes.NewReader(trimmed))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&in); err != nil || dec.More() || dec.Decode(&struct{}{}) != io.EOF {
				writeErr(w, bad(400, "bad_request", "invalid JSON body"))
				return
			}
		}
		res, e := d.RevealCaseContact(r.Context(), p, r.PathValue("id"), in.Reason, clientSource(r, "console"))
		if e != nil {
			writeErr(w, e)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, 200, res)
	})
	// Objection handling: the second-level review issues the motivated supplemental
	// response (the only way an OBJECTED case closes); finalize closes an expired window.
	any_("POST /v1/console/pqr/{id}/second-review", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var in struct {
			Response string `json:"response"`
		}
		if e := decodeJSON(w, r, 64<<10, &in); e != nil {
			writeErr(w, e)
			return
		}
		c, e := d.CompleteSecondReview(r.Context(), p, r.PathValue("id"), in.Response, clientSource(r, "console"))
		if e != nil {
			writeErr(w, e)
			return
		}
		writeJSON(w, 200, map[string]any{"case": caseView(c)})
	})
	any_("POST /v1/console/pqr/{id}/finalize", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		c, e := d.FinalizeCase(r.Context(), p, r.PathValue("id"), clientSource(r, "console"))
		if e != nil {
			writeErr(w, e)
			return
		}
		writeJSON(w, 200, map[string]any{"case": caseView(c)})
	})
	any_("POST /v1/console/pqr/{id}/withdraw", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		c, e := d.WithdrawCase(r.Context(), p, r.PathValue("id"), clientSource(r, "console"))
		if e != nil {
			writeErr(w, e)
			return
		}
		writeJSON(w, 200, map[string]any{"case": caseView(c)})
	})

	// Admin-only routes.
	admin("GET /v1/console/ledger", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		l, err := d.Store.ListLedger(r.Context(), p.TenantID)
		if err != nil {
			storeErr(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"items": l})
	})

	admin("GET /v1/console/apikeys", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		ks, err := d.Store.ListApiKeys(r.Context(), p.TenantID)
		if err != nil {
			storeErr(w, err)
			return
		}
		out := []KeyView{}
		for _, k := range ks {
			out = append(out, keyView(k))
		}
		writeJSON(w, 200, map[string]any{"items": out})
	})

	admin("POST /v1/console/apikeys", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var in struct {
			Label string `json:"label"`
		}
		if e := decodeJSON(w, r, 4<<10, &in); e != nil {
			writeErr(w, e)
			return
		}
		k, raw, err := d.CreateApiKey(r.Context(), p.TenantID, in.Label)
		if err != nil {
			storeErr(w, err)
			return
		}
		d.AuditAs(r.Context(), p, domain.AuditApiKeyMinted, k.ID, clientSource(r, "console"))
		// The raw key appears in exactly this one response and is never stored.
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, 201, map[string]any{"apiKey": keyView(k), "rawApiKey": raw})
	})

	admin("POST /v1/console/apikeys/{id}/revoke", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		if err := d.Store.SetApiKeyActive(r.Context(), p.TenantID, r.PathValue("id"), false); err != nil {
			storeErr(w, err)
			return
		}
		d.AuditAs(r.Context(), p, domain.AuditApiKeyRevoked, r.PathValue("id"), clientSource(r, "console"))
		writeJSON(w, 200, map[string]any{"revoked": true})
	})

	admin("GET /v1/console/areas", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		areas, err := d.Store.ListAreas(r.Context(), p.TenantID)
		if err != nil {
			storeErr(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"items": areaViews(areas)})
	})

	saveArea := func(w http.ResponseWriter, r *http.Request, p auth.Principal, existing *domain.DepartmentArea) {
		var in struct {
			Name            string `json:"name"`
			Kind            string `json:"kind"`
			SpecialistName  string `json:"specialistName"`
			SpecialistEmail string `json:"specialistEmail"` // empty on update = keep current
			SlaBusinessDays int    `json:"slaBusinessDays"`
		}
		if e := decodeJSON(w, r, 8<<10, &in); e != nil {
			writeErr(w, e)
			return
		}
		a := domain.DepartmentArea{ID: repository.NewID(), TenantID: p.TenantID}
		if existing != nil {
			a = *existing
		}
		a.Name, a.SpecialistName = security.CleanSingleLine(in.Name, 80), security.CleanSingleLine(in.SpecialistName, 80)
		a.Kind, a.SlaBusinessDays = strings.ToUpper(in.Kind), in.SlaBusinessDays
		email := strings.TrimSpace(in.SpecialistEmail)
		switch {
		case a.Name == "":
			writeErr(w, bad(400, "validation_error", "Department name is required."))
			return
		case email == "" && existing == nil:
			writeErr(w, bad(400, "validation_error", "Specialist email is required."))
			return
		case email != "" && !security.ValidEmail(email):
			writeErr(w, bad(400, "validation_error", "Specialist email must be valid."))
			return
		case a.SlaBusinessDays < 1 || a.SlaBusinessDays > 30:
			writeErr(w, bad(400, "validation_error", "Internal SLA must be between 1 and 30 business days."))
			return
		}
		if a.Kind != domain.AreaBilling && a.Kind != domain.AreaMaintenance && a.Kind != domain.AreaLegal {
			a.Kind = domain.AreaGeneral
		}
		if email != "" {
			if err := d.SealArea(r.Context(), &a, email); err != nil {
				writeErr(w, bad(500, "internal", "could not protect specialist email"))
				return
			}
		}
		if err := d.Store.PutArea(r.Context(), a); err != nil {
			storeErr(w, err)
			return
		}
		d.AuditAs(r.Context(), p, domain.AuditAreaChanged, a.ID, clientSource(r, "console"))
		writeJSON(w, 200, map[string]any{"area": areaView(a)})
	}
	findArea := func(ctx context.Context, tenantID, id string) *domain.DepartmentArea {
		areas, _ := d.Store.ListAreas(ctx, tenantID)
		for _, a := range areas {
			if a.ID == id {
				return &a
			}
		}
		return nil
	}
	admin("POST /v1/console/areas", func(w http.ResponseWriter, r *http.Request, p auth.Principal) { saveArea(w, r, p, nil) })
	admin("PUT /v1/console/areas/{id}", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		a := findArea(r.Context(), p.TenantID, r.PathValue("id"))
		if a == nil {
			writeErr(w, bad(404, "not_found", "area not found"))
			return
		}
		saveArea(w, r, p, a)
	})
	// Department KPI configuration: which catalog KPIs the area shows.
	admin("PUT /v1/console/areas/{id}/kpis", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var in struct {
			ActiveKpis []string `json:"activeKpis"`
		}
		if e := decodeJSON(w, r, 4<<10, &in); e != nil {
			writeErr(w, e)
			return
		}
		disabled, err := kpi.DisabledFrom(in.ActiveKpis)
		if err != nil {
			writeErr(w, bad(400, "validation_error", err.Error()))
			return
		}
		a := findArea(r.Context(), p.TenantID, r.PathValue("id"))
		if a == nil {
			writeErr(w, bad(404, "not_found", "department not found"))
			return
		}
		a.DisabledKpis = disabled
		if err := d.Store.PutArea(r.Context(), *a); err != nil {
			storeErr(w, err)
			return
		}
		d.AuditAs(r.Context(), p, domain.AuditAreaChanged, a.ID, clientSource(r, "console"))
		writeJSON(w, 200, map[string]any{"area": areaView(*a)})
	})
	admin("DELETE /v1/console/areas/{id}", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		// The department is retired, not erased: its cases keep pointing at its id, so
		// its name and kind stay for analytics while its contact data is dropped.
		a := findArea(r.Context(), p.TenantID, r.PathValue("id"))
		if a == nil {
			writeErr(w, bad(404, "not_found", "department not found"))
			return
		}
		if err := d.Store.PutArea(r.Context(), a.Retired(time.Now().UTC())); err != nil {
			storeErr(w, err)
			return
		}
		d.AuditAs(r.Context(), p, domain.AuditAreaChanged, r.PathValue("id"), clientSource(r, "console"))
		writeJSON(w, 200, map[string]any{"deleted": true})
	})

	admin("PUT /v1/console/settings", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var in struct {
			McpEndpointURL   *string `json:"mcpEndpointUrl"` // nil = unchanged, "" = reset to reference server
			AutoTopUpEnabled bool    `json:"autoTopUpEnabled"`
		}
		if e := decodeJSON(w, r, 4<<10, &in); e != nil {
			writeErr(w, e)
			return
		}
		t, err := d.Store.GetTenant(r.Context(), p.TenantID)
		if err != nil {
			storeErr(w, err)
			return
		}
		enc, masked, changed := t.McpEndpointEnc, t.McpEndpointMasked, false
		if in.McpEndpointURL != nil {
			u := strings.TrimSpace(*in.McpEndpointURL)
			changed = true
			enc, masked = "", ""
			if u != "" {
				if err := security.ValidateMcpURL(u, d.Config.AllowLocalNetwork); err != nil {
					writeErr(w, bad(400, "validation_error", "MCP server URL: "+err.Error()))
					return
				}
				if enc, err = d.ConfigCipher.Seal(r.Context(), u, security.AAD(p.TenantID, "tenant.mcpEndpointUrl")); err != nil {
					writeErr(w, bad(500, "internal", "could not protect MCP URL"))
					return
				}
				masked = security.MaskURL(u)
			}
		}
		t, err = d.Store.UpdateTenantSettings(r.Context(), p.TenantID, enc, masked, in.AutoTopUpEnabled)
		if err != nil {
			storeErr(w, err)
			return
		}
		if changed {
			d.AuditAs(r.Context(), p, domain.AuditMcpURLUpdated, p.TenantID, clientSource(r, "console"))
		}
		writeJSON(w, 200, map[string]any{"tenant": tenantView(t, true)})
	})

	admin("GET /v1/console/team", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		users, err := d.Store.ListUsers(r.Context(), p.TenantID)
		if err != nil {
			storeErr(w, err)
			return
		}
		areas, _ := d.Store.ListAreas(r.Context(), p.TenantID)
		out := []UserView{}
		for _, u := range users {
			out = append(out, userView(u, areas))
		}
		writeJSON(w, 200, map[string]any{"items": out})
	})

	admin("POST /v1/console/team", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var in service.InviteInput
		if e := decodeJSON(w, r, 8<<10, &in); e != nil {
			writeErr(w, e)
			return
		}
		u, e := d.InviteUser(r.Context(), p, in, clientSource(r, "console"))
		if e != nil {
			writeErr(w, e)
			return
		}
		areas, _ := d.Store.ListAreas(r.Context(), p.TenantID)
		writeJSON(w, 201, map[string]any{"user": userView(u, areas)})
	})

	admin("POST /v1/console/team/{id}/deactivate", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		if e := d.DeactivateUser(r.Context(), p, r.PathValue("id"), clientSource(r, "console")); e != nil {
			writeErr(w, e)
			return
		}
		writeJSON(w, 200, map[string]any{"deactivated": true})
	})

	admin("GET /v1/console/audit", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		l, err := d.Store.ListAudit(r.Context(), p.TenantID, 200)
		if err != nil {
			storeErr(w, err)
			return
		}
		if l == nil {
			l = []domain.SecurityAuditLog{}
		}
		writeJSON(w, 200, map[string]any{"items": l})
	})

	// Playground: authenticated by the admin session (no raw API key in the
	// browser). Runs the exact webhook pipeline and spends a credit.
	admin("POST /v1/console/playground/simulate", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var req domain.IngestRequest
		if e := decodeJSON(w, r, security.MaxPayloadBytes, &req); e != nil {
			writeErr(w, e)
			return
		}
		t, err := d.Store.GetTenant(r.Context(), p.TenantID)
		if err != nil {
			storeErr(w, err)
			return
		}
		res, e := d.IngestFor(r.Context(), t, "", req, service.IngestOptions{Channel: "test-console"})
		if e != nil {
			if e.Status == http.StatusUnprocessableEntity {
				writeJSON(w, e.Status, map[string]any{"error": e, "result": res})
				return
			}
			writeErr(w, e)
			return
		}
		writeJSON(w, http.StatusAccepted, res)
	})
}
