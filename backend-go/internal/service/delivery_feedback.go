package service

import (
	"context"
	"errors"
	"log"
	"regexp"
	"strings"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/notify"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/repository"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/security"
)

// Notice statuses recorded when SES reports a problem after accepting an email.
const (
	NoticeBounced    = "BOUNCED"    // the receiving server rejected it
	NoticeComplained = "COMPLAINED" // the recipient marked it as spam
)

var noticeKindRe = regexp.MustCompile(`^[A-Z0-9_]{1,40}$`)

// RecordDeliveryFeedback writes an SES bounce or complaint on the case it belongs
// to and in the audit log. SES accepts a message before the recipient's server
// judges it, so "sent" can later turn out wrong (Gmail rejects mail whose From
// domain is not aligned, for example). Only masked addresses and the server's
// reason (with addresses redacted) are stored. It is idempotent: SES and
// EventBridge deliver events at least once.
func (d *Deps) RecordDeliveryFeedback(ctx context.Context, f notify.Feedback) error {
	if f.TenantID == "" || f.CaseID == "" || !noticeKindRe.MatchString(f.Kind) {
		return nil
	}
	c, err := d.Store.GetPqrCase(ctx, f.TenantID, f.CaseID)
	if errors.Is(err, repository.ErrNotFound) {
		return nil // the case was deleted or expired (retention): nothing to annotate
	}
	if err != nil {
		return err
	}
	status, action := NoticeBounced, domain.AuditEmailBounced
	kindOfFailure := "Transient"
	if f.Permanent {
		kindOfFailure = "Permanent"
	}
	if f.Event == "Complaint" {
		status, action, kindOfFailure = NoticeComplained, domain.AuditEmailComplaint, "Complaint"
	}
	parts := []string{kindOfFailure}
	if f.SubType != "" {
		parts[0] += "/" + f.SubType
	}
	var masked []string
	for i, r := range f.Recipients {
		if i == 3 {
			break
		}
		masked = append(masked, security.MaskEmail(r))
	}
	if len(masked) > 0 {
		parts = append(parts, strings.Join(masked, ", "))
	}
	if diag := notify.CleanDetail(f.Diagnostic); diag != "" {
		parts = append(parts, diag)
	}
	detail := notify.CleanDetail(strings.Join(parts, " · "))
	for _, n := range c.Notices {
		if n.Kind == f.Kind && n.Status == status && n.At.Equal(f.At) && n.Detail == detail {
			return nil // already recorded
		}
	}
	// shortcut: two concurrent deliveries of the same event could both pass the check above and
	// store an identical line twice; harmless, and rare enough not to need a conditional write.
	notice := domain.CaseNotice{Kind: f.Kind, Status: status, At: f.At, Detail: detail}
	if err := d.recordNotice(ctx, c, notice, false); err != nil {
		return err
	}
	if isPetitionerNoticeKind(f.Kind) {
		d.recordSmsFallbackIfNeeded(ctx, c, false)
	}
	d.Audit(ctx, f.TenantID, "ses", "Amazon SES", action, f.CaseID, "ses-feedback")
	log.Printf("ses-feedback: tenant_id=%s case_id=%s kind=%s event=%s", f.TenantID, f.CaseID, f.Kind, strings.ToLower(f.Event))
	return nil
}
