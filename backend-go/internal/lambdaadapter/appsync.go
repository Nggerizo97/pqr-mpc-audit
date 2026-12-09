package lambdaadapter

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/aws/aws-lambda-go/events"
)

// AppSyncEvent is the direct Lambda resolver payload for an Amplify Data
// custom mutation authenticated with Cognito user pools.
type AppSyncEvent struct {
	Arguments json.RawMessage `json:"arguments"`
	Identity  struct {
		Sub      string         `json:"sub"`
		Username string         `json:"username"`
		Claims   map[string]any `json:"claims"`
	} `json:"identity"`
	Info struct {
		FieldName string `json:"fieldName"`
	} `json:"info"`
}

// Email returns the caller's email claim (or username).
func (e AppSyncEvent) Email() string {
	if s, ok := e.Identity.Claims["email"].(string); ok && s != "" {
		return s
	}
	return e.Identity.Username
}

// ErrNoIdentity is returned when an AppSync call carries no Cognito identity.
var ErrNoIdentity = errors.New("unauthenticated")

// Mixed routes a raw Lambda payload to the Function URL handler or to an
// AppSync resolver, so one function can serve both entry points.
func Mixed(url func(context.Context, events.LambdaFunctionURLRequest) (events.LambdaFunctionURLResponse, error),
	appsync func(context.Context, AppSyncEvent) (any, error)) func(context.Context, json.RawMessage) (any, error) {
	return func(ctx context.Context, raw json.RawMessage) (any, error) {
		var probe struct {
			RawPath   *string          `json:"rawPath"`
			Arguments *json.RawMessage `json:"arguments"`
		}
		_ = json.Unmarshal(raw, &probe)
		if probe.Arguments != nil && appsync != nil {
			var ev AppSyncEvent
			if err := json.Unmarshal(raw, &ev); err != nil {
				return nil, err
			}
			if ev.Identity.Sub == "" {
				return nil, ErrNoIdentity
			}
			return appsync(ctx, ev)
		}
		var ev events.LambdaFunctionURLRequest
		if err := json.Unmarshal(raw, &ev); err != nil {
			return nil, err
		}
		return url(ctx, ev)
	}
}
