// Package lambdaadapter runs a standard http.Handler behind a Lambda Function URL.
package lambdaadapter

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/aws/aws-lambda-go/events"
)

// Handle converts a Function URL event into an *http.Request, serves it and
// converts the recorded response back.
func Handle(h http.Handler) func(context.Context, events.LambdaFunctionURLRequest) (events.LambdaFunctionURLResponse, error) {
	return func(ctx context.Context, ev events.LambdaFunctionURLRequest) (events.LambdaFunctionURLResponse, error) {
		body := ev.Body
		if ev.IsBase64Encoded {
			b, err := base64.StdEncoding.DecodeString(ev.Body)
			if err != nil {
				return events.LambdaFunctionURLResponse{StatusCode: 400, Body: "bad body encoding"}, nil
			}
			body = string(b)
		}
		url := ev.RawPath
		if ev.RawQueryString != "" {
			url += "?" + ev.RawQueryString
		}
		req, err := http.NewRequestWithContext(ctx, ev.RequestContext.HTTP.Method, url, strings.NewReader(body))
		if err != nil {
			return events.LambdaFunctionURLResponse{StatusCode: 400, Body: "bad request"}, nil
		}
		for k, v := range ev.Headers {
			req.Header.Set(k, v)
		}
		req.RemoteAddr = ev.RequestContext.HTTP.SourceIP
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		headers := map[string]string{}
		for k, v := range rec.Header() {
			headers[k] = strings.Join(v, ",")
		}
		return events.LambdaFunctionURLResponse{StatusCode: rec.Code, Headers: headers, Body: rec.Body.String()}, nil
	}
}
