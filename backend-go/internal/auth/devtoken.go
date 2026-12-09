// Package auth authenticates dashboard (console) requests. Locally it uses
// HMAC-signed dev session tokens; in AWS the dashboard is authenticated by
// Cognito through AppSync and these tokens are never accepted.
package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
)

// Principal is an authenticated dashboard user.
type Principal struct {
	TenantID string `json:"tid"`
	Email    string `json:"email"`
	Exp      int64  `json:"exp"`
}

// ErrUnauthenticated is returned for missing/invalid/expired tokens.
var ErrUnauthenticated = errors.New("unauthenticated")

// Authenticator resolves the principal of a request.
type Authenticator interface {
	Authenticate(r *http.Request) (Principal, error)
}

// DevTokens issues and verifies HMAC-SHA256 session tokens for local mode.
type DevTokens struct {
	Secret []byte
	TTL    time.Duration
}

// Issue returns a signed token for p.
func (d DevTokens) Issue(tenantID, email string) string {
	ttl := d.TTL
	if ttl == 0 {
		ttl = 12 * time.Hour
	}
	p, _ := json.Marshal(Principal{TenantID: tenantID, Email: email, Exp: time.Now().Add(ttl).Unix()})
	body := base64.RawURLEncoding.EncodeToString(p)
	return "dev." + body + "." + d.sig(body)
}

func (d DevTokens) sig(body string) string {
	m := hmac.New(sha256.New, d.Secret)
	m.Write([]byte(body))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// Authenticate verifies "Authorization: Bearer dev.<payload>.<sig>".
func (d DevTokens) Authenticate(r *http.Request) (Principal, error) {
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	parts := strings.Split(tok, ".")
	if len(parts) != 3 || parts[0] != "dev" || len(d.Secret) == 0 {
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
	if json.Unmarshal(raw, &p) != nil || p.TenantID == "" || time.Now().Unix() > p.Exp {
		return Principal{}, ErrUnauthenticated
	}
	return p, nil
}
