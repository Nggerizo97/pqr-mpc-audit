package httpapi

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/auth"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/service"
)

// SessionIssuer turns a verified user into a bearer token.
type SessionIssuer interface {
	// IssueForUser is called after the user proved its identity (local
	// password check) or for the seeded sandbox users.
	IssueForUser(ctx context.Context, u domain.UserAccount, email string) (string, error)
	// Mode is "local" (server-side password login) or "cognito" (browser SRP).
	Mode() string
}

// LocalIssuer signs HMAC session tokens.
type LocalIssuer struct{ Tokens auth.SessionTokens }

func (l LocalIssuer) IssueForUser(_ context.Context, u domain.UserAccount, _ string) (string, error) {
	return l.Tokens.Issue(auth.FromUser(u)), nil
}
func (LocalIssuer) Mode() string { return "local" }

// CognitoIssuer obtains Cognito ID tokens for sandbox users only.
type CognitoIssuer struct {
	Identity        service.CognitoIdentity
	SandboxPassword string
}

func (c CognitoIssuer) IssueForUser(ctx context.Context, _ domain.UserAccount, email string) (string, error) {
	return c.Identity.PasswordToken(ctx, email, c.SandboxPassword)
}
func (CognitoIssuer) Mode() string { return "cognito" }

// RegisterAuth mounts sign-up, sign-in, session and sandbox routes.
func RegisterAuth(mux *http.ServeMux, d *service.Deps, a auth.Authenticator, issuer SessionIssuer) {
	limiter := auth.NewLimiter(8, 15*time.Minute)
	ipKey := func(r *http.Request) string { return strings.SplitN(clientSource(r, ""), " ", 2)[0] }

	mux.HandleFunc("GET /v1/auth/config", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"mode": issuer.Mode(), "sandboxEnabled": d.Config.SandboxEnabled, "ingestUrl": d.Config.PublicIngestURL})
	})

	respondSession := func(w http.ResponseWriter, r *http.Request, u domain.UserAccount, email string, status int) {
		tok, err := issuer.IssueForUser(r.Context(), u, email)
		if err != nil {
			writeErr(w, bad(502, "identity_unavailable", "Could not start your session. Please try again."))
			return
		}
		me, err := meResponse(r.Context(), d, auth.FromUser(u))
		if err != nil {
			storeErr(w, err)
			return
		}
		me["token"] = tok
		writeJSON(w, status, me)
	}

	mux.HandleFunc("POST /v1/auth/signup", func(w http.ResponseWriter, r *http.Request) {
		key := "signup|" + ipKey(r)
		if limiter.Blocked(key) {
			writeErr(w, bad(http.StatusTooManyRequests, "rate_limited", "Too many attempts. Please wait a few minutes."))
			return
		}
		var in service.SignUpInput
		if e := decodeJSON(w, r, 8<<10, &in); e != nil {
			writeErr(w, e)
			return
		}
		_, admin, e := d.SignUp(r.Context(), in, clientSource(r, "signup"))
		if e != nil {
			limiter.Fail(key)
			writeErr(w, e)
			return
		}
		if issuer.Mode() == "cognito" { // the browser signs in with SRP next
			writeJSON(w, 201, map[string]any{"created": true, "signInRequired": true})
			return
		}
		d.RecordLogin(r.Context(), admin, clientSource(r, "signup"))
		respondSession(w, r, admin, in.Email, 201)
	})

	mux.HandleFunc("POST /v1/auth/login", func(w http.ResponseWriter, r *http.Request) {
		if issuer.Mode() != "local" {
			writeErr(w, bad(404, "not_found", "sign in with Cognito"))
			return
		}
		var in struct {
			Email    string `json:"email"`
			Password string `json:"password"`
		}
		if e := decodeJSON(w, r, 4<<10, &in); e != nil {
			writeErr(w, e)
			return
		}
		key := "login|" + ipKey(r) + "|" + d.Hasher.EmailIndex(in.Email)
		if limiter.Blocked(key) {
			writeErr(w, bad(http.StatusTooManyRequests, "rate_limited", "Too many failed attempts. Please wait 15 minutes."))
			return
		}
		u, e := d.Login(r.Context(), in.Email, in.Password, clientSource(r, "password"))
		if e != nil {
			limiter.Fail(key)
			writeErr(w, e)
			return
		}
		limiter.Reset(key)
		respondSession(w, r, u, in.Email, 200)
	})

	// Password reset (local mode). In AWS the browser talks to Cognito directly,
	// which emails and checks the code, so these routes are not mounted there.
	if issuer.Mode() == "local" {
		mux.HandleFunc("POST /v1/auth/password/forgot", func(w http.ResponseWriter, r *http.Request) {
			var in struct {
				Email string `json:"email"`
			}
			if e := decodeJSON(w, r, 1<<10, &in); e != nil {
				writeErr(w, e)
				return
			}
			key := "forgot|" + ipKey(r)
			if limiter.Blocked(key) {
				writeErr(w, bad(http.StatusTooManyRequests, "rate_limited", "Too many reset requests. Please wait 15 minutes."))
				return
			}
			limiter.Fail(key) // every request counts: caps emails per IP
			d.RequestPasswordReset(r.Context(), strings.TrimSpace(in.Email))
			writeJSON(w, http.StatusAccepted, map[string]any{"sent": true})
		})
		mux.HandleFunc("POST /v1/auth/password/reset", func(w http.ResponseWriter, r *http.Request) {
			var in struct {
				Email       string `json:"email"`
				Code        string `json:"code"`
				NewPassword string `json:"newPassword"`
			}
			if e := decodeJSON(w, r, 2<<10, &in); e != nil {
				writeErr(w, e)
				return
			}
			key := "reset|" + ipKey(r) + "|" + d.Hasher.EmailIndex(in.Email)
			if limiter.Blocked(key) {
				writeErr(w, bad(http.StatusTooManyRequests, "rate_limited", "Too many failed attempts. Please wait 15 minutes."))
				return
			}
			if e := d.ResetPassword(r.Context(), strings.TrimSpace(in.Email), strings.TrimSpace(in.Code), in.NewPassword, clientSource(r, "password-reset")); e != nil {
				limiter.Fail(key)
				writeErr(w, e)
				return
			}
			limiter.Reset(key)
			writeJSON(w, 200, map[string]any{"reset": true})
		})
	}

	// Called by the browser right after a Cognito sign-in to record USER_LOGIN.
	mux.HandleFunc("POST /v1/auth/session", withAuth(a, func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		if u, err := d.Store.GetUser(r.Context(), p.UserID); err == nil {
			d.RecordLogin(r.Context(), u, clientSource(r, "cognito"))
		}
		me, err := meResponse(r.Context(), d, p)
		if err != nil {
			storeErr(w, err)
			return
		}
		writeJSON(w, 200, me)
	}))

	mux.HandleFunc("POST /v1/auth/sandbox", func(w http.ResponseWriter, r *http.Request) {
		key := "sandbox|" + ipKey(r)
		if limiter.Blocked(key) {
			writeErr(w, bad(http.StatusTooManyRequests, "rate_limited", "Too many attempts. Please wait a few minutes."))
			return
		}
		var in struct {
			Role domain.Role `json:"role"`
		}
		if e := decodeJSON(w, r, 1<<10, &in); e != nil {
			limiter.Fail(key)
			writeErr(w, e)
			return
		}
		if in.Role != domain.RoleSpecialist {
			in.Role = domain.RoleAdmin
		}
		u, e := d.EnsureSandbox(r.Context(), in.Role)
		if e != nil {
			limiter.Fail(key)
			writeErr(w, e)
			return
		}
		limiter.Fail(key)
		d.RecordLogin(r.Context(), u, clientSource(r, "sandbox"))
		respondSession(w, r, u, service.SandboxEmail(in.Role), 200)
	})
}
