package ingest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/lambda/types"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
)

func signedHeaders(secret, tenantID, uploadID string, format Format, body []byte) map[string]string {
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	return map[string]string{
		"Content-Type": "application/json", HeaderTenant: tenantID, HeaderUpload: uploadID, HeaderFormat: string(format),
		HeaderTimestamp: ts, HeaderSignature: SignInternal(secret, tenantID, uploadID, string(format), ts, body),
	}
}

func parseResult(status int, body []byte) ForwardResult {
	res := ForwardResult{HTTPStatus: status}
	var b struct {
		CaseID         string `json:"caseId"`
		RadicadoNumber string `json:"radicadoNumber"`
		Status         string `json:"status"`
		Result         *struct {
			CaseID string `json:"caseId"`
			Status string `json:"status"`
		} `json:"result"`
		Error *struct{ Code, Message string } `json:"error"`
	}
	_ = json.Unmarshal(body, &b)
	res.CaseID, res.RadicadoNumber, res.Status = b.CaseID, b.RadicadoNumber, b.Status
	if b.Result != nil && res.CaseID == "" {
		res.CaseID, res.Status = b.Result.CaseID, b.Result.Status
	}
	if b.Error != nil {
		res.ErrorCode, res.ErrorMessage = b.Error.Code, b.Error.Message
	}
	return res
}

// HandlerForwarder calls the pqr-ingest-webhook HTTP handler in-process (local
// server, tests), exercising the same signature verification as in AWS.
type HandlerForwarder struct {
	Handler http.Handler
	Secret  string
}

func (f HandlerForwarder) Forward(ctx context.Context, tenantID, uploadID string, req domain.IngestRequest, format Format) (ForwardResult, error) {
	body, _ := json.Marshal(req)
	r := httptest.NewRequest(http.MethodPost, InternalPath, bytes.NewReader(body)).WithContext(ctx)
	for k, v := range signedHeaders(f.Secret, tenantID, uploadID, format, body) {
		r.Header.Set(k, v)
	}
	r.RemoteAddr = "127.0.0.1:0"
	rec := httptest.NewRecorder()
	f.Handler.ServeHTTP(rec, r)
	return parseResult(rec.Code, rec.Body.Bytes()), nil
}

// LambdaForwarder synchronously invokes the pqr-ingest-webhook function with a
// Function URL-shaped event. IAM (lambda:InvokeFunction) authenticates the
// call and the HMAC headers bind it to the tenant and upload.
type LambdaForwarder struct {
	Client       *lambda.Client
	FunctionName string
	Secret       string
}

func (f LambdaForwarder) Forward(ctx context.Context, tenantID, uploadID string, req domain.IngestRequest, format Format) (ForwardResult, error) {
	body, _ := json.Marshal(req)
	ev := events.LambdaFunctionURLRequest{RawPath: InternalPath, Body: string(body), Headers: signedHeaders(f.Secret, tenantID, uploadID, format, body)}
	ev.RequestContext.HTTP.Method = http.MethodPost
	ev.RequestContext.HTTP.Path = InternalPath
	ev.RequestContext.HTTP.SourceIP = "internal:pqr-doc-extractor"
	payload, _ := json.Marshal(ev)
	out, err := f.Client.Invoke(ctx, &lambda.InvokeInput{
		FunctionName: aws.String(f.FunctionName), InvocationType: types.InvocationTypeRequestResponse, Payload: payload,
	})
	if err != nil {
		return ForwardResult{}, fmt.Errorf("invoke ingest: %w", err)
	}
	if out.FunctionError != nil {
		return ForwardResult{}, fmt.Errorf("ingest function error: %s", aws.ToString(out.FunctionError))
	}
	var resp events.LambdaFunctionURLResponse
	if err := json.Unmarshal(out.Payload, &resp); err != nil {
		return ForwardResult{}, fmt.Errorf("ingest response: %w", err)
	}
	return parseResult(resp.StatusCode, []byte(resp.Body)), nil
}
