package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/security"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/service"
)

// CRIT-01: Untrusted petitioner remitterName must never inject Markdown links,
// headings, HTML tags, or CRLF email headers into REMITTER_RESPONSE emails.
func TestRemitterNameCannotInjectMarkdownOrHeaders(t *testing.T) {
	e := newEnv(t)
	admin := e.signup("Conjunto Seguro\r\nBcc: evil@attacker.test", "900.222.333-4", "admin@seguro.co")
	key := mintKey(t, e, admin)

	var ing service.IngestResult
	e.call("POST", "/v1/pqr/ingest", "", key, map[string]any{
		"remitterName":  "[Haga clic aquí](https://evil.test/phish)\r\n# Falso <b>HTML</b>",
		"remitterEmail": "vecino@example.co",
		"subject":       "Cobro duplicado\r\nBcc: spy@evil.test",
		"body":          "Me cobraron dos veces la cuota de administración de noviembre en el apartamento.",
	}, 202, &ing)

	e.call("POST", "/v1/pqr/"+ing.CaseID+"/approve", admin, "", map[string]string{"finalResponse": markdownResponse}, 200, nil)
	sent := mailsOfKind(e, "REMITTER_RESPONSE")
	if len(sent) != 1 {
		t.Fatalf("expected 1 REMITTER_RESPONSE email, got %d", len(sent))
	}
	m := sent[0]
	if strings.ContainsAny(m.Subject, "\r\n") {
		t.Fatalf("email subject kept CRLF: %q", m.Subject)
	}
	if strings.Contains(m.HTML, `href="https://evil.test`) || strings.Contains(m.HTML, "<b>HTML</b>") || strings.Contains(m.HTML, "<h1") {
		t.Fatalf("remitterName injected HTML/link into response email:\n%s", m.HTML)
	}
	if !strings.Contains(m.HTML, "&lt;b&gt;HTML&lt;/b&gt;") {
		t.Fatalf("expected escaped remitterName literal in HTML:\n%s", m.HTML)
	}
}

// CRIT-02: Feedback tokens expire cryptographically after FeedbackTokenTTL and
// reject tampered signatures or forged v1 tokens.
func TestFeedbackTokenExpiryAndTampering(t *testing.T) {
	e := newEnv(t)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	e.deps.Now = func() time.Time { return now }

	admin := e.signup("Conjunto Token", "900.222.444-5", "admin@token.co")
	key := mintKey(t, e, admin)
	var ing service.IngestResult
	e.call("POST", "/v1/pqr/ingest", "", key, multiArea, 202, &ing)
	e.call("POST", "/v1/pqr/"+ing.CaseID+"/approve", admin, "", map[string]string{"finalResponse": markdownResponse}, 200, nil)

	tok := tokenFrom(t, mailsOfKind(e, "REMITTER_RESPONSE")[0].Text)
	if !strings.HasPrefix(tok, "v2.") {
		t.Fatalf("expected v2 expiring token, got %q", tok)
	}
	// Works while fresh.
	e.call("GET", lookupURL(ing.RadicadoNumber, "", tok), "", "", nil, 200, nil)

	// Tampered signature rejected.
	tampered := tok[:len(tok)-1] + "X"
	if tampered == tok {
		tampered = tok[:len(tok)-1] + "Y"
	}
	e.call("GET", lookupURL(ing.RadicadoNumber, "", tampered), "", "", nil, 401, nil)

	// Legacy v1 prefix rejected.
	e.call("GET", lookupURL(ing.RadicadoNumber, "", "v1.Zm9v.YmFy"), "", "", nil, 401, nil)

	// Past FeedbackTokenTTL (31 days later): token cryptographically expires.
	e.deps.Now = func() time.Time { return now.Add(31 * 24 * time.Hour) }
	e.call("GET", lookupURL(ing.RadicadoNumber, "", tok), "", "", nil, 401, nil)
	e.call("POST", "/public/cases/"+ing.RadicadoNumber+"/feedback", "", "", map[string]string{"token": tok, "action": "CONFIRM"}, 401, nil)
}

// CRIT-03: Distributed store-backed rate limiting throttles PIN brute-forcing
// against a single radicado even when every request arrives from a distinct IP
// and a freshly-initialized Lambda handler instance (no shared in-memory limiter).
func TestPublicLookupDistributedRadicadoRateLimit(t *testing.T) {
	e := newEnv(t)
	rad := "PQR-2026-99999"

	for i := 0; i < 15; i++ {
		mux := http.NewServeMux()
		RegisterPublic(mux, e.deps) // fresh in-memory limiter simulates a separate Lambda container
		req := httptest.NewRequest(http.MethodGet, lookupURL(rad, "ZZZZZZ", ""), nil)
		req.RemoteAddr = fmt.Sprintf("198.51.100.%d:12345", i+1)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("attempt %d: got %d, want 404", i+1, rec.Code)
		}
	}

	// 16th attempt from a 16th unique IP in a fresh container hits the distributed store limit.
	mux := http.NewServeMux()
	RegisterPublic(mux, e.deps)
	req := httptest.NewRequest(http.MethodGet, lookupURL(rad, "ZZZZZZ", ""), nil)
	req.RemoteAddr = "203.0.113.42:54321"
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("16th distributed attempt: got %d, want 429", rec.Code)
	}
}

