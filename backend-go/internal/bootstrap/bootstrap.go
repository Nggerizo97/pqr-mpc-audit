// Package bootstrap builds service dependencies from environment variables for
// both the local multiplexer and the Lambda entrypoints.
package bootstrap

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	cip "github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/kms"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/lambda/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"golang.org/x/crypto/sha3"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/ai"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/auth"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/blob"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/ingest"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/notify"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/repository"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/security"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/service"
)

// Env returns the variable or a default.
func Env(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

// Bool parses a boolean env var.
func Bool(k string, def bool) bool {
	switch strings.ToLower(os.Getenv(k)) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	return def
}

// Options selects adapters.
type Options struct {
	Local   bool // running the local multiplexer
	DataDir string
}

func deriveKey(master []byte, label string) []byte {
	h := sha3.New256()
	h.Write([]byte("pqr/v1/" + label + "|"))
	h.Write(master)
	return h.Sum(nil)
}

// Build wires service.Deps according to the environment:
//
//	USE_LOCAL_MOCKS=true  → MemoryStore + MockAnalyzer + OutboxMailer + local blob + AES-GCM + local identity
//	otherwise             → DynamoDB + Bedrock (+Guardrail) + SES + S3 + KMS envelope + Cognito
func Build(ctx context.Context, o Options) (*service.Deps, *Extras, error) {
	mocks := Bool("USE_LOCAL_MOCKS", o.Local)
	d := &service.Deps{Config: service.Config{
		DefaultMcpURL:     Env("MCP_DEMO_URL", "http://localhost:8080/v1/mcp/demo"),
		McpSharedToken:    os.Getenv("MCP_SHARED_TOKEN"),
		AllowLocalNetwork: o.Local && Bool("ALLOW_LOCAL_MCP", true),
		KeyEnv:            Env("API_KEY_ENV", "test"),
		SandboxEnabled:    Bool("SANDBOX_ENABLED", o.Local),
		PublicIngestURL:   os.Getenv("PUBLIC_INGEST_URL"),
		PublicSiteURL:     strings.TrimRight(strings.TrimSpace(os.Getenv("PUBLIC_SITE_URL")), "/"),
		DemoWorkspaceNITs: demoNITs(os.Getenv("DEMO_WORKSPACE_NITS")),
	}}
	x := &Extras{}

	if mocks {
		pepper := LocalSecret(o.DataDir, "API_KEY_HMAC_PEPPER", func() string { return security.RandomHex(32) })
		piiKey := security.DecodeSecret(LocalSecret(o.DataDir, "PII_ENCRYPTION_KEY", func() string { return security.RandomHex(32) }))
		d.Config.BillingWebhookSecret = LocalSecret(o.DataDir, "BILLING_WEBHOOK_SECRET", func() string { return security.RandomHex(24) })
		d.Config.SandboxPassword = LocalSecret(o.DataDir, "SANDBOX_PASSWORD", func() string { return "Sbx-" + security.RandomHex(10) })
		sessionSecret := security.DecodeSecret(LocalSecret(o.DataDir, "SESSION_SIGNING_SECRET", func() string { return security.RandomHex(32) }))
		if err := wireCrypto(d, []byte(pepper), piiKey, nil); err != nil {
			return nil, nil, err
		}
		st, err := repository.NewMemoryStore(filepath.Join(o.DataDir, "db.json"))
		if err != nil {
			return nil, nil, err
		}
		d.Store = service.WithRetention(st, retentionDays())
		d.Analyzer = ai.MockAnalyzer{}
		d.Mailer = &notify.OutboxMailer{Path: filepath.Join(o.DataDir, "outbox.jsonl")}
		d.Blob = blob.Local{Root: filepath.Join(o.DataDir, "blobs")}
		d.Identity = service.LocalIdentity{}
		d.Notifier = service.InProcessNotifier{Deps: d}
		x.SessionTokens = &auth.SessionTokens{Secret: sessionSecret, TTL: 8 * time.Hour, Lookup: d.Store.GetUser}
		x.Auth = x.SessionTokens
		x.Objects = blob.Local{Root: filepath.Join(o.DataDir, "blobs")}
		d.Inbox = x.Objects
		d.Storage = blob.Local{Root: filepath.Join(o.DataDir, "blobs")}
		x.InternalSecret = LocalSecret(o.DataDir, "INTERNAL_SERVICE_SECRET", func() string { return security.RandomHex(32) })
		d.Config.FeedbackTokenSecret = []byte(LocalSecret(o.DataDir, "FEEDBACK_TOKEN_SECRET", func() string { return security.RandomHex(32) }))
		if d.Config.PublicSiteURL == "" {
			d.Config.PublicSiteURL = "http://localhost:3000"
		}
		log.Printf("bootstrap: USE_LOCAL_MOCKS=true (memory store, deterministic AI, outbox mail, AES-256-GCM PII) data=%s", o.DataDir)
		return d, x, nil
	}

	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("aws config: %w", err)
	}
	if err := ResolveAmplifySecrets(ctx, ssm.NewFromConfig(cfg)); err != nil {
		return nil, nil, err
	}
	d.Config.McpSharedToken = os.Getenv("MCP_SHARED_TOKEN")
	d.Config.BillingWebhookSecret = os.Getenv("BILLING_WEBHOOK_SECRET")
	d.Config.SandboxPassword = os.Getenv("SANDBOX_PASSWORD")
	// Signs the petitioner follow-up links. Only console-api and pqr-close-notifier get it;
	// without it the email links are omitted and lookup by PIN still works.
	if v := os.Getenv("FEEDBACK_TOKEN_SECRET"); len(v) >= 32 {
		d.Config.FeedbackTokenSecret = []byte(v)
	} else if v != "" {
		log.Printf("bootstrap: FEEDBACK_TOKEN_SECRET must be at least 32 bytes; disabling feedback links")
	}
	d.Config.SandboxEnabled = d.Config.SandboxEnabled && d.Config.SandboxPassword != ""

	var kmsClient *kms.Client
	if os.Getenv("PII_KMS_KEY_ID") != "" || os.Getenv("CONFIG_KMS_KEY_ID") != "" {
		kmsClient = kms.NewFromConfig(cfg)
	}
	if err := wireCrypto(d, []byte(os.Getenv("API_KEY_HMAC_PEPPER")), security.DecodeSecret(os.Getenv("PII_ENCRYPTION_KEY")), kmsClient); err != nil {
		return nil, nil, err
	}

	tables := repository.DynamoTablesFromEnv()
	if tables.Tenant == "" {
		return nil, nil, fmt.Errorf("TENANT_TABLE and the other *_TABLE variables are required when USE_LOCAL_MOCKS=false")
	}
	d.Store = service.WithRetention(repository.NewDynamoStore(dynamodb.NewFromConfig(cfg), tables), retentionDays())
	d.Analyzer = &ai.BedrockAnalyzer{
		Client:           bedrockruntime.NewFromConfig(cfg),
		ModelID:          Env("BEDROCK_MODEL_ID", "amazon.nova-lite-v1:0"),
		GuardrailID:      os.Getenv("BEDROCK_GUARDRAIL_ID"),
		GuardrailVersion: Env("BEDROCK_GUARDRAIL_VERSION", "DRAFT"),
	}
	if Env("MAIL_MODE", "ses") == "outbox" || os.Getenv("SES_FROM_EMAIL") == "" {
		d.Mailer = &notify.OutboxMailer{} // logs masked recipients to CloudWatch
	} else {
		d.Mailer = &notify.SESMailer{Client: sesv2.NewFromConfig(cfg), From: os.Getenv("SES_FROM_EMAIL"), ConfigurationSet: os.Getenv("SES_CONFIGURATION_SET")}
	}
	x.InternalSecret = os.Getenv("INTERNAL_SERVICE_SECRET")
	if b := os.Getenv("STORAGE_BUCKET_NAME"); b != "" {
		s3c := s3.NewFromConfig(cfg)
		d.Blob = blob.S3{Client: s3c, Bucket: b}
		x.Objects = blob.S3{Client: s3c, Bucket: b}
		x.Presigner = blob.S3Presigner{Client: s3c, Bucket: b}
		d.Inbox = x.Objects
		d.Storage = blob.S3{Client: s3c, Bucket: b}
	} else {
		d.Blob = blob.Local{Root: filepath.Join(os.TempDir(), "pqr-blobs")}
	}
	lc := lambda.NewFromConfig(cfg)
	if fn := os.Getenv("WORKER_FUNCTION_NAME"); fn != "" {
		d.Dispatcher = LambdaDispatcher{Client: lc, FunctionName: fn}
	}
	if fn := os.Getenv("CLOSE_NOTIFIER_FUNCTION_NAME"); fn != "" {
		d.Notifier = LambdaCloseNotifier{Client: lc, FunctionName: fn}
	}
	if pool := os.Getenv("USER_POOL_ID"); pool != "" {
		ci := service.CognitoIdentity{Client: cip.NewFromConfig(cfg), UserPoolID: pool, ClientID: os.Getenv("USER_POOL_CLIENT_ID")}
		d.Identity = ci
		x.Cognito = &ci
		x.Auth = &auth.CognitoVerifier{Region: cfg.Region, UserPoolID: pool, ClientID: ci.ClientID, Lookup: d.Store.GetUser,
			HTTP: &http.Client{Timeout: 5 * time.Second}}
	}
	return d, x, nil
}

