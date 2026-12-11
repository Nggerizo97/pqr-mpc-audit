package service

import (
	"testing"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
)

// Any change to a token must invalidate it, including changes to the last
// base64 character that only touch its unused low bits.
func TestFeedbackTokenHasOneSpelling(t *testing.T) {
	d := &Deps{Config: Config{FeedbackTokenSecret: []byte("feedback-secret-0123456789abcdef0123")}}
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	for i := 0; i < 20; i++ { // several MACs, so every final-character case is exercised
		c := domain.PqrCase{TenantID: "tenant-" + string(rune('a'+i)), ID: "case-1", RadicadoNumber: "PQR-2026-00001",
			ConformityDeadline: ptr(time.Now().Add(48 * time.Hour))}
		tok := d.FeedbackToken(c)
		if _, _, ok := d.verifyFeedbackToken(tok, c.RadicadoNumber); !ok {
			t.Fatalf("valid token rejected: %s", tok)
		}
		for _, ch := range alphabet {
			alt := tok[:len(tok)-1] + string(ch)
			if alt == tok {
				continue
			}
			if _, _, ok := d.verifyFeedbackToken(alt, c.RadicadoNumber); ok {
				t.Fatalf("altered token accepted: %s (original %s)", alt, tok)
			}
		}
	}
}

func ptr[T any](v T) *T { return &v }
