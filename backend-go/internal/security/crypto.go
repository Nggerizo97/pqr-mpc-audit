package security

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/sha3"
)

// MinPepperBytes is the minimum length of API_KEY_HMAC_PEPPER.
const MinPepperBytes = 32

// KeyHasher derives keyed, one-way digests with HMAC-SHA3-512. SHA3-512 keeps a
// 256-bit security margin even against Grover-style quadratic speed-ups, and
// the server-side pepper means a leaked table cannot be brute-forced offline.
type KeyHasher struct {
	apiKeyKey []byte
	emailKey  []byte
	anonKey   []byte
}

// NewKeyHasher derives independent sub-keys for each purpose from the pepper.
func NewKeyHasher(pepper []byte) (*KeyHasher, error) {
	if len(pepper) < MinPepperBytes {
		return nil, fmt.Errorf("API_KEY_HMAC_PEPPER must be at least %d bytes", MinPepperBytes)
	}
	return &KeyHasher{
		apiKeyKey: hmacSHA3(pepper, []byte("pqr/v1/api-key")),
		emailKey:  hmacSHA3(pepper, []byte("pqr/v1/email-index")),
		anonKey:   hmacSHA3(pepper, []byte("pqr/v1/anonymized-tenant")),
	}, nil
}

func hmacSHA3(key, msg []byte) []byte {
	m := hmac.New(sha3.New512, key)
	m.Write(msg)
	return m.Sum(nil)
}

// HashAPIKey returns hex(HMAC-SHA3-512(k_api, raw)). Raw keys are never stored.
func (h *KeyHasher) HashAPIKey(raw string) string {
	return hex.EncodeToString(hmacSHA3(h.apiKeyKey, []byte(raw)))
}

// EmailIndex is a deterministic blind index used to find a user by email
// without storing the email in clear text.
func (h *KeyHasher) EmailIndex(email string) string {
	return hex.EncodeToString(hmacSHA3(h.emailKey, []byte(strings.ToLower(strings.TrimSpace(email)))))
}

// AnonRef is the stable pseudonym that replaces a deleted tenant's id in the
// retained billing ledger and audit log. It cannot be reversed to the id
// without the server-side pepper.
func (h *KeyHasher) AnonRef(tenantID string) string {
	return "anon_" + hex.EncodeToString(hmacSHA3(h.anonKey, []byte(tenantID)))[:32]
}

// DecodeSecret accepts hex, base64 or raw text and returns the bytes.
func DecodeSecret(s string) []byte {
	s = strings.TrimSpace(s)
	if b, err := hex.DecodeString(s); err == nil && len(b) >= 16 {
		return b
	}
	if b, err := base64.StdEncoding.DecodeString(s); err == nil && len(b) >= 16 {
		return b
	}
	return []byte(s)
}

// RandomHex returns n random bytes hex-encoded.
func RandomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Argon2id parameters (OWASP 2024 minimum: m=19 MiB, t=2, p=1).
var (
	argonTime    uint32 = 2
	argonMemory  uint32 = 19 * 1024
	argonThreads uint8  = 1
)

// MinPasswordLength for local accounts.
const MinPasswordLength = 10

// ValidatePassword enforces a minimal policy (length + not all one class).
func ValidatePassword(p string) error {
	if len(p) < MinPasswordLength || len(p) > 128 {
		return fmt.Errorf("password must be %d-128 characters", MinPasswordLength)
	}
	var lower, upper, digit, other bool
	for _, r := range p {
		switch {
		case r >= 'a' && r <= 'z':
			lower = true
		case r >= 'A' && r <= 'Z':
			upper = true
		case r >= '0' && r <= '9':
			digit = true
		default:
			other = true
		}
	}
	n := 0
	for _, b := range []bool{lower, upper, digit, other} {
		if b {
			n++
		}
	}
	if n < 3 {
		return errors.New("password must mix at least three of: lowercase, uppercase, digits, symbols")
	}
	return nil
}

// HashPassword returns a PHC-formatted Argon2id hash.
func HashPassword(p string) string {
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	key := argon2.IDKey([]byte(p), salt, argonTime, argonMemory, argonThreads, 32)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMemory, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key))
}

// dummyHash is verified against when a user does not exist, so response time
// does not reveal which emails are registered.
var dummyHash = HashPassword(RandomHex(16))

// VerifyPassword checks p against a PHC Argon2id hash in constant time.
// An empty hash still burns the same CPU (user-enumeration resistance).
func VerifyPassword(p, phc string) bool {
	if phc == "" {
		verify(p, dummyHash)
		return false
	}
	return verify(p, phc)
}

func verify(p, phc string) bool {
	parts := strings.Split(phc, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var m, t uint32
	var th uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &th); err != nil {
		return false
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[4])
	want, err2 := base64.RawStdEncoding.DecodeString(parts[5])
	if err1 != nil || err2 != nil {
		return false
	}
	got := argon2.IDKey([]byte(p), salt, t, m, th, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}
