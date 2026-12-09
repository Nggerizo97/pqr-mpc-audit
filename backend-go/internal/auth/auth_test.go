package auth

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
)

var users = map[string]domain.UserAccount{
	"usr_a": {ID: "usr_a", TenantID: "t1", Role: domain.RoleAdmin, IsActive: true, EmailMasked: "a***n@e******.co"},
	"usr_s": {ID: "usr_s", TenantID: "t1", Role: domain.RoleSpecialist, AreaID: "area1", IsActive: true},
	"usr_x": {ID: "usr_x", TenantID: "t1", Role: domain.RoleAdmin, IsActive: false},
}

func lookup(_ context.Context, id string) (domain.UserAccount, error) {
	u, ok := users[id]
	if !ok {
		return u, errors.New("nf")
	}
	return u, nil
}

func req(token string) *http.Request {
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Authorization", "Bearer "+token)
	return r
}

func TestSessionTokens(t *testing.T) {
	s := SessionTokens{Secret: []byte("0123456789abcdef0123456789abcdef"), Lookup: lookup}
	p, err := s.Authenticate(req(s.Issue(Principal{UserID: "usr_s", TenantID: "t1", Role: domain.RoleAdmin})))
	if err != nil || p.Role != domain.RoleSpecialist || p.AreaID != "area1" {
		t.Fatalf("role must come from the stored user, not the token: %+v %v", p, err)
	}
	if _, err := s.Authenticate(req(s.Issue(Principal{UserID: "usr_x", TenantID: "t1"}))); err == nil {
		t.Fatal("deactivated user must be rejected")
	}
	if _, err := s.Authenticate(req(s.Issue(Principal{UserID: "usr_a", TenantID: "t2"}))); err == nil {
		t.Fatal("tenant mismatch must be rejected")
	}
	tok := s.Issue(Principal{UserID: "usr_a", TenantID: "t1"})
	if _, err := s.Authenticate(req(tok[:len(tok)-2] + "xx")); err == nil {
		t.Fatal("tampered token accepted")
	}
	other := SessionTokens{Secret: []byte("ffffffffffffffffffffffffffffffff"), Lookup: lookup}
	if _, err := other.Authenticate(req(tok)); err == nil {
		t.Fatal("token from another secret accepted")
	}
}

func sign(t *testing.T, k *rsa.PrivateKey, claims map[string]any) string {
	h, _ := json.Marshal(map[string]string{"alg": "RS256", "kid": "k1"})
	c, _ := json.Marshal(claims)
	in := base64.RawURLEncoding.EncodeToString(h) + "." + base64.RawURLEncoding.EncodeToString(c)
	sum := sha256.Sum256([]byte(in))
	sig, err := rsa.SignPKCS1v15(rand.Reader, k, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	return in + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func TestCognitoVerifier(t *testing.T) {
	k, _ := rsa.GenerateKey(rand.Reader, 2048)
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kid": "k1", "kty": "RSA", "n": base64.RawURLEncoding.EncodeToString(k.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(k.E)).Bytes()),
		}}})
	}))
	defer jwks.Close()
	v := &CognitoVerifier{ClientID: "client", JWKSURL: jwks.URL, Issuer: "https://issuer", Lookup: lookup}
	good := map[string]any{"sub": "usr_a", "aud": "client", "iss": "https://issuer", "token_use": "id", "exp": time.Now().Add(time.Hour).Unix()}
	if p, err := v.Authenticate(req(sign(t, k, good))); err != nil || !p.IsAdmin() {
		t.Fatalf("%+v %v", p, err)
	}
	for name, mut := range map[string]func(m map[string]any){
		"aud":         func(m map[string]any) { m["aud"] = "other" },
		"iss":         func(m map[string]any) { m["iss"] = "https://evil" },
		"use":         func(m map[string]any) { m["token_use"] = "access" },
		"exp":         func(m map[string]any) { m["exp"] = time.Now().Add(-time.Minute).Unix() },
		"unknownUser": func(m map[string]any) { m["sub"] = "nobody" },
	} {
		c := map[string]any{}
		for kk, vv := range good {
			c[kk] = vv
		}
		mut(c)
		if _, err := v.Authenticate(req(sign(t, k, c))); err == nil {
			t.Errorf("%s: invalid token accepted", name)
		}
	}
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	if _, err := v.Authenticate(req(sign(t, other, good))); err == nil {
		t.Fatal("token signed by another key accepted")
	}
}

func TestLimiter(t *testing.T) {
	l := NewLimiter(3, time.Minute)
	for i := 0; i < 3; i++ {
		l.Fail("k")
	}
	if !l.Blocked("k") || l.Blocked("other") {
		t.Fatal("limiter wrong")
	}
	l.Reset("k")
	if l.Blocked("k") {
		t.Fatal("reset failed")
	}
}
