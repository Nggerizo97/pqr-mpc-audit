// Package auth authenticates console requests and carries the caller's RBAC
// identity. Local mode uses HMAC-signed session tokens issued after an
// email+password (Argon2id) sign-in; AWS mode verifies Cognito ID tokens.
// Either way the role, tenant and area come from the stored UserAccount, so a
// deactivated user or a changed role takes effect immediately.
package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
)

// Principal is an authenticated console user.
type Principal struct {
	UserID      string      `json:"uid"`
	TenantID    string      `json:"tid"`
	Role        domain.Role `json:"role"`
	AreaID      string      `json:"area,omitempty"`
	MaskedEmail string      `json:"memail"`
	Exp         int64       `json:"exp"`
}

// IsAdmin reports whether the principal has the ADMIN role.
func (p Principal) IsAdmin() bool { return p.Role == domain.RoleAdmin }

// ErrUnauthenticated is returned for missing/invalid/expired credentials.
var ErrUnauthenticated = errors.New("unauthenticated")

// Authenticator resolves the principal of a request.
type Authenticator interface {
	Authenticate(r *http.Request) (Principal, error)
}

// UserLookup loads the authoritative user record.
type UserLookup func(ctx context.Context, userID string) (domain.UserAccount, error)

// FromUser builds a principal from a stored user.
func FromUser(u domain.UserAccount) Principal {
	return Principal{UserID: u.ID, TenantID: u.TenantID, Role: u.Role, AreaID: u.AreaID, MaskedEmail: u.EmailMasked}
}

func principalFromStore(ctx context.Context, lookup UserLookup, userID, tenantID string) (Principal, error) {
	if lookup == nil {
		return Principal{}, ErrUnauthenticated
	}
	u, err := lookup(ctx, userID)
	if err != nil || !u.IsActive || (tenantID != "" && u.TenantID != tenantID) {
		return Principal{}, ErrUnauthenticated
	}
	return FromUser(u), nil
}

// SessionTokens issues and verifies HMAC-SHA256 session tokens (local mode).
type SessionTokens struct {
	Secret []byte
	TTL    time.Duration
	Lookup UserLookup
}

// Issue returns a signed token bound to {userId, tenantId, role, areaId}.
func (d SessionTokens) Issue(p Principal) string {
	ttl := d.TTL
	if ttl == 0 {
		ttl = 8 * time.Hour
	}
	p.Exp = time.Now().Add(ttl).Unix()
	b, _ := json.Marshal(p)
	body := base64.RawURLEncoding.EncodeToString(b)
	return "pqr." + body + "." + d.sig(body)
}

func (d SessionTokens) sig(body string) string {
	m := hmac.New(sha256.New, d.Secret)
	m.Write([]byte("pqr-session/v2|" + body))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func bearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "Bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

// Authenticate verifies "Authorization: Bearer pqr.<payload>.<sig>" and
// re-loads the user so revocations apply immediately.
func (d SessionTokens) Authenticate(r *http.Request) (Principal, error) {
	parts := strings.Split(bearer(r), ".")
	if len(parts) != 3 || parts[0] != "pqr" || len(d.Secret) < 32 {
		return Principal{}, ErrUnauthenticated
	}
	if !hmac.Equal([]byte(d.sig(parts[1])), []byte(parts[2])) {
		return Principal{}, ErrUnauthenticated
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Principal{}, ErrUnauthenticated
	}
	var p Principal
	if json.Unmarshal(raw, &p) != nil || p.UserID == "" || time.Now().Unix() > p.Exp {
		return Principal{}, ErrUnauthenticated
	}
	return principalFromStore(r.Context(), d.Lookup, p.UserID, p.TenantID)
}
