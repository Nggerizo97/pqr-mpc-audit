package service

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/repository"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/security"
)

// IngestResult is returned to the webhook caller.
type IngestResult struct {
	CaseID           string            `json:"caseId"`
	RadicadoNumber   string            `json:"radicadoNumber"`
	Status           domain.CaseStatus `json:"status"`
	CreditsRemaining int               `json:"creditsRemaining"`
	SecurityFlags    []string          `json:"securityFlags"`
	// Anonymous petitions (or no email): the petitioner follows the case on the
	// public portal with RadicadoNumber + LookupPin. The PIN is returned here so
	// the intake channel can show it; staff also see it on the case.
	Anonymous bool   `json:"anonymous"`
	LookupPin string `json:"lookupPin,omitempty"`
	LookupURL string `json:"lookupUrl,omitempty"`
}

// Authenticate resolves a raw X-API-Key to its tenant (by SHA-256 hash).
func (d *Deps) Authenticate(ctx context.Context, rawKey string) (domain.Tenant, domain.ApiKey, *APIError) {
	rawKey = strings.TrimSpace(rawKey)
	if rawKey == "" || len(rawKey) > 200 || !strings.HasPrefix(rawKey, "sk_") {
		return domain.Tenant{}, domain.ApiKey{}, apiErr(http.StatusUnauthorized, "invalid_api_key", "missing or malformed X-API-Key")
	}
	t, k, err := d.Store.GetTenantByApiKeyHash(ctx, d.Hasher.HashAPIKey(rawKey))
	if errors.Is(err, repository.ErrNotFound) {
		return t, k, apiErr(http.StatusUnauthorized, "invalid_api_key", "unknown or revoked API key")
	}
	if err != nil {
		return t, k, apiErr(http.StatusInternalServerError, "internal", "could not validate API key")
	}
	return t, k, nil
}

type decodedAttachment struct {
	name, ctype string
	data        []byte
}

func validateIngest(req *domain.IngestRequest) ([]decodedAttachment, *APIError) {
	req.RemitterName = security.CleanSingleLine(req.RemitterName, 120)
	req.RemitterEmail = strings.TrimSpace(req.RemitterEmail)
	req.RemitterPhone = strings.TrimSpace(req.RemitterPhone)
	req.CustomerRef = security.CleanSingleLine(req.CustomerRef, 64)
	req.Subject = security.RedactEmails(security.CleanSingleLine(req.Subject, 200))
	// Habeas Data: addresses typed inside the free text are masked before storage.
	req.Body = security.RedactEmails(security.CleanText(req.Body, 20000))
	if req.IsAnonymous { // Ley 1755/2015 art. 16 núm. 2 (C-951/2014): identity withheld; nothing identifying is kept
		req.RemitterName, req.RemitterEmail, req.RemitterPhone = "", "", ""
	}
	// Only subject and body are required. The email and phone are optional, but if
	// given they must be well-formed.
	switch {
	case req.RemitterEmail != "" && !security.ValidEmail(req.RemitterEmail):
		return nil, apiErr(400, "validation_error", "remitterEmail must be a valid email address (or leave it empty for an anonymous PQR)")
	case req.RemitterPhone != "" && !security.ValidE164Phone(req.RemitterPhone):
		return nil, apiErr(400, "validation_error", "remitterPhone must be in E.164 format with country code (e.g. +573001234567)")
	case req.Subject == "":
		return nil, apiErr(400, "validation_error", "subject is required")
	case len(req.Body) < 10:
		return nil, apiErr(400, "validation_error", "body must contain at least 10 characters")
	case len(req.Attachments) > security.MaxAttachments:
		return nil, apiErr(400, "validation_error", fmt.Sprintf("at most %d attachments", security.MaxAttachments))
	}
	if req.CustomerRef != "" && strings.ContainsAny(req.CustomerRef, " \t\n/\\") {
		return nil, apiErr(400, "validation_error", "customerRef must be a single token")
	}
	out := make([]decodedAttachment, 0, len(req.Attachments))
	for _, a := range req.Attachments {
		data, err := base64.StdEncoding.DecodeString(a.ContentBase64)
		if err != nil {
			return nil, apiErr(400, "validation_error", "attachment content must be base64")
		}
		out = append(out, decodedAttachment{security.SanitizeFilename(a.Filename), a.ContentType, data})
	}
	return out, nil
}

