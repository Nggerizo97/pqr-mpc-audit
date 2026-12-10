package ingest

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/aws/aws-lambda-go/events"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/blob"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/security"
)

// ErrObjectNotFound is returned by ObjectStore implementations.
var ErrObjectNotFound = blob.ErrNotFound

// ObjectStore is the subset of S3 the extractor and the console need.
type ObjectStore interface {
	Get(ctx context.Context, key string, max int64) ([]byte, error)
	PutTagged(ctx context.Context, key, contentType string, data []byte, tags map[string]string) error
	SetTags(ctx context.Context, key string, tags map[string]string) error
	GetTags(ctx context.Context, key string) (map[string]string, error)
	Delete(ctx context.Context, key string) error
}

// Object tags. InboxTag must be present on every inbox object: the 1-day
// lifecycle rule targets it and the bucket policy denies inbox writes without it.
const (
	InboxTagKey   = "pqr-inbox"
	InboxTagValue = "1"
	TagStatus     = "pqr-status"
	TagReason     = "pqr-reason"
	TagCase       = "pqr-case"
	TagFormat     = "pqr-format"
	StatusDone    = "processed"
	StatusRejectd = "rejected"
	// StatusQuarantine: ingested but classified as irrelevant (or blocked by the
	// guardrail); kept for review until the 1-day lifecycle rule expires it.
	StatusQuarantine = "quarantine"
)

// InboxSuffix marks raw uploads; EventBridge/S3 filters match it.
const InboxSuffix = ".upload"

// MinMeaningfulChars: documents with fewer letters/digits are treated as a
// wrong or blank file: deleted at once, never ingested, never charged.
const MinMeaningfulChars = 20

// StatusKey holds the outcome of an upload whose raw object was deleted before
// any case existed (empty / near-empty files). It contains no document data.
func StatusKey(tenantID, uploadID string) string {
	return "tenants/" + tenantID + "/upload-status/" + uploadID + ".json"
}

// StatusMarker is the JSON stored at StatusKey.
type StatusMarker struct {
	UploadID   string    `json:"uploadId"`
	Stage      string    `json:"stage"`
	Reason     string    `json:"reason"`
	Format     string    `json:"format"`
	HTTPStatus int       `json:"httpStatus"`
	CreatedAt  time.Time `json:"createdAt"`
}

// emptyReasons are deleted immediately instead of quarantined.
var emptyReasons = map[string]bool{ReasonEmpty: true, ReasonNoText: true, ReasonTooShort: true}

func meaningfulChars(s string) int {
	n := 0
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			n++
		}
	}
	return n
}

var inboxKeyRe = regexp.MustCompile(`^tenants/([A-Za-z0-9-]{8,64})/inbox/([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})\.upload$`)

// InboxKey is the only key layout the system ever signs or processes. The
// tenant comes from the authenticated caller, never from the client.
func InboxKey(tenantID, uploadID string) string {
	return "tenants/" + tenantID + "/inbox/" + uploadID + InboxSuffix
}

// ParseInboxKey returns tenant and upload ids for a valid inbox key.
func ParseInboxKey(key string) (tenantID, uploadID string, ok bool) {
	m := inboxKeyRe.FindStringSubmatch(key)
	if m == nil {
		return "", "", false
	}
	return m[1], m[2], true
}

// ObjectCreated is the normalized trigger (S3 notification or EventBridge).
type ObjectCreated struct {
	Bucket string
	Key    string
	Size   int64
}

// ParseEvent accepts an S3 notification ({"Records":[...]}) or an EventBridge
// "Object Created" event and returns the objects it refers to.
func ParseEvent(raw json.RawMessage) ([]ObjectCreated, error) {
	var probe struct {
		Records    []json.RawMessage `json:"Records"`
		DetailType string            `json:"detail-type"`
	}
	if err := json.Unmarshal(raw, &probe); err != nil {
		return nil, err
	}
	if len(probe.Records) > 0 {
		var ev events.S3Event
		if err := json.Unmarshal(raw, &ev); err != nil {
			return nil, err
		}
		out := make([]ObjectCreated, 0, len(ev.Records))
		for _, r := range ev.Records {
			if !strings.HasPrefix(r.EventName, "ObjectCreated") {
				continue
			}
			key, err := url.QueryUnescape(r.S3.Object.Key) // S3 notifications URL-encode keys
			if err != nil {
				continue
			}
			out = append(out, ObjectCreated{Bucket: r.S3.Bucket.Name, Key: key, Size: r.S3.Object.Size})
		}
		return out, nil
	}
	if probe.DetailType == "Object Created" {
		var ev struct {
			Detail struct {
				Bucket struct{ Name string } `json:"bucket"`
				Object struct {
					Key  string `json:"key"`
					Size int64  `json:"size"`
				} `json:"object"`
			} `json:"detail"`
		}
		if err := json.Unmarshal(raw, &ev); err != nil {
			return nil, err
		}
		return []ObjectCreated{{Bucket: ev.Detail.Bucket.Name, Key: ev.Detail.Object.Key, Size: ev.Detail.Object.Size}}, nil
	}
	return nil, fmt.Errorf("unsupported event")
}

