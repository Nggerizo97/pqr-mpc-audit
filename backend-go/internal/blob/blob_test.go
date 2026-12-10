package blob

import "testing"

func TestIsRawAttachment(t *testing.T) {
	for key, want := range map[string]bool{
		"tenants/t1/pqr/c1/documento-1234.pdf": true,
		"tenants/t1/pqr/c1/soporte.pdf":        true,
		"tenants/t1/audit/c1.json":             false,
		"tenants/t1/inbox/u1.upload":           false,
		"tenants/t1/pqr":                       false,
	} {
		if got := IsRawAttachment(key); got != want {
			t.Errorf("%s: %v", key, got)
		}
	}
}