// Extras are the console-auth and document-inbox pieces that only some entrypoints need.
type Extras struct {
	Auth          auth.Authenticator
	SessionTokens *auth.SessionTokens
	Cognito       *service.CognitoIdentity
	// Objects is the S3 inbox (local disk in mock mode).
	Objects ingest.ObjectStore
	// Presigner issues inbox upload URLs (set by the local server in mock mode).
	Presigner blob.Presigner
	// InternalSecret authenticates pqr-doc-extractor → pqr-ingest-webhook calls.
	InternalSecret string
}

// wireCrypto sets the API-key hasher and the PII / config ciphers. With KMS
// key ids, each value gets its own KMS data key (envelope encryption); the
// PII key and the config key are separate so IAM can allow kms:Decrypt on the
// PII key to pqr-close-notifier only.
func wireCrypto(d *service.Deps, pepper, aesKey []byte, kmsClient *kms.Client) error {
	h, err := security.NewKeyHasher(pepper)
	if err != nil {
		return err
	}
	d.Hasher = h
	if kmsClient != nil {
		d.PII = &security.KMSEnvelopeCipher{Client: kmsClient, KeyID: os.Getenv("PII_KMS_KEY_ID")}
		d.ConfigCipher = &security.KMSEnvelopeCipher{Client: kmsClient, KeyID: Env("CONFIG_KMS_KEY_ID", os.Getenv("PII_KMS_KEY_ID"))}
		return nil
	}
	if len(aesKey) != 32 {
		return fmt.Errorf("PII_ENCRYPTION_KEY must be 32 bytes (64 hex chars); got %d bytes", len(aesKey))
	}
	pii, err := security.NewAESGCMCipher(deriveKey(aesKey, "pii"))
	if err != nil {
		return err
	}
	cfgC, err := security.NewAESGCMCipher(deriveKey(aesKey, "config"))
	if err != nil {
		return err
	}
	d.PII, d.ConfigCipher = pii, cfgC
	return nil
}

