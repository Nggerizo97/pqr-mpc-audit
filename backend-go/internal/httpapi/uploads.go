package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/auth"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/blob"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/ingest"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/repository"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/service"
)

// UploadURLTTL is the lifetime of a presigned inbox upload URL.
const UploadURLTTL = 60 * time.Second

// AllowedUploadTypes are the Content-Type values a presigned URL may carry.
// The extractor still identifies the real format from magic bytes.
var AllowedUploadTypes = map[string]bool{
	"application/pdf": true,
	"application/vnd.openxmlformats-officedocument.wordprocessingml.document": true,
	"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":       true,
	"text/plain": true,
	"text/csv":   true,
}

// UploadDeps wires the S3 inbox.
type UploadDeps struct {
	Objects   ingest.ObjectStore
	Presigner blob.Presigner
	// Trigger is called after a local upload is stored (emulates the S3 event). Nil in AWS.
	Trigger func(key string, size int64)
	// LocalPresigner verifies local upload tokens (local server only).
	LocalPresigner *blob.LocalPresigner
}

var uploadIDRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// uploadTenant authenticates either an integration (X-API-Key) or an ADMIN session.
func uploadTenant(r *http.Request, d *service.Deps, a auth.Authenticator) (domain.Tenant, *service.APIError) {
	if k := r.Header.Get("X-API-Key"); k != "" {
		t, _, e := d.Authenticate(r.Context(), k)
		return t, e
	}
	if a == nil {
		return domain.Tenant{}, bad(http.StatusUnauthorized, "unauthenticated", "authentication required")
	}
	p, err := a.Authenticate(r)
	if err != nil {
		return domain.Tenant{}, bad(http.StatusUnauthorized, "unauthenticated", "valid session token or X-API-Key required")
	}
	if !p.IsAdmin() {
		return domain.Tenant{}, bad(http.StatusForbidden, "forbidden", "Document uploads are available to administrators and integrations only.")
	}
	t, err := d.Store.GetTenant(r.Context(), p.TenantID)
	if err != nil {
		return domain.Tenant{}, bad(404, "not_found", "workspace not found")
	}
	return t, nil
}

func requireCredit(t domain.Tenant) *service.APIError {
	if t.Status() != domain.AccountActive {
		return bad(http.StatusForbidden, "service_canceled", "This workspace's service has been canceled; new documents are not accepted.")
	}
	if t.CreditsBalance < 1 { // checked before any extraction/OCR cost is incurred
		return bad(http.StatusPaymentRequired, "payment_required", "no credits left: top up your balance to process documents")
	}
	return nil
}

