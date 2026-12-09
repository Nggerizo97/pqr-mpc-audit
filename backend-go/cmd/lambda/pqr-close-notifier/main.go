// Lambda pqr-close-notifier: resolver for the authenticated AppSync mutation
// approveAndClosePqr(caseId, finalResponse). The tenant is the caller's
// Cognito sub, never an argument.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"

	"github.com/aws/aws-lambda-go/lambda"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/bootstrap"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/lambdaadapter"
)

func main() {
	d, err := bootstrap.Build(context.Background(), bootstrap.Options{})
	if err != nil {
		log.Fatal(err)
	}
	lambda.Start(func(ctx context.Context, ev lambdaadapter.AppSyncEvent) (any, error) {
		if ev.Identity.Sub == "" {
			return nil, lambdaadapter.ErrNoIdentity
		}
		var args struct {
			CaseID        string `json:"caseId"`
			FinalResponse string `json:"finalResponse"`
		}
		if err := json.Unmarshal(ev.Arguments, &args); err != nil {
			return nil, err
		}
		res, aerr := d.ApproveAndClose(ctx, ev.Identity.Sub, args.CaseID, args.FinalResponse, ev.Email())
		if aerr != nil {
			return nil, errors.New(aerr.Error())
		}
		b, _ := json.Marshal(res)
		return string(b), nil // AWSJSON
	})
}