// WorkerEvent is the async payload sent to pqr-mcp-agent-worker.
type WorkerEvent struct {
	TenantID string `json:"tenantId"`
	CaseID   string `json:"caseId"`
	// Kind selects a petitioner notice for pqr-close-notifier (domain.Notice*) or
	// WorkerRevealContact for synchronous break-glass contact decryption;
	// empty means the response emails of an approved case. For the worker,
	// WorkerObjectionAudit asks for the objection review instead of classification.
	Kind          string `json:"kind,omitempty"`
	AdminOverride bool   `json:"adminOverride,omitempty"`
}

// WorkerObjectionAudit is the WorkerEvent.Kind for the objection review.
const WorkerObjectionAudit = "OBJECTION_AUDIT"

// WorkerRevealContact is the synchronous WorkerEvent.Kind for break-glass contact decryption.
const WorkerRevealContact = "REVEAL_CONTACT"

// LambdaDispatcher invokes the worker Lambda asynchronously (InvocationType=Event).
type LambdaDispatcher struct {
	Client       *lambda.Client
	FunctionName string
}

func (l LambdaDispatcher) Dispatch(ctx context.Context, tenantID, caseID string) error {
	return invokeAsync(ctx, l.Client, l.FunctionName, WorkerEvent{TenantID: tenantID, CaseID: caseID})
}

