package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/auth"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/repository"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/security"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/service"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/sla"
)

func storeErr(w http.ResponseWriter, err error) {
	if errors.Is(err, repository.ErrNotFound) {
		writeErr(w, bad(404, "not_found", "not found"))
		return
	}
	if errors.Is(err, repository.ErrConflict) {
		writeErr(w, bad(409, "conflict", "the item changed state; reload and retry"))
		return
	}
	writeErr(w, bad(500, "internal", "storage error"))
}

// RegisterConsole mounts the tenant dashboard REST API used by the Next.js app
// in local mode (in AWS the same reads go through AppSync with Cognito auth).
func RegisterConsole(mux *http.ServeMux, d *service.Deps, a auth.Authenticator) {
	h := func(pattern string, fn authedHandler) { mux.HandleFunc(pattern, withAuth(a, fn)) }

	h("GET /v1/console/me", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		t, err := d.Store.GetTenant(r.Context(), p.TenantID)
		if err != nil {
			storeErr(w, err)
			return
		}
		areas, _ := d.Store.ListAreas(r.Context(), p.TenantID)
		writeJSON(w, 200, map[string]any{"tenant": t, "areas": areas, "user": p.Email})
	})

	h("GET /v1/console/pqr", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		cases, err := d.Store.ListPqrCases(r.Context(), p.TenantID)
		if err != nil {
			storeErr(w, err)
			return
		}
		for i := range cases {
			if cases[i].SlaDeadline != nil && cases[i].Status != domain.StatusClosed {
				cases[i].BusinessDaysRemaining = sla.BusinessDaysBetween(timeNow(), *cases[i].SlaDeadline)
			}
		}
		writeJSON(w, 200, map[string]any{"items": cases})
	})

	h("GET /v1/console/pqr/{id}", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		c, err := d.Store.GetPqrCase(r.Context(), p.TenantID, r.PathValue("id"))
		if err != nil {
			storeErr(w, err)
			return
		}
		if c.SlaDeadline != nil && c.Status != domain.StatusClosed {
			c.BusinessDaysRemaining = sla.BusinessDaysBetween(timeNow(), *c.SlaDeadline)
		}
		traces, _ := d.Store.ListMcpTraces(r.Context(), p.TenantID, c.ID)
		writeJSON(w, 200, map[string]any{"case": c, "traces": traces})
	})

	h("PUT /v1/console/pqr/{id}/draft", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var in struct {
			DraftResponse string `json:"draftResponse"`
		}
		if e := decodeJSON(w, r, 64<<10, &in); e != nil {
			writeErr(w, e)
			return
		}
		c, err := d.Store.GetPqrCase(r.Context(), p.TenantID, r.PathValue("id"))
		if err != nil {
			storeErr(w, err)
			return
		}
		if c.Status != domain.StatusReadyForReview {
			writeErr(w, bad(409, "invalid_state", "draft can only be edited while READY_FOR_REVIEW"))
			return
		}
		c.DraftResponse = security.CleanText(in.DraftResponse, 10000)
		if err := d.Store.UpdatePqrCase(r.Context(), c, domain.StatusReadyForReview); err != nil {
			storeErr(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"case": c})
	})

	h("GET /v1/console/ledger", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		l, err := d.Store.ListLedger(r.Context(), p.TenantID)
		if err != nil {
			storeErr(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"items": l})
	})

	h("GET /v1/console/apikeys", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		ks, err := d.Store.ListApiKeys(r.Context(), p.TenantID)
		if err != nil {
			storeErr(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"items": ks})
	})

	h("POST /v1/console/apikeys", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var in struct {
			Label string `json:"label"`
		}
		if e := decodeJSON(w, r, 4<<10, &in); e != nil {
			writeErr(w, e)
			return
		}
		k, raw, err := d.CreateApiKey(r.Context(), p.TenantID, in.Label, "")
		if err != nil {
			storeErr(w, err)
			return
		}
		writeJSON(w, 201, map[string]any{"apiKey": k, "rawApiKey": raw})
	})

	h("POST /v1/console/apikeys/{id}/revoke", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		if err := d.Store.SetApiKeyActive(r.Context(), p.TenantID, r.PathValue("id"), false); err != nil {
			storeErr(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"revoked": true})
	})

	saveArea := func(w http.ResponseWriter, r *http.Request, p auth.Principal, id string) {
		var in domain.DepartmentArea
		if e := decodeJSON(w, r, 8<<10, &in); e != nil {
			writeErr(w, e)
			return
		}
		in.ID, in.TenantID = id, p.TenantID // never trust ids from the body
		in.Name = security.CleanText(in.Name, 80)
		in.SpecialistName = security.CleanText(in.SpecialistName, 80)
		in.Kind = strings.ToUpper(in.Kind)
		switch {
		case in.Name == "":
			writeErr(w, bad(400, "validation_error", "name is required"))
			return
		case !security.ValidEmail(in.SpecialistEmail):
			writeErr(w, bad(400, "validation_error", "specialistEmail must be valid"))
			return
		case in.SlaBusinessDays < 1 || in.SlaBusinessDays > 30:
			writeErr(w, bad(400, "validation_error", "slaBusinessDays must be between 1 and 30"))
			return
		}
		if in.Kind != domain.AreaBilling && in.Kind != domain.AreaMaintenance && in.Kind != domain.AreaLegal {
			in.Kind = domain.AreaGeneral
		}
		if err := d.Store.PutArea(r.Context(), in); err != nil {
			storeErr(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"area": in})
	}
	h("POST /v1/console/areas", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		saveArea(w, r, p, repository.NewID())
	})
	h("PUT /v1/console/areas/{id}", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		areas, _ := d.Store.ListAreas(r.Context(), p.TenantID)
		for _, a := range areas {
			if a.ID == r.PathValue("id") {
				saveArea(w, r, p, a.ID)
				return
			}
		}
		writeErr(w, bad(404, "not_found", "area not found"))
	})
	h("DELETE /v1/console/areas/{id}", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		if err := d.Store.DeleteArea(r.Context(), p.TenantID, r.PathValue("id")); err != nil {
			storeErr(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"deleted": true})
	})

	h("PUT /v1/console/settings", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var in struct {
			McpEndpointURL   string `json:"mcpEndpointUrl"`
			AutoTopUpEnabled bool   `json:"autoTopUpEnabled"`
		}
		if e := decodeJSON(w, r, 4<<10, &in); e != nil {
			writeErr(w, e)
			return
		}
		in.McpEndpointURL = strings.TrimSpace(in.McpEndpointURL)
		if in.McpEndpointURL != "" {
			if err := security.ValidateMcpURL(in.McpEndpointURL, d.Config.AllowLocalNetwork); err != nil {
				writeErr(w, bad(400, "validation_error", "mcpEndpointUrl: "+err.Error()))
				return
			}
		}
		t, err := d.Store.UpdateTenantSettings(r.Context(), p.TenantID, in.McpEndpointURL, in.AutoTopUpEnabled)
		if err != nil {
			storeErr(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"tenant": t})
	})
}

