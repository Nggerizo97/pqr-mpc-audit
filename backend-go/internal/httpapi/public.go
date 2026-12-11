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
// attempts are throttled both in-memory (L1) and in the backing store (L2) per
// client IP and per radicado across concurrent Lambda instances.
func RegisterPublic(mux *http.ServeMux, d *service.Deps) {
	ipLimiter := auth.NewLimiter(10, 15*time.Minute)
	radLimiter := auth.NewLimiter(15, 15*time.Minute)
	throttled := func(w http.ResponseWriter, r *http.Request, radicado string) (string, bool) {
		ip := clientIP(r)
		norm := service.NormalizeRadicado(radicado)
		if ipLimiter.Blocked(ip) || (norm != "" && len(norm) <= 40 && radLimiter.Blocked(norm)) || d.CheckPublicRateLimit(r.Context(), ip, radicado) {
			writeErr(w, bad(http.StatusTooManyRequests, "too_many_attempts", "Too many attempts. Wait 15 minutes and try again."))
			return ip, true
		}
		return ip, false
	}
	recordFail := func(r *http.Request, ip, radicado string) {
		ipLimiter.Fail(ip)
		if norm := service.NormalizeRadicado(radicado); norm != "" && len(norm) <= 40 {
			radLimiter.Fail(norm)
		}
		d.RecordPublicRateFailure(r.Context(), ip, radicado)
	}
	mux.HandleFunc("GET /public/cases/lookup", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		radicado := q.Get("radicado")
		ip, blocked := throttled(w, r, radicado)
		if blocked {
			return
		}
		v, e := d.LookupPublicCase(r.Context(), radicado, q.Get("pin"), strings.TrimSpace(q.Get("token")))
		if e != nil {
			if e.Status == http.StatusNotFound || e.Status == http.StatusUnauthorized {
				recordFail(r, ip, radicado)
			}
			writeErr(w, e)
			return
		}
		writeJSON(w, 200, map[string]any{"case": v})
	})
	mux.HandleFunc("POST /public/cases/{radicado}/feedback", func(w http.ResponseWriter, r *http.Request) {
		radicado := r.PathValue("radicado")
		ip, blocked := throttled(w, r, radicado)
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
		v, e := d.SubmitFeedback(r.Context(), radicado, strings.TrimSpace(in.Token),
			service.FeedbackAction(strings.ToUpper(strings.TrimSpace(in.Action))), in.Reason, clientSource(r, "public-portal"))
		if e != nil {
			if e.Status == http.StatusUnauthorized || e.Status == http.StatusNotFound {
				recordFail(r, ip, radicado)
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
