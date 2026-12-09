// Package bootstrap builds service dependencies from environment variables for
// both the local multiplexer and the Lambda entrypoints.
package bootstrap

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/lambda/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/ai"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/blob"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/notify"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/repository"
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

// Build wires service.Deps according to the environment:
//
//	USE_LOCAL_MOCKS=true  → MemoryStore + MockAnalyzer + OutboxMailer + local blob (no AWS calls at all)
//	otherwise             → DynamoDB + Bedrock (+Guardrail) + SES (or outbox if MAIL_MODE=outbox) + S3
func Build(ctx context.Context, o Options) (*service.Deps, error) {
	mocks := Bool("USE_LOCAL_MOCKS", o.Local)
	d := &service.Deps{Config: service.Config{
		DefaultMcpURL:        Env("MCP_DEMO_URL", "http://localhost:8080/v1/mcp/demo"),
		McpSharedToken:       os.Getenv("MCP_SHARED_TOKEN"),
		AllowLocalNetwork:    o.Local && Bool("ALLOW_LOCAL_MCP", true),
		BillingWebhookSecret: os.Getenv("BILLING_WEBHOOK_SECRET"),
		KeyEnv:               Env("API_KEY_ENV", "test"),
	}}
	if mocks {
		st, err := repository.NewMemoryStore(filepath.Join(o.DataDir, "db.json"))
		if err != nil {
			return nil, err
		}
		d.Store = st
		d.Analyzer = ai.MockAnalyzer{}
		d.Mailer = &notify.OutboxMailer{Path: filepath.Join(o.DataDir, "outbox.jsonl")}
		d.Blob = blob.Local{Root: filepath.Join(o.DataDir, "blobs")}
		log.Printf("bootstrap: USE_LOCAL_MOCKS=true (memory store, deterministic AI, outbox mail) data=%s", o.DataDir)
		return d, nil
	}

	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return nil, fmt.Errorf("aws config: %w", err)
	}
	tables := repository.DynamoTablesFromEnv()
	if tables.Tenant == "" {
		return nil, fmt.Errorf("TENANT_TABLE and the other *_TABLE variables are required when USE_LOCAL_MOCKS=false")
	}
	d.Store = repository.NewDynamoStore(dynamodb.NewFromConfig(cfg), tables)
	d.Analyzer = &ai.BedrockAnalyzer{
		Client:           bedrockruntime.NewFromConfig(cfg),
		ModelID:          Env("BEDROCK_MODEL_ID", "amazon.nova-lite-v1:0"),
		GuardrailID:      os.Getenv("BEDROCK_GUARDRAIL_ID"),
		GuardrailVersion: Env("BEDROCK_GUARDRAIL_VERSION", "DRAFT"),
	}
	if Env("MAIL_MODE", "ses") == "outbox" || os.Getenv("SES_FROM_EMAIL") == "" {
		d.Mailer = &notify.OutboxMailer{} // logs to CloudWatch
	} else {
		d.Mailer = &notify.SESMailer{Client: sesv2.NewFromConfig(cfg), From: os.Getenv("SES_FROM_EMAIL")}
	}
	if b := os.Getenv("STORAGE_BUCKET_NAME"); b != "" {
		d.Blob = blob.S3{Client: s3.NewFromConfig(cfg), Bucket: b}
	} else {
		d.Blob = blob.Local{Root: filepath.Join(os.TempDir(), "pqr-blobs")}
	}
	if fn := os.Getenv("WORKER_FUNCTION_NAME"); fn != "" {
		d.Dispatcher = LambdaDispatcher{Client: lambda.NewFromConfig(cfg), FunctionName: fn}
	}
	return d, nil
}

// WorkerEvent is the async payload sent to pqr-mcp-agent-worker.
type WorkerEvent struct {
	TenantID string `json:"tenantId"`
	CaseID   string `json:"caseId"`
}

// LambdaDispatcher invokes the worker Lambda asynchronously (InvocationType=Event).
type LambdaDispatcher struct {
	Client       *lambda.Client
	FunctionName string
}

func (l LambdaDispatcher) Dispatch(ctx context.Context, tenantID, caseID string) error {
	b, _ := json.Marshal(WorkerEvent{TenantID: tenantID, CaseID: caseID})
	_, err := l.Client.Invoke(ctx, &lambda.InvokeInput{
		FunctionName: aws.String(l.FunctionName), InvocationType: types.InvocationTypeEvent, Payload: b,
	})
	return err
}
