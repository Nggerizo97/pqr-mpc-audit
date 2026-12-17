// Package notify sends the dual close-out emails (remitter + specialists).
package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/sesv2/types"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/security"
)

// Email is one outbound message. To holds decrypted addresses and lives only
// in memory for the duration of the send.
type Email struct {
	To      []string
	Subject string
	Text    string
	// HTML is an optional HTML alternative of Text (multipart/alternative).
	HTML string
	Kind string // REMITTER_RESPONSE | SPECIALIST_AUDIT | ...
	// Tags travel with the message as SES message tags and come back in bounce and
	// complaint events, so a failed delivery can be matched to its case (see CaseTags).
	Tags map[string]string
}

// CaseTags are the SES message tags that tie a delivery event to its case. They hold
// identifiers only, never addresses or text.
func CaseTags(tenantID, caseID, kind string) map[string]string {
	return map[string]string{"tenant_id": tenantID, "case_id": caseID, "kind": kind}
}

// sesTagOK reports whether v is a valid SES tag name or value (ASCII letters, digits,
// "_", "-", ".", "@"; at most 256 characters).
func sesTagOK(v string) bool {
	if v == "" || len(v) > 256 {
		return false
	}
	for _, r := range v {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '.' || r == '@') {
			return false
		}
	}
	return true
}

// Sent is the delivery receipt. It never contains raw addresses.
type Sent struct {
	Kind      string    `json:"kind"`
	ToMasked  []string  `json:"toMasked"`
	Subject   string    `json:"subject"`
	MessageID string    `json:"messageId"`
	SentAt    time.Time `json:"sentAt"`
	Transport string    `json:"transport"`
}

func cleanHeader(s string) string {
	return security.CleanSingleLine(s, 500)
}

func cleanRecipients(in []string) ([]string, error) {
	out := make([]string, 0, len(in))
	for _, addr := range in {
		addr = strings.TrimSpace(addr)
		if !security.ValidEmail(addr) {
			return nil, fmt.Errorf("invalid recipient address")
		}
		out = append(out, addr)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no recipients")
	}
	return out, nil
}

func maskAll(in []string) []string {
	out := make([]string, len(in))
	for i, e := range in {
		out[i] = security.MaskEmail(e)
	}
	return out
}

func receipt(e Email, id, transport string) Sent {
	return Sent{Kind: e.Kind, ToMasked: maskAll(e.To), Subject: e.Subject, MessageID: id, SentAt: time.Now().UTC(), Transport: transport}
}

// Mailer delivers emails.
type Mailer interface {
	Send(ctx context.Context, e Email) (Sent, error)
}

// TransportSuppressed marks emails built but deliberately not sent (demo workspaces).
const TransportSuppressed = "suppressed-demo"

// SuppressedMailer never contacts a mail server: it returns the receipt of what
// would have been sent (masked recipients), so demo workspaces keep a complete
// delivery history without using the production sender's reputation.
type SuppressedMailer struct{}

func (SuppressedMailer) Send(_ context.Context, e Email) (Sent, error) {
	to, err := cleanRecipients(e.To)
	if err != nil {
		return Sent{}, err
	}
	e.To, e.Subject = to, cleanHeader(e.Subject)
	return receipt(e, "", TransportSuppressed), nil
}

// OutboxMailer logs emails and appends them to a JSONL outbox file (local
// mode, or AWS without a verified SES sender). Recipients are written masked.
type OutboxMailer struct {
	Path string
	mu   sync.Mutex
	n    int
}

func (m *OutboxMailer) Send(_ context.Context, e Email) (Sent, error) {
	to, err := cleanRecipients(e.To)
	if err != nil {
		return Sent{}, err
	}
	e.To = to
	e.Subject = cleanHeader(e.Subject)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.n++
	s := receipt(e, fmt.Sprintf("local-%d-%d", time.Now().UnixNano(), m.n), "outbox")
	log.Printf("[mail:%s] to=%v subject=%q", e.Kind, s.ToMasked, e.Subject)
	if m.Path == "" {
		return s, nil
	}
	if err := os.MkdirAll(filepath.Dir(m.Path), 0o755); err != nil {
		return s, err
	}
	f, err := os.OpenFile(m.Path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return s, err
	}
	defer f.Close()
	b, _ := json.Marshal(struct {
		Sent
		Text string `json:"text"`
		HTML string `json:"html,omitempty"`
	}{s, e.Text, e.HTML})
	_, err = f.Write(append(b, '\n'))
	return s, err
}

// SESMailer sends through Amazon SES v2.
type SESMailer struct {
	Client *sesv2.Client
	From   string
	// ConfigurationSet, when set, publishes bounce and complaint events (see
	// ParseFeedback). Invalid tags are dropped rather than failing the send.
	ConfigurationSet string
}

// sendInput builds the SES request for e (recipients already cleaned).
func (m *SESMailer) sendInput(from string, e Email) *sesv2.SendEmailInput {
	body := &types.Body{Text: &types.Content{Data: aws.String(e.Text), Charset: aws.String("UTF-8")}}
	if e.HTML != "" {
		body.Html = &types.Content{Data: aws.String(e.HTML), Charset: aws.String("UTF-8")}
	}
	in := &sesv2.SendEmailInput{
		FromEmailAddress: aws.String(from),
		Destination:      &types.Destination{ToAddresses: e.To},
		Content: &types.EmailContent{Simple: &types.Message{
			Subject: &types.Content{Data: aws.String(e.Subject), Charset: aws.String("UTF-8")},
			Body:    body,
		}},
	}
	if m.ConfigurationSet != "" {
		in.ConfigurationSetName = aws.String(m.ConfigurationSet)
		for _, k := range []string{"tenant_id", "case_id", "kind"} { // fixed order: stable requests
			if v, ok := e.Tags[k]; ok && sesTagOK(v) {
				in.EmailTags = append(in.EmailTags, types.MessageTag{Name: aws.String(k), Value: aws.String(v)})
			}
		}
	}
	return in
}

func (m *SESMailer) Send(ctx context.Context, e Email) (Sent, error) {
	to, err := cleanRecipients(e.To)
	if err != nil {
		return Sent{}, err
	}
	from := strings.TrimSpace(m.From)
	if !security.ValidEmail(from) {
		return Sent{}, fmt.Errorf("invalid sender address")
	}
	e.To = to
	e.Subject = cleanHeader(e.Subject)
	out, err := m.Client.SendEmail(ctx, m.sendInput(from, e))
	if err != nil {
		return Sent{}, err
	}
	return receipt(e, aws.ToString(out.MessageId), "ses"), nil
}
