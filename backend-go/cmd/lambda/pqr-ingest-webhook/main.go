// Lambda pqr-ingest-webhook: POST /v1/pqr/ingest behind a Function URL.
package main

import (
	"context"
	"log"
	"net/http"
	"strings"

	"github.com/aws/aws-lambda-go/lambda"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/bootstrap"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/httpapi"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/lambdaadapter"
)

func main() {
	d, x, err := bootstrap.Build(context.Background(), bootstrap.Options{})
	if err != nil {
		log.Fatal(err)
	}
	mux := http.NewServeMux()
	httpapi.RegisterIngest(mux, d)
	if x.InternalSecret != "" { // documents normalized by pqr-doc-extractor
		httpapi.RegisterInternalIngest(mux, d, x.InternalSecret)
	}
	origins := strings.Split(bootstrap.Env("ALLOWED_ORIGINS", ""), ",")
	lambda.Start(lambdaadapter.Handle(httpapi.CORS(origins, mux)))
}