// S3EventFor builds the S3 notification the local server feeds to the handler.
func S3EventFor(bucket, key string, size int64) json.RawMessage {
	ev := events.S3Event{Records: []events.S3EventRecord{{
		EventSource: "aws:s3", EventName: "ObjectCreated:Put", EventTime: time.Now().UTC(),
		S3: events.S3Entity{Bucket: events.S3Bucket{Name: bucket}, Object: events.S3Object{Key: url.QueryEscape(key), Size: size}},
	}}}
	b, _ := json.Marshal(ev)
	return b
}

// ForwardResult is the pqr-ingest-webhook answer.
type ForwardResult struct {
	HTTPStatus     int
	CaseID         string `json:"caseId"`
	RadicadoNumber string `json:"radicadoNumber"`
	Status         string `json:"status"`
	ErrorCode      string
	ErrorMessage   string
}

// Forwarder delivers a normalized PQR to the ingest pipeline for a tenant.
type Forwarder interface {
	Forward(ctx context.Context, tenantID, uploadID string, req domain.IngestRequest, format Format) (ForwardResult, error)
}

// Internal service authentication between pqr-doc-extractor and pqr-ingest-webhook.
const (
	HeaderTenant    = "X-PQR-Tenant"
	HeaderUpload    = "X-PQR-Upload"
	HeaderFormat    = "X-PQR-Format"
	HeaderTimestamp = "X-PQR-Timestamp"
	HeaderSignature = "X-PQR-Signature"
	InternalPath    = "/v1/internal/ingest"
	MaxClockSkew    = 5 * time.Minute
)

// SignInternal returns the HMAC-SHA256 signature binding tenant, upload, format,
// timestamp and body hash.
func SignInternal(secret, tenantID, uploadID, format, ts string, body []byte) string {
	sum := sha256.Sum256(body)
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte("pqr-internal/v1|" + tenantID + "|" + uploadID + "|" + format + "|" + ts + "|" + hex.EncodeToString(sum[:])))
	return "v1=" + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// VerifyInternal checks the signature and the timestamp window.
func VerifyInternal(secret, tenantID, uploadID, format, ts, sig string, body []byte, now time.Time) error {
	if len(secret) < 16 {
		return errors.New("internal secret not configured")
	}
	sec, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return errors.New("bad timestamp")
	}
	if d := now.Sub(time.Unix(sec, 0)); d > MaxClockSkew || d < -MaxClockSkew {
		return errors.New("stale request")
	}
	if !hmac.Equal([]byte(SignInternal(secret, tenantID, uploadID, format, ts, body)), []byte(sig)) {
		return errors.New("bad signature")
	}
	return nil
}

// Outcome is the result of processing one uploaded object.
type Outcome struct {
	TenantID string
	UploadID string
	Status   string // processed | rejected | ignored
	Reason   string
	Format   Format
	CaseID   string
	Flags    []string
}

// Pipeline is the pqr-doc-extractor handler.
type Pipeline struct {
	Objects   ObjectStore
	Extractor *Extractor
	Forwarder Forwarder
}

