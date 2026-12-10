// Lambda console-api: the authenticated tenant console (Cognito ID tokens),
// sign-up, sandbox, approvals, team, settings, audit and playground proxy.
// All responses carry masked PII only.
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
	if x.Cognito == nil || x.Auth == nil {
		log.Fatal("USER_POOL_ID and USER_POOL_CLIENT_ID are required")
	}
	mux := http.NewServeMux()
	issuer := httpapi.CognitoIssuer{Identity: *x.Cognito, SandboxPassword: d.Config.SandboxPassword}
	httpapi.RegisterAuth(mux, d, x.Auth, issuer)
	httpapi.RegisterConsole(mux, d, x.Auth)
	httpapi.RegisterPublic(mux, d)
	httpapi.RegisterLifecycle(mux, d, x.Auth)
	httpapi.RegisterApprove(mux, d, x.Auth)
	httpapi.RegisterBilling(mux, d, x.Auth)
	if x.Objects != nil && x.Presigner != nil {
		httpapi.RegisterUploads(mux, d, x.Auth, httpapi.UploadDeps{Objects: x.Objects, Presigner: x.Presigner})
	}
	// CORS is handled by the Function URL (amplify/backend.ts, ALLOWED_ORIGINS).
	lambda.Start(lambdaadapter.Handle(httpapi.Logging(httpapi.SecurityHeaders(httpapi.TenantStatusGuard(d, x.Auth, mux)))))
}
