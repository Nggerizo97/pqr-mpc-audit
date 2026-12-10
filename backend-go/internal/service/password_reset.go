package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"sync"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/notify"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/security"
)

// Local-mode password reset. In AWS, Cognito sends and checks the code itself
// (the browser calls Cognito's ForgotPassword/ConfirmForgotPassword directly).
const (
	resetCodeTTL      = 15 * time.Minute
	resetMaxAttempts  = 5
	resetCodeDigits   = 6
	resetEmailSubject = "Your PQR Audit password reset code"
)

type resetEntry struct {
	hash     [32]byte
	expires  time.Time
	attempts int
}

// Codes live in memory only, as SHA-256 hashes, keyed by user id.
var resets = struct {
	sync.Mutex
	m map[string]*resetEntry
}{m: map[string]*resetEntry{}}

func newResetCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%0*d", resetCodeDigits, n.Int64()), nil
}

// RequestPasswordReset emails a one-time code. It answers the same way whether
// or not the email has an account, so it cannot be used to discover users.
func (d *Deps) RequestPasswordReset(ctx context.Context, email string) {
	u, err := d.Store.GetUserByEmailIndex(ctx, d.Hasher.EmailIndex(email))
	if err != nil || !u.IsActive {
		return
	}
	code, err := newResetCode()
	if err != nil {
		log.Printf("password reset: code generation failed: %v", err)
		return
	}
	resets.Lock()
	resets.m[u.ID] = &resetEntry{hash: sha256.Sum256([]byte(code)), expires: d.now().Add(resetCodeTTL)}
	resets.Unlock()
	text := fmt.Sprintf("Your PQR Audit password reset code is %s.\n\nIt expires in %d minutes. If you did not ask to reset your password, ignore this email; your password has not changed.",
		code, int(resetCodeTTL.Minutes()))
	if _, err := d.Mailer.Send(ctx, notify.Email{To: []string{email}, Subject: resetEmailSubject, Text: text, Kind: "PASSWORD_RESET"}); err != nil {
		log.Printf("password reset: send failed: %v", err)
	}
}

// ResetPassword checks the emailed code and sets a new password.
func (d *Deps) ResetPassword(ctx context.Context, email, code, newPassword, source string) *APIError {
	if err := security.ValidatePassword(newPassword); err != nil {
		return apiErr(http.StatusBadRequest, "weak_password", "Password: "+err.Error()+".")
	}
	invalid := apiErr(http.StatusBadRequest, "invalid_code", "That code is wrong or has expired. Request a new one.")
	u, err := d.Store.GetUserByEmailIndex(ctx, d.Hasher.EmailIndex(email))
	if err != nil || !u.IsActive {
		return invalid
	}
	got := sha256.Sum256([]byte(code))
	resets.Lock()
	e, ok := resets.m[u.ID]
	if ok {
		e.attempts++
	}
	valid := ok && d.now().Before(e.expires) && e.attempts <= resetMaxAttempts && subtle.ConstantTimeCompare(got[:], e.hash[:]) == 1
	if ok && (valid || e.attempts >= resetMaxAttempts || !d.now().Before(e.expires)) {
		delete(resets.m, u.ID) // single use; burned after too many tries or expiry
	}
	resets.Unlock()
	if !valid {
		return invalid
	}
	if err := d.Store.SetPasswordHash(ctx, u.ID, u.TenantID, security.HashPassword(newPassword)); err != nil {
		return apiErr(http.StatusInternalServerError, "internal", "could not update the password")
	}
	d.Audit(ctx, u.TenantID, u.ID, security.MaskEmail(email), domain.AuditPasswordReset, u.ID, source)
	return nil
}