// Handle processes every object of an S3/EventBridge event. A returned error is
// transient (the event will be retried); permanent problems are recorded as
// "rejected" tags on the object instead.
func (p *Pipeline) Handle(ctx context.Context, raw json.RawMessage) ([]Outcome, error) {
	objs, err := ParseEvent(raw)
	if err != nil {
		return nil, err
	}
	var outs []Outcome
	var firstErr error
	for _, o := range objs {
		out, err := p.Process(ctx, o)
		if err != nil {
			log.Printf("doc-extractor: transient error for %s: %v", o.Key, err)
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		outs = append(outs, out)
	}
	return outs, firstErr
}

// Process extracts, forwards and tags one object.
func (p *Pipeline) Process(ctx context.Context, o ObjectCreated) (Outcome, error) {
	tenantID, uploadID, ok := ParseInboxKey(o.Key)
	if !ok {
		return Outcome{Status: "ignored", Reason: "not an inbox upload"}, nil
	}
	out := Outcome{TenantID: tenantID, UploadID: uploadID}
	if tags, err := p.Objects.GetTags(ctx, o.Key); err == nil && tags[TagStatus] != "" {
		out.Status, out.Reason, out.CaseID = tags[TagStatus], tags[TagReason], tags[TagCase]
		return out, nil // already handled (S3 delivers at least once)
	} else if errors.Is(err, ErrObjectNotFound) {
		out.Status = "ignored"
		return out, nil // processed earlier and deleted
	}
	if o.Size > MaxFileBytes {
		return p.finish(ctx, o.Key, out, reject(ReasonTooLarge, "files are limited to 5 MB"))
	}
	data, err := p.Objects.Get(ctx, o.Key, MaxFileBytes+1)
	if errors.Is(err, ErrObjectNotFound) {
		out.Status = "ignored"
		return out, nil
	}
	if err != nil {
		return out, err
	}

	ext, err := p.Extractor.Extract(ctx, data)
	out.Format, out.Flags = ext.Format, ext.Flags
	if err != nil {
		if _, perm := IsReject(err); perm {
			return p.finish(ctx, o.Key, out, err)
		}
		return out, err
	}
	content := ext.Text
	if ext.Fields != nil {
		content = ext.Fields.Subject + " " + ext.Fields.Body
	}
	if meaningfulChars(content) < MinMeaningfulChars {
		return p.finish(ctx, o.Key, out, reject(ReasonTooShort, "the document has fewer than %d meaningful characters", MinMeaningfulChars))
	}
	var req domain.IngestRequest
	var missing []string
	if ext.Fields != nil {
		req, missing = Normalize(*ext.Fields)
	} else {
		req, missing = ParseFields(ext.Text)
	}
	if len(missing) > 0 {
		return p.finish(ctx, o.Key, out, reject(ReasonMissingFields, "could not find: %s", strings.Join(missing, ", ")))
	}
	// Keep the original PDF as an evidence attachment (re-inspected by ingest).
	// Base64 inflates by 4/3 and a synchronous Lambda payload is capped at 6 MB.
	if ext.Format == FormatPDF {
		if len(data) <= 3<<20 {
			req.Attachments = []domain.Attachment{{Filename: "documento-" + uploadID[:8] + ".pdf", ContentType: security.MimePDF,
				ContentBase64: base64.StdEncoding.EncodeToString(data)}}
		} else {
			out.Flags = append(out.Flags, FlagAttachmentOmitted)
		}
	}
	data, ext.Text = nil, "" // drop the unencrypted extract as soon as possible

	res, err := p.Forwarder.Forward(ctx, tenantID, uploadID, req, ext.Format)
	if err != nil {
		return out, err
	}
	switch {
	case res.HTTPStatus == 202 || res.HTTPStatus == 200 || res.HTTPStatus == 422:
		// 422 still created a case (REJECTED_SECURITY) that the admin can review.
		out.CaseID = res.CaseID
		return p.finish(ctx, o.Key, out, nil)
	case res.HTTPStatus == 402:
		return p.finish(ctx, o.Key, out, reject(ReasonNoCredits, "the workspace has no credits left"))
	case res.HTTPStatus >= 500 || res.HTTPStatus == 429:
		return out, fmt.Errorf("ingest unavailable (HTTP %d)", res.HTTPStatus)
	default:
		return p.finish(ctx, o.Key, out, reject(ReasonIngestRejected, "%s: %s", res.ErrorCode, res.ErrorMessage))
	}
}

// finish records the outcome on the object:
//   - empty / near-empty files are deleted at once (no case, no credit) and a
//     small status marker remembers the 422 outcome;
//   - other rejections are tagged and quarantined until the 1-day lifecycle rule;
//   - ingested files are tagged "processed"; the worker deletes them after a
//     valid classification or quarantines them if they are irrelevant.
func (p *Pipeline) finish(ctx context.Context, key string, out Outcome, rejection error) (Outcome, error) {
	if r, ok := IsReject(rejection); ok && emptyReasons[r.Reason] {
		out.Status, out.Reason = StatusRejectd, r.Reason
		m, _ := json.Marshal(StatusMarker{UploadID: out.UploadID, Stage: "REJECTED", Reason: r.Reason, Format: string(out.Format),
			HTTPStatus: 422, CreatedAt: time.Now().UTC()})
		if err := p.Objects.PutTagged(ctx, StatusKey(out.TenantID, out.UploadID), "application/json", m,
			map[string]string{InboxTagKey: InboxTagValue}); err != nil {
			return out, err
		}
		if err := p.Objects.Delete(ctx, key); err != nil {
			return out, err
		}
		log.Printf("doc-extractor: deleted empty upload %s (%s)", out.UploadID, r.Reason)
		return out, nil
	}
	tags := map[string]string{InboxTagKey: InboxTagValue, TagFormat: string(out.Format)}
	if out.Format == "" {
		tags[TagFormat] = "unknown"
	}
	if rejection != nil {
		r, _ := IsReject(rejection)
		out.Status, out.Reason = StatusRejectd, r.Reason
		tags[TagStatus], tags[TagReason] = StatusRejectd, r.Reason
		log.Printf("doc-extractor: rejected upload %s: %v", out.UploadID, rejection)
	} else {
		out.Status = StatusDone
		tags[TagStatus], tags[TagCase] = StatusDone, out.CaseID
	}
	if out.Status == StatusDone {
		// The worker may already have settled the object (deleted it as a valid
		// PQR or quarantined it as irrelevant); never undo that.
		cur, err := p.Objects.GetTags(ctx, key)
		if errors.Is(err, ErrObjectNotFound) || (err == nil && cur[TagStatus] == StatusQuarantine) {
			return out, nil
		}
	}
	if err := p.Objects.SetTags(ctx, key, tags); err != nil {
		if out.Status == StatusDone && errors.Is(err, ErrObjectNotFound) {
			return out, nil
		}
		return out, err
	}
	return out, nil
}
