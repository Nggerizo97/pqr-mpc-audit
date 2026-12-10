package notify

import (
	"errors"
	"strings"
	"testing"

	"github.com/aws/smithy-go"
)

func TestDescribeMasksRecipients(t *testing.T) {
	err := &smithy.GenericAPIError{Code: "MessageRejected", Message: "Illegal address: ni_c_o1997@hotmail.com"}
	got := Describe(err)
	if strings.Contains(got, "ni_c_o1997@hotmail.com") || !strings.Contains(got, "n***7@h******.com") {
		t.Fatalf("recipient not masked: %q", got)
	}
	if got := Describe(errors.New("dial tcp: lookup for juan@example.co, cel 3001234567")); strings.Contains(got, "juan@example.co") || strings.Contains(got, "3001234567") {
		t.Fatalf("not masked: %q", got)
	}
}
