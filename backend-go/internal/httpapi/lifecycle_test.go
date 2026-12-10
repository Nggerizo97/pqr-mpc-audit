package httpapi

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/repository"
)

func TestCancelServiceThenDeleteAccount(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	admin := e.signup("Conjunto Altos del Río", "900.555.123-4", "admin@altos.co")
	tid := mustTenant(t, e, admin)
	other := e.signup("Otra Copropiedad", "800.123.456-7", "admin@otra.co")
	otherTid := mustTenant(t, e, other)
	e.call("POST", "/v1/console/playground/simulate", other, "", multiArea, 202, nil)

	var mint struct {
		RawAPIKey string `json:"rawApiKey"`
	}
	e.call("POST", "/v1/console/apikeys", admin, "", map[string]string{"label": "web"}, 201, &mint)
	var ing struct {
		CaseID string `json:"caseId"`
	}
	withPDF := map[string]any{}
	for k, v := range multiArea {
		withPDF[k] = v
	}
	withPDF["attachments"] = []map[string]string{{"filename": "soporte.pdf", "contentType": "application/pdf",
		"contentBase64": base64.StdEncoding.EncodeToString([]byte("%PDF-1.4\n1 0 obj << /Type /Catalog >> endobj\n%%EOF"))}}
	e.call("POST", "/v1/pqr/ingest", "", mint.RawAPIKey, withPDF, 202, &ing)
	e.upload(admin, docxType, sampleDocx(t)) // stores files under tenants/{tid}/
	var me struct{ Areas []struct{ ID string } }
	e.call("GET", "/v1/console/me", admin, "", nil, 200, &me)
	e.call("POST", "/v1/console/team", admin, "", map[string]string{"fullName": "Pedro Pérez", "email": "pedro@altos.co",
		"areaId": me.Areas[0].ID, "role": "SPECIALIST", "temporaryPassword": "Temp-Passw0rd"}, 201, nil)
	var spec struct{ Token string }
	e.call("POST", "/v1/auth/login", "", "", map[string]string{"email": "pedro@altos.co", "password": "Temp-Passw0rd"}, 200, &spec)

	// ADMIN only.
	e.call("POST", "/v1/console/billing/cancel", spec.Token, "", map[string]string{}, 403, nil)
	e.call("DELETE", "/v1/console/account", spec.Token, "", map[string]string{"confirm": "DELETE"}, 403, nil)

	// ---- Cancel: keys revoked, ingestion stops, history stays readable.
	var c struct {
		Tenant struct {
			AccountStatus    string
			AutoTopUpEnabled bool
		} `json:"tenant"`
		APIKeysRevoked int `json:"apiKeysRevoked"`
	}
	e.call("POST", "/v1/console/billing/cancel", admin, "", map[string]string{}, 200, &c)
	if c.Tenant.AccountStatus != "CANCELED" || c.Tenant.AutoTopUpEnabled || c.APIKeysRevoked != 1 {
		t.Fatalf("cancel: %+v", c)
	}
	e.call("POST", "/v1/pqr/ingest", "", mint.RawAPIKey, multiArea, 401, nil)
	e.call("POST", "/v1/console/playground/simulate", admin, "", multiArea, 403, nil)
	e.call("POST", "/v1/console/apikeys", admin, "", map[string]string{"label": "again"}, 403, nil)
	e.call("POST", "/v1/pqr/upload-url", admin, "", map[string]any{"contentType": docxType, "contentLength": 10}, 403, nil)
	e.call("POST", "/v1/pqr/"+ing.CaseID+"/approve", admin, "", map[string]string{"finalResponse": ""}, 403, nil)
	e.call("POST", "/v1/billing/checkout", admin, "", map[string]string{"pack": "starter"}, 403, nil)
	e.call("GET", "/v1/console/pqr/"+ing.CaseID, admin, "", nil, 200, nil)
	e.call("GET", "/v1/console/ledger", admin, "", nil, 200, nil)
	var al struct{ Items []struct{ Action string } }
	e.call("GET", "/v1/console/audit", admin, "", nil, 200, &al)
	if al.Items[0].Action != "SERVICE_CANCELED" {
		t.Fatalf("audit: %+v", al.Items[0])
	}

	// ---- Delete: explicit confirmation, then a full purge.
	e.call("DELETE", "/v1/console/account", admin, "", map[string]string{"confirm": "800.123.456-7"}, 400, nil)
	e.call("DELETE", "/v1/console/account", admin, "", map[string]string{"confirm": "yes"}, 400, nil)
	var del struct {
		Deleted bool
		Report  domain.PurgeReport
	}
	e.call("DELETE", "/v1/console/account", admin, "", map[string]string{"confirm": "900555123-4"}, 200, &del)
	r := del.Report
	if !del.Deleted || r.Cases != 2 || r.Users != 2 || r.ApiKeys != 1 || r.Areas != 3 || r.StorageObjects == 0 || r.LedgerAnonymized == 0 || r.AuditAnonymized == 0 {
		t.Fatalf("report: %+v", r)
	}
	e.call("GET", "/v1/console/me", admin, "", nil, 401, nil)
	e.call("GET", "/v1/console/pqr", spec.Token, "", nil, 401, nil)
	e.call("POST", "/v1/auth/login", "", "", map[string]string{"email": "admin@altos.co", "password": "Str0ng-Passw0rd"}, 401, nil)
	if _, err := e.store.GetTenant(ctx, tid); err != repository.ErrNotFound {
		t.Fatal("tenant record must be deleted")
	}
	if _, err := os.Stat(filepath.Join(e.objects.Root, "tenants", tid)); !os.IsNotExist(err) {
		t.Fatal("tenant files must be deleted")
	}
	if l, _ := e.store.ListLedger(ctx, tid); len(l) != 0 {
		t.Fatal("ledger must no longer reference the tenant")
	}
	anon := e.deps.Hasher.AnonRef(tid)
	l, _ := e.store.ListLedger(ctx, anon)
	sum := 0
	for _, x := range l {
		if x.PqrCaseID != "" || x.ReferenceCode != repository.AnonymizedRef {
			t.Fatalf("ledger entry not anonymized: %+v", x)
		}
		sum += x.CreditsDelta
	}
	if sum != 3 { // +5 trial, -1 webhook, -1 document
		t.Fatalf("financial totals must be preserved, got %d", sum)
	}
	audit, _ := e.store.ListAudit(ctx, anon, 0)
	if audit[0].Action != domain.AuditAccountDeleted || audit[0].ActorMaskedEmail != "" {
		t.Fatalf("anonymized ACCOUNT_DELETED missing: %+v", audit[0])
	}
	for _, a := range audit {
		if a.ActorMaskedEmail != "" || (a.IPOrSource != repository.AnonymizedRef && a.IPOrSource != "account-deletion") {
			t.Fatalf("audit entry kept identifiers: %+v", a)
		}
	}

	// The NIT can register again; the other tenant is untouched.
	e.signup("Conjunto Altos del Río (nuevo)", "900.555.123-4", "nuevo@altos.co")
	var cases struct{ Items []any }
	e.call("GET", "/v1/console/pqr", other, "", nil, 200, &cases)
	if len(cases.Items) != 1 {
		t.Fatal("other tenant's data affected")
	}
	if _, err := e.store.GetTenant(ctx, otherTid); err != nil {
		t.Fatal(err)
	}
}
