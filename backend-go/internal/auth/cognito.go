package auth

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"
)

// CognitoVerifier validates Cognito ID tokens (RS256) against the user pool's
// JWKS and maps the token subject to the stored UserAccount (id = sub).
type CognitoVerifier struct {
	Region     string
	UserPoolID string
	ClientID   string
	HTTP       *http.Client
	Lookup     UserLookup
	// JWKSURL overrides the derived URL (tests).
	JWKSURL string
	// Issuer overrides the derived issuer (tests).
	Issuer string

	mu      sync.Mutex
	keys    map[string]*rsa.PublicKey
	fetched time.Time
}

func (c *CognitoVerifier) issuer() string {
	if c.Issuer != "" {
		return c.Issuer
	}
	return fmt.Sprintf("https://cognito-idp.%s.amazonaws.com/%s", c.Region, c.UserPoolID)
}

func (c *CognitoVerifier) key(kid string) (*rsa.PublicKey, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if k, ok := c.keys[kid]; ok {
		return k, nil
	}
	if time.Since(c.fetched) < 30*time.Second && c.keys != nil {
		return nil, fmt.Errorf("unknown kid")
	}
	url := c.JWKSURL
	if url == "" {
		url = c.issuer() + "/.well-known/jwks.json"
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 5 * time.Second}
	}
	resp, err := hc.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("jwks http %d", resp.StatusCode)
	}
	var set struct {
		Keys []struct{ Kid, Kty, N, E string } `json:"keys"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 256<<10)).Decode(&set); err != nil {
		return nil, err
	}
	c.keys, c.fetched = map[string]*rsa.PublicKey{}, time.Now()
	for _, k := range set.Keys {
		if k.Kty != "RSA" {
			continue
		}
		n, err1 := base64.RawURLEncoding.DecodeString(k.N)
		e, err2 := base64.RawURLEncoding.DecodeString(k.E)
		if err1 != nil || err2 != nil {
			continue
		}
		c.keys[k.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
	}
	if k, ok := c.keys[kid]; ok {
		return k, nil
	}
	return nil, fmt.Errorf("unknown kid")
}

// Claims are the ID-token claims this service relies on.
type Claims struct {
	Sub      string `json:"sub"`
	Aud      string `json:"aud"`
	Iss      string `json:"iss"`
	TokenUse string `json:"token_use"`
	Exp      int64  `json:"exp"`
	AuthTime int64  `json:"auth_time"`
}

// Verify checks signature, issuer, audience, token_use and expiry.
func (c *CognitoVerifier) Verify(token string) (Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return Claims{}, ErrUnauthenticated
	}
	var hdr struct{ Alg, Kid string }
	hb, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil || json.Unmarshal(hb, &hdr) != nil || hdr.Alg != "RS256" {
		return Claims{}, ErrUnauthenticated
	}
	key, err := c.key(hdr.Kid)
	if err != nil {
		return Claims{}, ErrUnauthenticated
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return Claims{}, ErrUnauthenticated
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if rsa.VerifyPKCS1v15(key, crypto.SHA256, sum[:], sig) != nil {
		return Claims{}, ErrUnauthenticated
	}
	pb, err := base64.RawURLEncoding.DecodeString(parts[1])
	var cl Claims
	if err != nil || json.Unmarshal(pb, &cl) != nil {
		return Claims{}, ErrUnauthenticated
	}
	if cl.Iss != c.issuer() || cl.Aud != c.ClientID || cl.TokenUse != "id" || time.Now().Unix() > cl.Exp || cl.Sub == "" {
		return Claims{}, ErrUnauthenticated
	}
	return cl, nil
}

// Authenticate verifies the bearer ID token and loads the user (id = sub).
func (c *CognitoVerifier) Authenticate(r *http.Request) (Principal, error) {
	cl, err := c.Verify(bearer(r))
	if err != nil {
		return Principal{}, err
	}
	return principalFromStore(r.Context(), c.Lookup, cl.Sub, "")
}