// Ingest runs the webhook pipeline: authenticate → validate → atomic credit
// deduction (402 when exhausted) → attachment security scan → encrypt PII →
// persist → dispatch.
func (d *Deps) Ingest(ctx context.Context, rawKey string, req domain.IngestRequest) (IngestResult, *APIError) {
	tenant, key, aerr := d.Authenticate(ctx, rawKey)
	if aerr != nil {
		return IngestResult{}, aerr
	}
	return d.IngestFor(ctx, tenant, key.ID, req, IngestOptions{Channel: "webhook"})
}

// IngestOptions describes where a PQR came from.
type IngestOptions struct {
	Channel        string // webhook | document-upload | test-console
	SourceUploadID string
	SourceFormat   string
}

// FindCaseByUpload returns the case created from an S3 inbox upload, if any.
func (d *Deps) FindCaseByUpload(ctx context.Context, tenantID, uploadID string) (domain.PqrCase, bool) {
	if uploadID == "" {
		return domain.PqrCase{}, false
	}
	cases, err := d.Store.ListPqrCases(ctx, tenantID)
	if err != nil {
		return domain.PqrCase{}, false
	}
	for _, c := range cases {
		if c.SourceUploadID == uploadID {
			return c, true
		}
	}
	return domain.PqrCase{}, false
}

