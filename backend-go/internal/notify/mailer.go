// Package notify sends the dual close-out emails (remitter + specialists).
package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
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

// OutboxMailer logs emails and appends them to a JSONL outbox file (local
// mode, or AWS without a verified SES sender). Recipients are written masked.
type OutboxMailer struct {
	Path string
	mu   sync.Mutex
	n    int
}

func (m *OutboxMailer) Send(_ context.Context, e Email) (Sent, error) {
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
}

func (m *SESMailer) Send(ctx context.Context, e Email) (Sent, error) {
	body := &types.Body{Text: &types.Content{Data: aws.String(e.Text), Charset: aws.String("UTF-8")}}
	if e.HTML != "" {
		body.Html = &types.Content{Data: aws.String(e.HTML), Charset: aws.String("UTF-8")}
	}
	out, err := m.Client.SendEmail(ctx, &sesv2.SendEmailInput{
		FromEmailAddress: aws.String(m.From),
		Destination:      &types.Destination{ToAddresses: e.To},
		Content: &types.EmailContent{Simple: &types.Message{
			Subject: &types.Content{Data: aws.String(e.Subject), Charset: aws.String("UTF-8")},
			Body:    body,
		}},
	})
	if err != nil {
		return Sent{}, err
	}
	return receipt(e, aws.ToString(out.MessageId), "ses"), nil
}
