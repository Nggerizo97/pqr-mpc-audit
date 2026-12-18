// Package service holds the business logic shared by the Lambda handlers and
// the local multiplexer: ingest, investigation, close-out, billing and tenant
// provisioning. It depends only on ports (repository, blob, ai, notify, mcp).
package service

import (
	"context"
	"log"
	"net/http"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/ai"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/blob"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/mcp"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/notify"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/repository"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/security"
)

// Dispatcher hands a received case to the investigation worker.
type Dispatcher interface {
	Dispatch(ctx context.Context, tenantID, caseID string) error
	// DispatchObjectionAudit asks the worker to compare a petitioner's objection
	// with the response it disputes and flag unresolved points.
	DispatchObjectionAudit(ctx context.Context, tenantID, caseID string) error
}

// Config holds environment-level settings.
type Config struct {
	// DefaultMcpURL is used when a tenant has not configured its own MCP server.
	DefaultMcpURL string
	// McpSharedToken authenticates calls to the reference MCP server.
	McpSharedToken string
	// AllowLocalNetwork disables SSRF protection (local development only).
	AllowLocalNetwork bool
	// BillingWebhookSecret signs/verifies payment gateway events.
	BillingWebhookSecret string
	// KeyEnv is "test" or "live" (API key prefix).
	KeyEnv string
	// SandboxEnabled exposes the evaluator sandbox sign-in.
	SandboxEnabled bool
	// DemoWorkspaceNITs (digits-only NIT keys) name public demo workspaces whose case
	// emails are recorded but never sent, like the built-in sandbox's.
	DemoWorkspaceNITs []string
	// SandboxPassword is the password of the seeded sandbox users.
	SandboxPassword string
	// PublicIngestURL is the full webhook endpoint customers POST PQRs to. In AWS it is
	// the pqr-ingest-webhook Function URL, a different host from the console API.
	PublicIngestURL string
	// PublicSiteURL is the console web app (https://…, no trailing slash). The
	// public lookup page /consulta and the email feedback links point to it.
	PublicSiteURL string
	// FeedbackTokenSecret signs the petitioner's follow-up tokens (HMAC-SHA256).
	// Empty disables the email feedback links (lookup by PIN keeps working).
	FeedbackTokenSecret []byte
}

// CloseNotifier delivers the close-out emails for an approved case. Locally it
// runs in-process; in AWS it asynchronously invokes pqr-close-notifier, the
// only function allowed to decrypt remitter/specialist PII.
type CloseNotifier interface {
	Notify(ctx context.Context, tenantID, caseID string) (NotificationResult, error)
	// SendNotice emails the petitioner a receipt, clarification request or
	// withdrawal notice (domain.Notice*). Same PII boundary as Notify.
	SendNotice(ctx context.Context, tenantID, caseID, kind string) error
	// RevealContact synchronously decrypts remitterEmail / remitterPhone inside
	// the pqr-close-notifier KMS boundary for audited break-glass recovery.
	RevealContact(ctx context.Context, tenantID, caseID string, adminOverride bool) (RevealedContact, error)
}

// Deps wires the ports.
type Deps struct {
	Store      repository.Store
	Blob       blob.Store
	Analyzer   ai.Analyzer
	Mailer     notify.Mailer
	Dispatcher Dispatcher
	Notifier   CloseNotifier
	// Inbox is the S3 document inbox. The worker deletes a raw upload once its
	// case is classified as a valid PQR, or tags it for quarantine otherwise.
	Inbox InboxObjects
	// Storage deletes everything under tenants/{tenantId}/ when an account is purged.
	Storage  PrefixDeleter
	Identity IdentityProvider
	// Hasher derives HMAC-SHA3-512 API-key digests and email blind indexes.
	Hasher *security.KeyHasher
	// PII encrypts remitter/specialist/user names and emails at rest.
	PII security.Cipher
	// ConfigCipher encrypts tenant integration settings (MCP endpoint URL).
	ConfigCipher security.Cipher
	Config       Config
	Now          func() time.Time
	HTTP         *http.Client
}

// InboxObjects is the part of the S3 inbox the worker needs.
type InboxObjects interface {
	SetTags(ctx context.Context, key string, tags map[string]string) error
	Delete(ctx context.Context, key string) error
}

// PrefixDeleter removes all stored objects under a prefix.
type PrefixDeleter interface {
	DeletePrefix(ctx context.Context, prefix string) (int, error)
}

// InProcessNotifier sends close-out emails synchronously (local server, tests).
type InProcessNotifier struct{ Deps *Deps }

func (n InProcessNotifier) Notify(ctx context.Context, tenantID, caseID string) (NotificationResult, error) {
	return n.Deps.SendCloseNotifications(ctx, tenantID, caseID)
}

func (n InProcessNotifier) SendNotice(ctx context.Context, tenantID, caseID, kind string) error {
	return n.Deps.SendCaseNotice(ctx, tenantID, caseID, kind)
}

func (n InProcessNotifier) RevealContact(ctx context.Context, tenantID, caseID string, adminOverride bool) (RevealedContact, error) {
	return n.Deps.DecryptCaseContact(ctx, tenantID, caseID, adminOverride)
}

func (d *Deps) now() time.Time {
	if d.Now != nil {
		return d.Now().UTC()
	}
	return time.Now().UTC()
}

func (d *Deps) mcpClient(tenantID, endpoint string) *mcp.Client {
	hc := d.HTTP
	if hc == nil {
		hc = security.SafeHTTPClient(10*time.Second, d.Config.AllowLocalNetwork)
	}
	tok := ""
	if endpoint == d.Config.DefaultMcpURL {
		tok = d.Config.McpSharedToken // never send our token to a tenant's own server
	}
	return &mcp.Client{Endpoint: endpoint, Token: tok, TenantID: tenantID, HTTP: hc, MaxConcurrency: 4, CallTimeout: 8 * time.Second}
}

// GoroutineDispatcher runs the worker in-process (local server).
type GoroutineDispatcher struct{ Worker *Worker }

func (g GoroutineDispatcher) Dispatch(_ context.Context, tenantID, caseID string) error {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if err := g.Worker.Process(ctx, tenantID, caseID); err != nil {
			log.Printf("worker: case %s: %v", caseID, err)
		}
	}()
	return nil
}

func (g GoroutineDispatcher) DispatchObjectionAudit(_ context.Context, tenantID, caseID string) error {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if err := g.Worker.AuditObjection(ctx, tenantID, caseID); err != nil {
			log.Printf("worker: objection audit %s: %v", caseID, err)
		}
	}()
	return nil
}

// APIError is an error with an HTTP status, safe to return to clients.
type APIError struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *APIError) Error() string { return e.Code + ": " + e.Message }

func apiErr(status int, code, msg string) *APIError {
	return &APIError{Status: status, Code: code, Message: msg}
}
