package notify

import (
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
)

const bounceEvent = `{
  "eventType": "Bounce",
  "mail": {"messageId": "m1", "destination": ["peticionario@example.com"],
    "tags": {"tenant_id": ["t-1"], "case_id": ["c-9"], "kind": ["RECEIPT"], "ses:configuration-set": ["cs"]}},
  "bounce": {"bounceType": "Permanent", "bounceSubType": "General", "timestamp": "2026-12-16T17:49:12.123Z", "feedbackId": "fb-1",
    "bouncedRecipients": [{"emailAddress": "peticionario@example.com", "action": "failed", "status": "5.7.0",
      "diagnosticCode": "smtp; 550-5.7.40 Your email has been blocked because the From: header isn't aligned (peticionario@example.com)"}]}
}`

func TestParseFeedbackAcceptsEventBridgeSnsAndBareEvents(t *testing.T) {
	envelopes := map[string]string{
		"eventbridge": `{"version":"0","source":"aws.ses","detail-type":"Email Bounced","detail":` + bounceEvent + `}`,
		"sns":         `{"Records":[{"Sns":{"Message":` + quote(bounceEvent) + `}}]}`,
		"bare":        bounceEvent,
	}
	for name, raw := range envelopes {
		got, err := ParseFeedback([]byte(raw))
		if err != nil || len(got) != 1 {
			t.Fatalf("%s: %v %+v", name, err, got)
		}
		f := got[0]
		if f.Event != "Bounce" || !f.Permanent || f.SubType != "General" || f.TenantID != "t-1" || f.CaseID != "c-9" || f.Kind != "RECEIPT" ||
			f.FeedbackID != "fb-1" || len(f.Recipients) != 1 || f.At.Year() != 2026 || !strings.Contains(f.Diagnostic, "5.7.40") {
			t.Errorf("%s: %+v", name, f)
		}
	}
}

func quote(s string) string {
	b := new(strings.Builder)
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"', '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\n':
			b.WriteString(`\n`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func TestParseFeedbackKeepsOnlyTaggedBouncesAndComplaints(t *testing.T) {
	complaint := `{"eventType":"Complaint","mail":{"tags":{"tenant_id":["t"],"case_id":["c"],"kind":["REMITTER_RESPONSE"]}},
	  "complaint":{"complaintFeedbackType":"abuse","timestamp":"2026-12-16T18:00:00Z","complainedRecipients":[{"emailAddress":"a@example.com"}]}}`
	untagged := `{"eventType":"Bounce","mail":{"tags":{}},"bounce":{"bounceType":"Permanent","bouncedRecipients":[{"emailAddress":"x@example.com"}]}}`
	delivery := `{"eventType":"Delivery","mail":{"tags":{"tenant_id":["t"],"case_id":["c"],"kind":["RECEIPT"]}}}`
	for name, raw := range map[string]string{"untagged": untagged, "delivery": delivery} {
		if got, err := ParseFeedback([]byte(raw)); err != nil || len(got) != 0 {
			t.Errorf("%s must be skipped: %v %+v", name, err, got)
		}
	}
	got, err := ParseFeedback([]byte(complaint))
	if err != nil || len(got) != 1 || got[0].Event != "Complaint" || got[0].SubType != "abuse" || got[0].Permanent {
		t.Fatalf("complaint: %v %+v", err, got)
	}
	if _, err := ParseFeedback([]byte(`not json`)); err == nil {
		t.Error("malformed input must be an error")
	}
}

func TestSESSendInputCarriesCaseTagsAndDropsInvalidOnes(t *testing.T) {
	m := &SESMailer{ConfigurationSet: "cfg"}
	e := Email{To: []string{"a@example.com"}, Subject: "s", Text: "t",
		Tags: map[string]string{"tenant_id": "t-1", "case_id": "bad value with spaces", "kind": "RECEIPT", "extra": "ignored"}}
	in := m.sendInput("sender@example.com", e)
	if aws.ToString(in.ConfigurationSetName) != "cfg" || len(in.EmailTags) != 2 {
		t.Fatalf("config set / tags: %v %+v", aws.ToString(in.ConfigurationSetName), in.EmailTags)
	}
	if aws.ToString(in.EmailTags[0].Name) != "tenant_id" || aws.ToString(in.EmailTags[1].Name) != "kind" {
		t.Errorf("only valid, known tags are sent, in a fixed order: %+v", in.EmailTags)
	}
	// Without a configuration set the request is exactly what it was before this feature.
	plain := (&SESMailer{}).sendInput("sender@example.com", e)
	if plain.ConfigurationSetName != nil || len(plain.EmailTags) != 0 {
		t.Errorf("no configuration set, no tags: %+v", plain)
	}
}