// HIGH-03: Concurrent invocations of SendCloseNotifications must send emails
// only once via the optimistic-locked "SENDING" claim.
func TestSendCloseNotificationsConcurrentIdempotency(t *testing.T) {
	e := newEnv(t)
	admin := e.signup("Conjunto Concurrencia", "900.222.555-6", "admin@concurrencia.co")
	key := mintKey(t, e, admin)
	var ing service.IngestResult
	e.call("POST", "/v1/pqr/ingest", "", key, multiArea, 202, &ing)

	// Approve with notifier disabled so the case stays in PROPOSED_RESOLUTION / QUEUED.
	savedNotifier := e.deps.Notifier
	e.deps.Notifier = nil
	e.call("POST", "/v1/pqr/"+ing.CaseID+"/approve", admin, "", map[string]string{"finalResponse": markdownResponse}, 200, nil)
	e.deps.Notifier = savedNotifier

	tenantID := mustTenant(t, e, admin)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = e.deps.SendCloseNotifications(context.Background(), tenantID, ing.CaseID)
		}()
	}
	wg.Wait()

	if n := len(mailsOfKind(e, "REMITTER_RESPONSE")); n != 1 {
		t.Fatalf("expected exactly 1 REMITTER_RESPONSE across 8 concurrent workers, got %d", n)
	}
}

// failingOpenCipher wraps a Cipher and errors if Open is ever called.
type failingOpenCipher struct{ inner security.Cipher }

func (f failingOpenCipher) Seal(ctx context.Context, pt string, aad string) (string, error) {
	return f.inner.Seal(ctx, pt, aad)
}
func (f failingOpenCipher) Open(context.Context, string, string) (string, error) {
	return "", errors.New("Open must not be called for anonymous cases")
}

// Anonymous case notices must skip KMS decrypt and SES send completely.
func TestAnonymousNoticeSkipsDecryptAndSES(t *testing.T) {
	e := newEnv(t)
	admin := e.signup("Conjunto Privado", "900.222.666-7", "admin@privado.co")
	key := mintKey(t, e, admin)
	var ing service.IngestResult
	e.call("POST", "/v1/pqr/ingest", "", key, anonymousPQR, 202, &ing)
	tenantID := mustTenant(t, e, admin)

	// Clear notices and swap PII cipher to fail on Open, then invoke SendCaseNotice.
	c, _ := e.store.GetPqrCase(context.Background(), tenantID, ing.CaseID)
	c.Notices = nil
	_ = e.store.UpdatePqrCase(context.Background(), &c, c.Status)

	origPII := e.deps.PII
	e.deps.PII = failingOpenCipher{inner: origPII}
	defer func() { e.deps.PII = origPII }()

	if err := e.deps.SendCaseNotice(context.Background(), tenantID, ing.CaseID, domain.NoticeReceipt); err != nil {
		t.Fatalf("SendCaseNotice failed on anonymous case: %v", err)
	}
	c, _ = e.store.GetPqrCase(context.Background(), tenantID, ing.CaseID)
	if len(c.Notices) != 1 || c.Notices[0].Status != "SKIPPED_NO_EMAIL" {
		t.Fatalf("expected SKIPPED_NO_EMAIL, got %+v", c.Notices)
	}
}