// IngestFor runs the pipeline for an already-authenticated tenant. apiKeyID is
// empty for console Playground submissions (authenticated by the admin session).
func (d *Deps) IngestFor(ctx context.Context, tenant domain.Tenant, apiKeyID string, req domain.IngestRequest, opts IngestOptions) (IngestResult, *APIError) {
	if tenant.Status() != domain.AccountActive {
		return IngestResult{}, apiErr(http.StatusForbidden, "service_canceled", "This workspace's service has been canceled; new PQRs are not accepted.")
	}
	// Idempotency for at-least-once document events: one case per upload.
	if c, ok := d.FindCaseByUpload(ctx, tenant.ID, opts.SourceUploadID); ok {
		return IngestResult{CaseID: c.ID, RadicadoNumber: c.RadicadoNumber, Status: c.Status, CreditsRemaining: -1, SecurityFlags: c.SecurityFlags,
			Anonymous: c.IsAnonymous, LookupPin: c.LookupPin}, nil
	}
	atts, aerr := validateIngest(&req)
	if aerr != nil {
		return IngestResult{}, aerr
	}

	balance, seq, err := d.Store.DecrementCreditAtomic(ctx, tenant.ID)
	if errors.Is(err, repository.ErrInsufficientCredits) {
		return IngestResult{}, apiErr(http.StatusPaymentRequired, "payment_required", "no credits left: top up your balance to keep ingesting PQRs")
	}
	if errors.Is(err, repository.ErrConflict) {
		return IngestResult{}, apiErr(http.StatusForbidden, "service_canceled", "This workspace's service has been canceled; new PQRs are not accepted.")
	}
	if err != nil {
		return IngestResult{}, apiErr(500, "internal", "could not reserve credit")
	}

	now := d.now()
	anonymous := req.IsAnonymous || req.RemitterEmail == ""
	c := domain.PqrCase{
		ID: repository.NewID(), TenantID: tenant.ID,
		RadicadoNumber: fmt.Sprintf("PQR-%d-%05d", now.Year(), seq),
		Status:         domain.StatusReceived,
		IsAnonymous:    anonymous,
		CustomerRef:    req.CustomerRef,
		SourceChannel:  opts.Channel, SourceUploadID: opts.SourceUploadID, SourceFormat: opts.SourceFormat,
		Subject: req.Subject, RawBody: req.Body,
		AttachmentKeys: []string{}, SecurityFlags: []string{}, CreatedAt: now,
	}
	switch {
	case req.RemitterName != "":
		c.RemitterNameMasked = security.MaskName(req.RemitterName)
	case req.IsAnonymous:
		c.RemitterNameMasked = "Anónimo"
	default:
		c.RemitterNameMasked = "Sin nombre"
	}
	if req.RemitterEmail != "" {
		c.RemitterEmailMasked = security.MaskEmail(req.RemitterEmail)
	}
	if req.RemitterPhone != "" {
		c.RemitterPhoneMasked = security.MaskPhone(req.RemitterPhone)
	}
	// Habeas Data: remitter identity is encrypted before it touches storage.
	// Empty fields stay empty (never a placeholder value).
	var err1, err2, err3 error
	if req.RemitterEmail != "" {
		c.RemitterEmailEnc, err1 = d.PII.Seal(ctx, req.RemitterEmail, security.AAD(tenant.ID, "pqr.remitterEmail"))
	}
	if req.RemitterName != "" {
		c.RemitterNameEnc, err2 = d.PII.Seal(ctx, req.RemitterName, security.AAD(tenant.ID, "pqr.remitterName"))
	}
	if req.RemitterPhone != "" {
		c.RemitterPhoneEnc, err3 = d.PII.Seal(ctx, req.RemitterPhone, security.AAD(tenant.ID, "pqr.remitterPhone"))
	}
	if err1 != nil || err2 != nil || err3 != nil {
		log.Printf("ingest: PII encryption failed: %v %v %v", err1, err2, err3)
		return IngestResult{}, apiErr(500, "internal", "could not protect personal data")
	}
	// No email to answer to: the petitioner follows the case with radicado + PIN.
	if anonymous {
		if err := d.assignLookupPin(ctx, &c); err != nil {
			log.Printf("ingest: lookup PIN for %s: %v", c.ID, err)
			return IngestResult{}, apiErr(500, "internal", "could not create the public lookup PIN")
		}
	}
	if err := d.Store.AppendLedger(ctx, domain.BillingEntry{
		ID: repository.NewID(), TenantID: tenant.ID, PqrCaseID: c.ID, TransactionType: domain.TxPqrConsumption,
		CreditsDelta: -1, BalanceAfter: balance, ReferenceCode: c.RadicadoNumber, CreatedAt: now,
	}); err != nil {
		log.Printf("ingest: ledger append failed for %s: %v", c.ID, err)
	}

	for _, a := range atts {
		v := security.InspectAttachment(a.name, a.ctype, a.data)
		if v.Rejected() {
			for _, f := range v.Flags {
				c.SecurityFlags = append(c.SecurityFlags, f+":"+a.name)
			}
			continue // malicious bytes are never stored
		}
		key := fmt.Sprintf("tenants/%s/pqr/%s/%s", tenant.ID, c.ID, a.name)
		if err := d.Blob.Put(ctx, key, v.DetectedMIME, a.data); err != nil {
			return IngestResult{}, apiErr(500, "internal", "could not store attachment")
		}
		c.AttachmentKeys = append(c.AttachmentKeys, key)
	}
	if len(c.SecurityFlags) > 0 {
		c.Status = domain.StatusRejectedSecurity
		c.AiSummary = "Procesamiento con IA abortado: adjunto con contenido activo o tipo no permitido."
	}
	if err := d.Store.SavePqrCase(ctx, c); err != nil {
		return IngestResult{}, apiErr(500, "internal", "could not save case")
	}
	if apiKeyID != "" {
		_ = d.Store.TouchApiKey(ctx, apiKeyID)
	}

	if c.Status == domain.StatusReceived && d.Dispatcher != nil {
		if err := d.Dispatcher.Dispatch(ctx, tenant.ID, c.ID); err != nil {
			log.Printf("ingest: dispatch failed for %s: %v", c.ID, err)
		}
	}
	res := IngestResult{CaseID: c.ID, RadicadoNumber: c.RadicadoNumber, Status: c.Status, CreditsRemaining: balance, SecurityFlags: c.SecurityFlags,
		Anonymous: c.IsAnonymous, LookupPin: c.LookupPin}
	if c.LookupPin != "" {
		res.LookupURL = d.LookupURL(c.RadicadoNumber)
	}
	if c.Status == domain.StatusRejectedSecurity {
		return res, apiErr(http.StatusUnprocessableEntity, "rejected_security", "attachment failed security inspection; case "+c.RadicadoNumber+" was flagged REJECTED_SECURITY")
	}
	return res, nil
}
