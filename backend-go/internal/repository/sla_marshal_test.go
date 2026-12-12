package repository

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
)

// DynamoDB rejects empty sets, and the alerter's claim (ADD + contains) needs a
// string set: full-item writes must omit an empty one and keep a filled one as SS.
func TestSlaAlertsSentIsAStringSet(t *testing.T) {
	for _, empty := range [][]string{nil, {}} {
		c := domain.PqrCase{ID: "c", SlaAlertsSent: empty}
		c.SyncRoutingJSON() // what every DynamoStore case write does first
		item, err := attributevalue.MarshalMap(c)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := item["slaAlertsSent"]; ok {
			t.Fatalf("empty slaAlertsSent must be omitted, got %#v", item["slaAlertsSent"])
		}
	}
	item, _ := attributevalue.MarshalMap(domain.PqrCase{ID: "c", SlaAlertsSent: []string{"WARNING_3D"}})
	if ss, ok := item["slaAlertsSent"].(*types.AttributeValueMemberSS); !ok || len(ss.Value) != 1 {
		t.Fatalf("slaAlertsSent must be a string set, got %#v", item["slaAlertsSent"])
	}
	var back domain.SlaCandidate
	if err := attributevalue.UnmarshalMap(item, &back); err != nil || len(back.SlaAlertsSent) != 1 {
		t.Fatalf("round trip: %v %v", err, back.SlaAlertsSent)
	}
}