// RegisterUploads mounts the document-inbox endpoints:
//
//	POST /v1/pqr/upload-url    presigned 60 s PUT bound to tenants/{tenantId}/inbox/{uuid}.upload
//	GET  /v1/pqr/uploads/{id}  pipeline status (uploaded → extracted → ingested → investigated)
//
// and, when u.LocalPresigner is set (local server only):
//
//	PUT  /v1/pqr/upload/{token}  S3 presigned-PUT emulation
//	POST /v1/pqr/upload          direct upload (raw body) used by scripts
func RegisterUploads(mux *http.ServeMux, d *service.Deps, a auth.Authenticator, u UploadDeps) {
	mux.HandleFunc("POST /v1/pqr/upload-url", func(w http.ResponseWriter, r *http.Request) {
		t, e := uploadTenant(r, d, a)
		if e != nil {
			writeErr(w, e)
			return
		}
		var in struct {
			Filename      string `json:"filename"`
			ContentType   string `json:"contentType"`
			ContentLength int64  `json:"contentLength"`
		}
		if e := decodeJSON(w, r, 4<<10, &in); e != nil {
			writeErr(w, e)
			return
		}
		ct := strings.ToLower(strings.TrimSpace(strings.SplitN(in.ContentType, ";", 2)[0]))
		switch {
		case !AllowedUploadTypes[ct]:
			writeErr(w, bad(http.StatusUnsupportedMediaType, "unsupported_media_type", "Upload a PDF, Word (.docx), Excel (.xlsx) or text file."))
			return
		case in.ContentLength < 1 || in.ContentLength > ingest.MaxFileBytes:
			writeErr(w, bad(http.StatusRequestEntityTooLarge, "invalid_size", "Files must be between 1 byte and 5 MB."))
			return
		}
		if e := requireCredit(t); e != nil {
			writeErr(w, e)
			return
		}
		id := repository.NewID()
		key := ingest.InboxKey(t.ID, id) // server-bound: never client-chosen
		put, err := u.Presigner.PresignPut(r.Context(), key, ct, in.ContentLength, map[string]string{ingest.InboxTagKey: ingest.InboxTagValue}, UploadURLTTL)
		if err != nil {
			log.Printf("upload-url: presign: %v", err)
			writeErr(w, bad(502, "storage_unavailable", "Could not prepare the upload. Please try again."))
			return
		}
		writeJSON(w, 201, map[string]any{"uploadId": id, "upload": put, "expiresInSeconds": int(UploadURLTTL.Seconds()), "statusPath": "/v1/pqr/uploads/" + id})
	})

	mux.HandleFunc("GET /v1/pqr/uploads/{id}", func(w http.ResponseWriter, r *http.Request) {
		t, e := uploadTenant(r, d, a)
		if e != nil {
			writeErr(w, e)
			return
		}
		id := r.PathValue("id")
		if !uploadIDRe.MatchString(id) {
			writeErr(w, bad(400, "validation_error", "invalid upload id"))
			return
		}
		st, ok := uploadStatus(r.Context(), d, u.Objects, t.ID, id)
		if !ok {
			writeErr(w, bad(404, "not_found", "Upload not found, or it expired (raw uploads are kept for at most 1 day)."))
			return
		}
		code := 200
		if st["stage"] == "REJECTED" { // the document could not be processed as a PQR
			code = http.StatusUnprocessableEntity
			st["error"] = map[string]string{"code": "unprocessable_document", "message": fmt.Sprint(st["reason"])}
		}
		writeJSON(w, code, st)
	})

	if u.LocalPresigner == nil {
		return
	}
	store := func(ctx context.Context, w http.ResponseWriter, key, ct string, data []byte) bool {
		if err := u.Objects.PutTagged(ctx, key, ct, data, map[string]string{ingest.InboxTagKey: ingest.InboxTagValue}); err != nil {
			writeErr(w, bad(500, "internal", "could not store upload"))
			return false
		}
		if u.Trigger != nil {
			u.Trigger(key, int64(len(data)))
		}
		return true
	}

	mux.HandleFunc("PUT /v1/pqr/upload/{token}", func(w http.ResponseWriter, r *http.Request) {
		g, err := u.LocalPresigner.Verify(r.PathValue("token"))
		if err != nil {
			writeErr(w, bad(http.StatusForbidden, "access_denied", err.Error()))
			return
		}
		if ct := strings.SplitN(r.Header.Get("Content-Type"), ";", 2)[0]; !strings.EqualFold(strings.TrimSpace(ct), g.ContentType) {
			writeErr(w, bad(http.StatusForbidden, "signature_mismatch", "Content-Type does not match the signed upload"))
			return
		}
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, g.ContentLength+1))
		if err != nil || int64(len(data)) != g.ContentLength {
			writeErr(w, bad(http.StatusForbidden, "signature_mismatch", "Content-Length does not match the signed upload"))
			return
		}
		if store(r.Context(), w, g.Key, g.ContentType, data) {
			w.WriteHeader(http.StatusOK)
		}
	})

	mux.HandleFunc("POST /v1/pqr/upload", func(w http.ResponseWriter, r *http.Request) {
		t, e := uploadTenant(r, d, a)
		if e != nil {
			writeErr(w, e)
			return
		}
		ct := strings.ToLower(strings.TrimSpace(strings.SplitN(r.Header.Get("Content-Type"), ";", 2)[0]))
		if !AllowedUploadTypes[ct] {
			writeErr(w, bad(http.StatusUnsupportedMediaType, "unsupported_media_type", "Upload a PDF, Word (.docx), Excel (.xlsx) or text file."))
			return
		}
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, ingest.MaxFileBytes))
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			writeErr(w, bad(http.StatusRequestEntityTooLarge, "invalid_size", "Files must be between 1 byte and 5 MB."))
			return
		}
		if err != nil || len(data) == 0 {
			writeErr(w, bad(400, "invalid_size", "Files must be between 1 byte and 5 MB."))
			return
		}
		if e := requireCredit(t); e != nil {
			writeErr(w, e)
			return
		}
		id := repository.NewID()
		if store(r.Context(), w, ingest.InboxKey(t.ID, id), ct, data) {
			writeJSON(w, 202, map[string]any{"uploadId": id, "statusPath": "/v1/pqr/uploads/" + id})
		}
	})
}

// UploadStep is one stage of the document pipeline badge.
type UploadStep struct {
	Key   string `json:"key"`
	State string `json:"state"` // done | active | pending | failed
}

func steps(states ...string) []UploadStep {
	keys := []string{"uploaded", "extracted", "ingested", "investigated"}
	out := make([]UploadStep, len(keys))
	for i, k := range keys {
		st := "pending"
		if i < len(states) {
			st = states[i]
		}
		out[i] = UploadStep{Key: k, State: st}
	}
	return out
}

