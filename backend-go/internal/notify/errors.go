package notify

import (
	"errors"
	"strings"

	"github.com/aws/smithy-go"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/privacy"
)

// Retryable reports whether sending again later could succeed. SES request
// errors (unverified sender, rejected message, paused account) are permanent:
// retrying them only repeats the failure, so callers record them once.
func Retryable(err error) bool {
	var ae smithy.APIError
	if errors.As(err, &ae) {
		switch ae.ErrorCode() {
		case "TooManyRequestsException", "LimitExceededException", "ThrottlingException", "InternalFailure", "ServiceUnavailable":
			return true
		}
		return false
	}
	return true // network and timeout errors
}

// Describe turns a delivery error into a short message for the console.
func Describe(err error) string {
	msg := err.Error()
	var ae smithy.APIError
	if errors.As(err, &ae) {
		msg = ae.ErrorMessage()
		switch {
		case ae.ErrorCode() == "MessageRejected" && strings.Contains(msg, "not verified"):
			return "Amazon SES rejected it: the sender address is not verified in SES. Verify it, then resend."
		case ae.ErrorCode() == "AccountSuspendedException" || ae.ErrorCode() == "SendingPausedException":
			return "Amazon SES sending is paused for this account. Check the SES console, then resend."
		}
		msg = ae.ErrorCode() + ": " + msg
	}
	// Stored on the case and shown in the console: SES messages can quote the
	// recipient, so addresses are masked and other identifiers removed.
	msg = privacy.RedactLog(msg)
	if r := []rune(msg); len(r) > 300 {
		msg = string(r[:300])
	}
	return msg
}
