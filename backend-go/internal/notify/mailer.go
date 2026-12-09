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
)

// Email is one outbound message.
type Email struct {
	To      []string `json:"to"`
	Subject string   `json:"subject"`
	Text    string   `json:"text"`
	Kind    string   `json:"kind"` // REMITTER_RESPONSE | SPECIALIST_AUDIT
}

// Sent records a delivery attempt.
type Sent struct {
	Email
	MessageID string    `json:"messageId"`
	SentAt    time.Time `json:"sentAt"`
	Transport string    `json:"transport"`
}

// Mailer delivers emails.
type Mailer interface {
	Send(ctx context.Context, e Email) (Sent, error)
}

// OutboxMailer logs emails to the console and appends them to a JSONL outbox
// file. Used locally and in sandboxes without SES production access.
type OutboxMailer struct {
	Path string
	mu   sync.Mutex
	n    int
}

func (m *OutboxMailer) Send(_ context.Context, e Email) (Sent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.n++
	s := Sent{Email: e, MessageID: fmt.Sprintf("local-%d-%d", time.Now().UnixNano(), m.n), SentAt: time.Now().UTC(), Transport: "outbox"}
	log.Printf("[mail:%s] to=%v subject=%q", e.Kind, e.To, e.Subject)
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
	b, _ := json.Marshal(s)
	_, err = f.Write(append(b, '\n'))
	return s, err
}

// SESMailer sends through Amazon SES v2.
type SESMailer struct {
	Client *sesv2.Client
	From   string
}

func (m *SESMailer) Send(ctx context.Context, e Email) (Sent, error) {
	out, err := m.Client.SendEmail(ctx, &sesv2.SendEmailInput{
		FromEmailAddress: aws.String(m.From),
		Destination:      &types.Destination{ToAddresses: e.To},
		Content: &types.EmailContent{Simple: &types.Message{
			Subject: &types.Content{Data: aws.String(e.Subject), Charset: aws.String("UTF-8")},
			Body:    &types.Body{Text: &types.Content{Data: aws.String(e.Text), Charset: aws.String("UTF-8")}},
		}},
	})
	if err != nil {
		return Sent{}, err
	}
	return Sent{Email: e, MessageID: aws.ToString(out.MessageId), SentAt: time.Now().UTC(), Transport: "ses"}, nil
}