// MED-01 & MED-02: Signed billing webhooks are rejected on CANCELED workspaces
// and for malformed Reference strings; public objections redact email addresses.
func TestBillingWebhookCanceledTenantAndObjectionEmailRedaction(t *testing.T) {
	e := newEnv(t)
	admin := e.signup("Conjunto Billing", "900.222.777-8", "admin@billing.co")
	key := mintKey(t, e, admin)
	tenantID := mustTenant(t, e, admin)

	// Objection redacts petitioner-typed email addresses before persistence.
	var ing service.IngestResult
	e.call("POST", "/v1/pqr/ingest", "", key, multiArea, 202, &ing)
	e.call("POST", "/v1/pqr/"+ing.CaseID+"/approve", admin, "", map[string]string{"finalResponse": markdownResponse}, 200, nil)
	tok := tokenFrom(t, mailsOfKind(e, "REMITTER_RESPONSE")[0].Text)
	e.call("POST", "/public/cases/"+ing.RadicadoNumber+"/feedback", "", "", map[string]string{
		"token":  tok,
		"action": "OBJECT",
		"reason": "No resolvieron el cobro; por favor contactar a secreto@privado.co inmediatamente.",
	}, 200, nil)
	c, _ := e.store.GetPqrCase(context.Background(), tenantID, ing.CaseID)
	if strings.Contains(c.ObjectionReason, "secreto@privado.co") {
		t.Fatalf("objection leaked raw email: %q", c.ObjectionReason)
	}

	// Malformed billing reference is rejected even with valid HMAC signature.
	badRef, _ := json.Marshal(service.PaymentEvent{
		Event: "transaction.updated", Gateway: "WOMPI_SIM", Status: "APPROVED",
		TenantID: tenantID, Reference: "../bad ref", Credits: 50, AmountUSD: 25,
	})
	req, _ := http.NewRequest(http.MethodPost, e.srv.URL+"/v1/billing/webhook/simulate", bytes.NewReader(badRef))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(service.SignatureHeader, service.Sign(e.secret, badRef))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("malformed reference got %d, want 400", resp.StatusCode)
	}

	// Cancel service and verify signed payment webhook cannot top up a canceled tenant.
	e.call("POST", "/v1/console/billing/cancel", admin, "", map[string]any{}, 200, nil)
	goodEv, _ := json.Marshal(service.PaymentEvent{
		Event: "transaction.updated", Gateway: "WOMPI_SIM", Status: "APPROVED",
		TenantID: tenantID, Reference: "SIM-CANCELED-001", Credits: 50, AmountUSD: 25,
	})
	req, _ = http.NewRequest(http.MethodPost, e.srv.URL+"/v1/billing/webhook/simulate", bytes.NewReader(goodEv))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(service.SignatureHeader, service.Sign(e.secret, goodEv))
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("billing webhook on canceled tenant got %d, want 409", resp.StatusCode)
	}
}

func TestConsoleListPaginationAndEmailNotices(t *testing.T) {
	e := newEnv(t)
	admin := e.signup("Conjunto Paginacion", "900.444.888-1", "admin@paginacion.co")
	key := mintKey(t, e, admin)

	var ids []string
	for i := 0; i < 3; i++ {
		var ing service.IngestResult
		e.call("POST", "/v1/pqr/ingest", "", key, multiArea, 202, &ing)
		ids = append(ids, ing.CaseID)
	}

	var page1 struct {
		Items   []CaseView `json:"items"`
		Total   int        `json:"total"`
		Limit   int        `json:"limit"`
		Offset  int        `json:"offset"`
		HasMore bool       `json:"hasMore"`
	}
	e.call("GET", "/v1/console/pqr?limit=2&offset=0", admin, "", nil, 200, &page1)
	if len(page1.Items) != 2 || page1.Total != 3 || !page1.HasMore || page1.Limit != 2 || page1.Offset != 0 {
		t.Fatalf("unexpected page1: %+v", page1)
	}

	var page2 struct {
		Items   []CaseView `json:"items"`
		Total   int        `json:"total"`
		HasMore bool       `json:"hasMore"`
	}
	e.call("GET", "/v1/console/pqr?limit=2&offset=2", admin, "", nil, 200, &page2)
	if len(page2.Items) != 1 || page2.Total != 3 || page2.HasMore {
		t.Fatalf("unexpected page2: %+v", page2)
	}
	e.call("GET", "/v1/console/pqr?limit=0", admin, "", nil, 400, nil)
	e.call("GET", "/v1/console/pqr?offset=-1", admin, "", nil, 400, nil)

	// Verify statutory transactional notice on petitioner emails and preference note on specialist emails.
	receipts := mailsOfKind(e, "REMITTER_RECEIPT")
	if len(receipts) != 3 || !strings.Contains(receipts[0].Text, "Habeas Data (Ley 1581 de 2012)") {
		t.Fatalf("receipt missing statutory Habeas Data note: %+v", receipts)
	}

	e.call("POST", "/v1/pqr/"+ids[0]+"/approve", admin, "", map[string]string{"finalResponse": markdownResponse}, 200, nil)
	responses := mailsOfKind(e, "REMITTER_RESPONSE")
	if len(responses) != 1 || !strings.Contains(responses[0].Text, "Notificación transaccional obligatoria") {
		t.Fatalf("response email missing transactional notice: %+v", responses)
	}
	audits := mailsOfKind(e, "SPECIALIST_AUDIT")
	if len(audits) != 1 || !strings.Contains(audits[0].Text, "Preferencias de notificación") {
		t.Fatalf("specialist audit email missing preference management note: %+v", audits)
	}
}
