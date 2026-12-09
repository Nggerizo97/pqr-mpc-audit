// Lambda billing-webhook-sim: signed payment webhook (Function URL) and the
// authenticated AppSync mutation simulateTopUp(pack).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"github.com/aws/aws-lambda-go/lambda"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/bootstrap"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/httpapi"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/lambdaadapter"
)

func main() {
	d, err := bootstrap.Build(context.Background(), bootstrap.Options{})
	if err != nil {
		log.Fatal(err)
	}
	mux := http.NewServeMux()
	httpapi.RegisterBilling(mux, d, nil) // checkout over HTTP requires a session; in AWS use the AppSync mutation
	lambda.Start(lambdaadapter.Mixed(lambdaadapter.Handle(mux), func(ctx context.Context, ev lambdaadapter.AppSyncEvent) (any, error) {
		var args struct {
			Pack string `json:"pack"`
		}
		if err := json.Unmarshal(ev.Arguments, &args); err != nil {
			return nil, err
		}
		res, aerr := d.SimulateCheckout(ctx, ev.Identity.Sub, args.Pack)
		if aerr != nil {
			return nil, errors.New(aerr.Error())
		}
		b, _ := json.Marshal(res)
		return string(b), nil
	}))
}
