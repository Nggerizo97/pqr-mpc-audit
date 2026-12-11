// Lambda billing-webhook-sim: HMAC-signed payment gateway webhook (Function URL).
// The authenticated checkout simulator lives in console-api.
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
	d, _, err := bootstrap.Build(context.Background(), bootstrap.Options{})
	if err != nil {
		log.Fatal(err)
	}
	mux := http.NewServeMux()
	httpapi.RegisterBillingWebhook(mux, d)
	lambda.Start(lambdaadapter.Handle(httpapi.Logging(httpapi.SecurityHeaders(mux))))
}