func uploadStatus(ctx context.Context, d *service.Deps, objects ingest.ObjectStore, tenantID, id string) (map[string]any, bool) {
	res := map[string]any{"uploadId": id}
	if c, ok := d.FindCaseByUpload(ctx, tenantID, id); ok {
		res["caseId"], res["radicadoNumber"], res["caseStatus"], res["format"] = c.ID, c.RadicadoNumber, c.Status, c.SourceFormat
		switch c.Status {
		case domain.StatusRejectedIrrelevant:
			res["stage"], res["reason"], res["steps"] = "REJECTED", domain.LedgerReasonIrrelevant, steps("done", "done", "done", "failed")
			return res, true
		case domain.StatusRejectedSecurity:
			res["stage"], res["reason"], res["steps"] = "REJECTED", "SECURITY_BLOCKED", steps("done", "done", "done", "failed")
			return res, true
		}
		inv := "active"
		switch c.Status {
		case domain.StatusReadyForReview, domain.StatusClosed:
			inv = "done"
		case domain.StatusRejectedSecurity:
			inv = "failed"
		}
		res["stage"], res["steps"] = "INGESTED", steps("done", "done", "done", inv)
		if inv == "done" {
			res["stage"] = "INVESTIGATED"
		}
		return res, true
	}
	tags, err := objects.GetTags(ctx, ingest.InboxKey(tenantID, id))
	if err != nil {
		// Empty / near-empty uploads are deleted at once; a marker keeps the outcome.
		b, merr := objects.Get(ctx, ingest.StatusKey(tenantID, id), 4<<10)
		var m ingest.StatusMarker
		if merr != nil || json.Unmarshal(b, &m) != nil || m.UploadID != id {
			return nil, false
		}
		res["stage"], res["reason"], res["format"], res["steps"] = m.Stage, m.Reason, m.Format, steps("done", "failed")
		res["rawDeleted"] = true
		return res, true
	}
	res["format"] = tags[ingest.TagFormat]
	switch tags[ingest.TagStatus] {
	case ingest.StatusRejectd:
		reason := tags[ingest.TagReason]
		res["stage"], res["reason"] = "REJECTED", reason
		if reason == ingest.ReasonNoCredits || reason == ingest.ReasonIngestRejected {
			res["steps"] = steps("done", "done", "failed")
		} else {
			res["steps"] = steps("done", "failed")
		}
	case ingest.StatusQuarantine:
		res["stage"], res["reason"], res["caseId"] = "REJECTED", tags[ingest.TagReason], tags[ingest.TagCase]
		res["steps"] = steps("done", "done", "done", "failed")
	case ingest.StatusDone: // tagged, case lookup raced: report as ingested
		res["stage"], res["steps"], res["caseId"] = "INGESTED", steps("done", "done", "done", "active"), tags[ingest.TagCase]
	default:
		res["stage"], res["steps"] = "PROCESSING", steps("done", "active")
	}
	return res, true
}

// RegisterInternalIngest mounts the HMAC-authenticated route that
// pqr-doc-extractor uses to hand normalized documents to the ingest pipeline.
func RegisterInternalIngest(mux *http.ServeMux, d *service.Deps, secret string) {
	mux.HandleFunc("POST "+ingest.InternalPath, func(w http.ResponseWriter, r *http.Request) {
		body, e := readBody(w, r, 8<<20)
		if e != nil {
			writeErr(w, e)
			return
		}
		h := r.Header
		tenantID, uploadID, format := h.Get(ingest.HeaderTenant), h.Get(ingest.HeaderUpload), h.Get(ingest.HeaderFormat)
		if err := ingest.VerifyInternal(secret, tenantID, uploadID, format, h.Get(ingest.HeaderTimestamp), h.Get(ingest.HeaderSignature), body, time.Now()); err != nil {
			writeErr(w, bad(http.StatusUnauthorized, "invalid_signature", "internal request rejected"))
			return
		}
		var req domain.IngestRequest
		if err := json.Unmarshal(body, &req); err != nil {
			writeErr(w, bad(400, "bad_request", "invalid JSON body"))
			return
		}
		t, err := d.Store.GetTenant(r.Context(), tenantID)
		if err != nil {
			writeErr(w, bad(404, "not_found", "tenant not found"))
			return
		}
		res, ae := d.IngestFor(r.Context(), t, "", req, service.IngestOptions{Channel: "document-upload", SourceUploadID: uploadID, SourceFormat: format})
		if ae != nil {
			if ae.Status == http.StatusUnprocessableEntity {
				writeJSON(w, ae.Status, map[string]any{"error": ae, "result": res})
				return
			}
			writeErr(w, ae)
			return
		}
		writeJSON(w, http.StatusAccepted, res)
	})
}
