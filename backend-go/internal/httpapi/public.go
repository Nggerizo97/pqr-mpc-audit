package httpapi

import (
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/auth"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/service"
)

// RegisterPublic mounts the unauthenticated petitioner endpoints used by the
// /consulta page and the email follow-up links:
//
//	GET  /public/cases/lookup?radicado=…&pin=…   (or &token=… from an email link)
//	POST /public/cases/{radicado}/feedback        {"token","action":"CONFIRM"|"OBJECT","reason"}
//
// They return only the public view (status, dates, approved response). Failed
// attempts are throttled per client IP to slow down PIN guessing.
func RegisterPublic(mux *http.ServeMux, d *service.Deps) {
	limiter := auth.NewLimiter(10, 15*time.Minute)
	throttled := func(w http.ResponseWriter, r *http.Request) (string, bool) {
		ip := clientIP(r)
		if limiter.Blocked(ip) {
			writeErr(w, bad(http.StatusTooManyRequests, "too_many_attempts", "Too many attempts. Wait 15 minutes and try again."))
			return ip, true
		}
		return ip, false
	}
	mux.HandleFunc("GET /public/cases/lookup", func(w http.ResponseWriter, r *http.Request) {
		ip, blocked := throttled(w, r)
		if blocked {
			return
		}
		q := r.URL.Query()
		v, e := d.LookupPublicCase(r.Context(), q.Get("radicado"), q.Get("pin"), strings.TrimSpace(q.Get("token")))
		if e != nil {
			if e.Status == http.StatusNotFound || e.Status == http.StatusUnauthorized {
				limiter.Fail(ip)
			}
			writeErr(w, e)
			return
		}
		writeJSON(w, 200, map[string]any{"case": v})
	})
	mux.HandleFunc("POST /public/cases/{radicado}/feedback", func(w http.ResponseWriter, r *http.Request) {
		ip, blocked := throttled(w, r)
		if blocked {
			return
		}
		var in struct {
			Token  string `json:"token"`
			Action string `json:"action"`
			Reason string `json:"reason"`
		}
		if e := decodeJSON(w, r, 16<<10, &in); e != nil {
			writeErr(w, e)
			return
		}
		v, e := d.SubmitFeedback(r.Context(), r.PathValue("radicado"), strings.TrimSpace(in.Token),
			service.FeedbackAction(strings.ToUpper(strings.TrimSpace(in.Action))), in.Reason, clientSource(r, "public-portal"))
		if e != nil {
			if e.Status == http.StatusUnauthorized || e.Status == http.StatusNotFound {
				limiter.Fail(ip)
			}
			if e.Status == http.StatusConflict && v.RadicadoNumber != "" {
				writeJSON(w, e.Status, map[string]any{"error": e, "case": v})
				return
			}
			writeErr(w, e)
			return
		}
		writeJSON(w, 200, map[string]any{"case": v})
	})
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