// RegisterDevAuth mounts local-only sign-up / 1-click demo login. Never mounted in AWS.
func RegisterDevAuth(mux *http.ServeMux, d *service.Deps, tokens auth.DevTokens, demoTenantID, demoAPIKey string) {
	mux.HandleFunc("POST /v1/dev/login", func(w http.ResponseWriter, r *http.Request) {
		t, err := d.Store.GetTenant(r.Context(), demoTenantID)
		if err != nil {
			storeErr(w, err)
			return
		}
		email := "jurado@demo.pqr-mcp-audit.dev"
		// demoApiKey is a local-only, non-secret demo key so the Playground works after 1-click login.
		writeJSON(w, 200, map[string]any{"token": tokens.Issue(t.ID, email), "tenant": t, "user": email, "demoApiKey": demoAPIKey})
	})
	mux.HandleFunc("POST /v1/dev/signup", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			CompanyName string `json:"companyName"`
			NitOrTaxID  string `json:"nitOrTaxId"`
			Email       string `json:"email"`
		}
		if e := decodeJSON(w, r, 4<<10, &in); e != nil {
			writeErr(w, e)
			return
		}
		if !security.ValidEmail(in.Email) {
			writeErr(w, bad(400, "validation_error", "email must be valid"))
			return
		}
		res, err := d.ProvisionTenant(r.Context(), repository.NewID(), in.CompanyName, in.NitOrTaxID, in.Email, "")
		if err != nil {
			storeErr(w, err)
			return
		}
		writeJSON(w, 201, map[string]any{"token": tokens.Issue(res.Tenant.ID, in.Email), "user": in.Email, "provisioned": res})
	})
}
