package httpapi

import (
	"net/http"
	"strings"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/auth"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/service"
)

// RegisterLifecycle mounts the ADMIN-only account lifecycle actions.
func RegisterLifecycle(mux *http.ServeMux, d *service.Deps, a auth.Authenticator) {
	mux.HandleFunc("POST /v1/console/billing/cancel", withAdmin(a, func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		t, revoked, e := d.CancelService(r.Context(), p, clientSource(r, "console"))
		if e != nil {
			writeErr(w, e)
			return
		}
		writeJSON(w, 200, map[string]any{"tenant": tenantView(t, true), "apiKeysRevoked": revoked})
	}))

	mux.HandleFunc("DELETE /v1/console/account", withAdmin(a, func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var in struct {
			Confirm string `json:"confirm"`
		}
		if e := decodeJSON(w, r, 1<<10, &in); e != nil {
			writeErr(w, e)
			return
		}
		rep, e := d.DeleteAccount(r.Context(), p, in.Confirm, clientSource(r, "console"))
		if e != nil {
			writeErr(w, e)
			return
		}
		writeJSON(w, 200, map[string]any{"deleted": true, "report": rep})
	}))
}

func guardedPath(path string) bool {
	return strings.HasPrefix(path, "/v1/console/") || strings.HasPrefix(path, "/v1/pqr/") || path == "/v1/billing/checkout"
}

// TenantStatusGuard makes CANCELED workspaces read-only: every authenticated
// write (approvals, keys, settings, team, uploads, Test Console, checkout) is
// refused, while reads of historical cases, the ledger and the audit log keep
// working. Account deletion stays allowed (also to retry an interrupted purge).
func TenantStatusGuard(d *service.Deps, a auth.Authenticator, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a == nil || r.Method == http.MethodGet || r.Method == http.MethodOptions || r.Header.Get("Authorization") == "" ||
			!guardedPath(r.URL.Path) || (r.Method == http.MethodDelete && r.URL.Path == "/v1/console/account") {
			next.ServeHTTP(w, r)
			return
		}
		p, err := a.Authenticate(r)
		if err != nil {
			next.ServeHTTP(w, r) // the route answers 401 itself
			return
		}
		if t, err := d.Store.GetTenant(r.Context(), p.TenantID); err == nil && t.Status() != domain.AccountActive {
			msg := "The service for this workspace was canceled. History stays available read-only."
			if t.Status() == domain.AccountDeleting {
				msg = "This workspace is being deleted."
			}
			writeErr(w, bad(http.StatusForbidden, "service_canceled", msg))
			return
		}
		next.ServeHTTP(w, r)
	})
}
