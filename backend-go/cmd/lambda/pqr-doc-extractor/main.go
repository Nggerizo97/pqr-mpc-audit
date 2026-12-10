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
)

func main() {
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
	ocr := &ai.BedrockDocumentReader{Client: bedrockruntime.NewFromConfig(cfg), ModelID: bootstrap.Env("OCR_MODEL_ID", "amazon.nova-lite-v1:0")}
	p := &ingest.Pipeline{
		Objects:   blob.S3{Client: s3.NewFromConfig(cfg), Bucket: bucket},
		Extractor: ingest.NewExtractor(ocr),
		Forwarder: ingest.LambdaForwarder{Client: awslambda.NewFromConfig(cfg), FunctionName: fn, Secret: secret},
	}
	lambda.Start(func(ctx context.Context, raw json.RawMessage) error {
		outs, err := p.Handle(ctx, raw)
		for _, o := range outs {
			log.Printf("doc-extractor: upload=%s tenant=%s status=%s reason=%s format=%s case=%s", o.UploadID, o.TenantID, o.Status, o.Reason, o.Format, o.CaseID)
		}
		return err // non-nil only for transient failures → async retry
	})
}
