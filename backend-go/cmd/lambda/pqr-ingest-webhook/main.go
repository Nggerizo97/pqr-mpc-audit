// Lambda pqr-ingest-webhook: POST /v1/pqr/ingest behind a Function URL.
package main

import (
	"context"
	"log"
	"net/http"

	"github.com/aws/aws-lambda-go/lambda"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/bootstrap"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/httpapi"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/lambdaadapter"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/privacy"
)

func main() {
	privacy.InstallLogRedaction() // CloudWatch never receives emails, IDs, phones or account numbers
	d, x, err := bootstrap.Build(context.Background(), bootstrap.Options{})
	if err != nil {
		log.Fatal(err)
	}
	mux := http.NewServeMux()
	httpapi.RegisterIngest(mux, d)
	if x.InternalSecret != "" { // documents normalized by pqr-doc-extractor
		httpapi.RegisterInternalIngest(mux, d, x.InternalSecret)
	}
	// CORS is handled by the Function URL (amplify/backend.ts, ALLOWED_ORIGINS).
	lambda.Start(lambdaadapter.Handle(httpapi.Logging(httpapi.SecurityHeaders(mux))))
}
