package notify

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Feedback is one delivery problem Amazon SES reports after accepting a message:
// the receiving server rejected it (Bounce) or the recipient marked it as spam
// (Complaint). It is built from the case tags set at send time (CaseTags), so it
// carries the case, not the message. Recipients are raw addresses: keep them in
// memory only and mask them before storing or logging.
type Feedback struct {
	Event      string // "Bounce" | "Complaint"
	TenantID   string
	CaseID     string
	Kind       string // notice kind the message belonged to (RECEIPT, REMITTER_RESPONSE, ...)
	Permanent  bool   // bounces: a hard failure (the address will not accept mail)
	SubType    string // e.g. General, NoEmail, Suppressed, ContentRejected
	At         time.Time
	Recipients []string
	Diagnostic string // the remote server's reason; may quote an address
	FeedbackID string
}

type sesRecipient struct {
	EmailAddress   string `json:"emailAddress"`
	DiagnosticCode string `json:"diagnosticCode"`
	Status         string `json:"status"`
	Action         string `json:"action"`
}

type sesEvent struct {
	EventType        string `json:"eventType"`
	NotificationType string `json:"notificationType"` // classic SNS notifications
	Mail             struct {
		Tags map[string][]string `json:"tags"`
	} `json:"mail"`
	Bounce *struct {
		BounceType        string         `json:"bounceType"`
		BounceSubType     string         `json:"bounceSubType"`
		BouncedRecipients []sesRecipient `json:"bouncedRecipients"`
		Timestamp         string         `json:"timestamp"`
		FeedbackID        string         `json:"feedbackId"`
	} `json:"bounce"`
	Complaint *struct {
		ComplainedRecipients  []sesRecipient `json:"complainedRecipients"`
		ComplaintFeedbackType string         `json:"complaintFeedbackType"`
		Timestamp             string         `json:"timestamp"`
		FeedbackID            string         `json:"feedbackId"`
	} `json:"complaint"`
}

func firstTag(tags map[string][]string, k string) string {
	if v := tags[k]; len(v) > 0 {
		return v[0]
	}
	return ""
}

func parseTime(s string) time.Time {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UTC()
	}
	return time.Now().UTC()
}

// ParseFeedback reads an SES event as delivered by EventBridge ({"detail": {...}}),
// by SNS ({"Records":[{"Sns":{"Message":"..."}}]}) or as the bare event JSON, and
// returns the bounces and complaints that carry case tags. Other events (and
// messages sent without tags, such as password resets) are skipped.
func ParseFeedback(raw []byte) ([]Feedback, error) {
	var env struct {
		Detail  json.RawMessage `json:"detail"`
		Records []struct {
			Sns struct {
				Message string `json:"Message"`
			} `json:"Sns"`
		} `json:"Records"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("ses feedback: not JSON: %w", err)
	}
	var events [][]byte
	switch {
	case len(env.Detail) > 0:
		events = append(events, env.Detail)
	case len(env.Records) > 0:
		for _, r := range env.Records {
			events = append(events, []byte(r.Sns.Message))
		}
	default:
		events = append(events, raw)
	}
	var out []Feedback
	for _, b := range events {
		var ev sesEvent
		if err := json.Unmarshal(b, &ev); err != nil {
			return nil, fmt.Errorf("ses feedback: unreadable event: %w", err)
		}
		f := Feedback{
			TenantID: firstTag(ev.Mail.Tags, "tenant_id"), CaseID: firstTag(ev.Mail.Tags, "case_id"), Kind: firstTag(ev.Mail.Tags, "kind"),
		}
		if f.TenantID == "" || f.CaseID == "" || f.Kind == "" {
			continue
		}
		typ := ev.EventType
		if typ == "" {
			typ = ev.NotificationType
		}
		var rs []sesRecipient
		switch {
		case strings.EqualFold(typ, "Bounce") && ev.Bounce != nil:
			f.Event, f.Permanent, f.SubType = "Bounce", strings.EqualFold(ev.Bounce.BounceType, "Permanent"), ev.Bounce.BounceSubType
			f.At, f.FeedbackID, rs = parseTime(ev.Bounce.Timestamp), ev.Bounce.FeedbackID, ev.Bounce.BouncedRecipients
		case strings.EqualFold(typ, "Complaint") && ev.Complaint != nil:
			f.Event, f.SubType = "Complaint", ev.Complaint.ComplaintFeedbackType
			f.At, f.FeedbackID, rs = parseTime(ev.Complaint.Timestamp), ev.Complaint.FeedbackID, ev.Complaint.ComplainedRecipients
		default:
			continue
		}
		for _, r := range rs {
			f.Recipients = append(f.Recipients, r.EmailAddress)
			if f.Diagnostic == "" {
				f.Diagnostic = r.DiagnosticCode
			}
		}
		out = append(out, f)
	}
	return out, nil
}
