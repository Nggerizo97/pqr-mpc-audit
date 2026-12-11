// Lambda pqr-doc-extractor: triggered by S3 "Object Created" events (via
// EventBridge) for tenants/{tenantId}/inbox/{uuid}.upload. It detects the
// format by magic bytes, sanitizes and extracts the document, normalizes it to
// a PQR payload and forwards it to pqr-ingest-webhook (signed internal call),
// then tags the object (processed objects are deleted).
//
// Least privilege: no DynamoDB, no KMS, no billing. Only S3 inbox
// Get/PutObjectTagging/Delete, bedrock:InvokeModel (OCR) and lambda:InvokeFunction
// on the ingest function.
package main

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"time"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	awslambda "github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/ssm"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/ai"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/blob"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/bootstrap"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/ingest"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/privacy"
)

func main() {
	privacy.InstallLogRedaction() // CloudWatch never receives emails, IDs, phones or account numbers
	ctx := context.Background()
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		log.Fatal(err)
	}
	if err := bootstrap.ResolveAmplifySecrets(ctx, ssm.NewFromConfig(cfg)); err != nil {
		log.Fatal(err)
	}
	secret, fn, bucket := os.Getenv("INTERNAL_SERVICE_SECRET"), os.Getenv("INGEST_FUNCTION_NAME"), os.Getenv("STORAGE_BUCKET_NAME")
	if secret == "" || fn == "" || bucket == "" {
		log.Fatal("INTERNAL_SERVICE_SECRET, INGEST_FUNCTION_NAME and STORAGE_BUCKET_NAME are required")
	}
	ocr := &ai.BedrockDocumentReader{
		Client:           bedrockruntime.NewFromConfig(cfg),
		ModelID:          bootstrap.Env("OCR_MODEL_ID", "amazon.nova-lite-v1:0"),
		GuardrailID:      os.Getenv("BEDROCK_GUARDRAIL_ID"),
		GuardrailVersion: bootstrap.Env("BEDROCK_GUARDRAIL_VERSION", "DRAFT"),
	}
	p := &ingest.Pipeline{
		Objects:   blob.S3{Client: s3.NewFromConfig(cfg), Bucket: bucket},
		Extractor: ingest.NewExtractor(ocr),
		Forwarder: ingest.LambdaForwarder{Client: awslambda.NewFromConfig(cfg), FunctionName: fn, Secret: secret},
	}
	lambda.Start(func(ctx context.Context, raw json.RawMessage) error {
		start := time.Now()
		outs, err := p.Handle(ctx, raw)
		for _, o := range outs { // metadata only: never extracted text or fields
			log.Printf("doc-extractor: tenant_id=%s upload_id=%s case_id=%s status=%s reason=%s format=%s duration_ms=%d", o.TenantID, o.UploadID, o.CaseID, o.Status, o.Reason, o.Format, time.Since(start).Milliseconds())
		}
		return err // non-nil only for transient failures → async retry
	})
}