func (l LambdaDispatcher) DispatchObjectionAudit(ctx context.Context, tenantID, caseID string) error {
	return invokeAsync(ctx, l.Client, l.FunctionName, WorkerEvent{TenantID: tenantID, CaseID: caseID, Kind: WorkerObjectionAudit})
}

// LambdaCloseNotifier asynchronously invokes pqr-close-notifier, which alone
// may decrypt PII to send the emails.
type LambdaCloseNotifier struct {
	Client       *lambda.Client
	FunctionName string
}

func (l LambdaCloseNotifier) Notify(ctx context.Context, tenantID, caseID string) (service.NotificationResult, error) {
	err := invokeAsync(ctx, l.Client, l.FunctionName, WorkerEvent{TenantID: tenantID, CaseID: caseID})
	return service.NotificationResult{Status: "QUEUED"}, err
}

func (l LambdaCloseNotifier) SendNotice(ctx context.Context, tenantID, caseID, kind string) error {
	return invokeAsync(ctx, l.Client, l.FunctionName, WorkerEvent{TenantID: tenantID, CaseID: caseID, Kind: kind})
}

func (l LambdaCloseNotifier) RevealContact(ctx context.Context, tenantID, caseID string, adminOverride bool) (service.RevealedContact, error) {
	b, _ := json.Marshal(WorkerEvent{TenantID: tenantID, CaseID: caseID, Kind: WorkerRevealContact, AdminOverride: adminOverride})
	out, err := l.Client.Invoke(ctx, &lambda.InvokeInput{
		FunctionName:   aws.String(l.FunctionName),
		InvocationType: types.InvocationTypeRequestResponse,
		Payload:        b,
	})
	if err != nil {
		return service.RevealedContact{}, err
	}
	if out.FunctionError != nil {
		return service.RevealedContact{}, fmt.Errorf("close-notifier error: %s", *out.FunctionError)
	}
	var res service.RevealedContact
	if err := json.Unmarshal(out.Payload, &res); err != nil {
		return service.RevealedContact{}, err
	}
	return res, nil
}

func invokeAsync(ctx context.Context, c *lambda.Client, fn string, payload any) error {
	b, _ := json.Marshal(payload)
	_, err := c.Invoke(ctx, &lambda.InvokeInput{FunctionName: aws.String(fn), InvocationType: types.InvocationTypeEvent, Payload: b})
	return err
}

// demoNITs parses DEMO_WORKSPACE_NITS ("900.123.456-7, 901...") into digits-only NIT keys.
func demoNITs(v string) []string {
	var out []string
	for _, part := range strings.Split(v, ",") {
		if k := repository.NitKey(part); k != "" {
			out = append(out, k)
		}
	}
	return out
}

// retentionDays reads CASE_RETENTION_DAYS (default 180; 0 keeps terminal cases forever).
func retentionDays() int {
	v := strings.TrimSpace(os.Getenv("CASE_RETENTION_DAYS"))
	if v == "" {
		return service.DefaultCaseRetentionDays
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		log.Printf("bootstrap: invalid CASE_RETENTION_DAYS %q, using %d", v, service.DefaultCaseRetentionDays)
		return service.DefaultCaseRetentionDays
	}
	return n
}
