package notify

import (
	"errors"
	"strings"
	"testing"

	"github.com/aws/smithy-go"
)

func TestDescribeMasksRecipients(t *testing.T) {
	err := &smithy.GenericAPIError{Code: "MessageRejected", Message: "Illegal address: carlos.mora97@empresa.co"}
	got := Describe(err)
	if strings.Contains(got, "carlos.mora97@empresa.co") || !strings.Contains(got, "c***7@e******.co") {
		t.Fatalf("recipient not masked: %q", got)
	}
	if got := Describe(errors.New("dial tcp: lookup for juan@example.co, cel 3001234567")); strings.Contains(got, "juan@example.co") || strings.Contains(got, "3001234567") {
		t.Fatalf("not masked: %q", got)
	}
}
