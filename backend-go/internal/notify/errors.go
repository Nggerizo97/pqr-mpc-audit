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
		msg = ae.ErrorCode() + ": " + ae.ErrorMessage()
	}
	return CleanDetail(msg)
}

// SES rejects unverified identities: the sender always, and every recipient
// while the account is in the SES sandbox.
const sesNotVerified = "Amazon SES rejected it: an address is not verified. While the SES account is in sandbox mode it only " +
	"delivers to verified recipients: request production access (SES console > Account dashboard) or verify this " +
	"recipient for testing, check that the sender is verified, then resend."

// CleanDetail makes a delivery error safe to store and show: SES messages quote
// the addresses involved, so they become guidance, and anything else is masked.
// The console also applies it to details stored before this rule existed.
func CleanDetail(msg string) string {
	switch {
	case msg == "":
		return ""
	case strings.Contains(msg, "MessageRejected") && strings.Contains(msg, "not verified"):
		return sesNotVerified
	case strings.Contains(msg, "AccountSuspendedException") || strings.Contains(msg, "SendingPausedException"):
		return "Amazon SES sending is paused for this account. Check the SES console, then resend."
	}
	msg = privacy.RedactLog(msg)
	if r := []rune(msg); len(r) > 300 {
		msg = string(r[:300])
	}
	return msg
}
