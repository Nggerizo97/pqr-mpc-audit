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
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/notify"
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

func TestPhoneEncryptionMaskingAnonymousDiscardAndSmsFallback(t *testing.T) {
	e := newEnv(t)
	admin := e.signup("Conjunto Teléfono", "900.333.111-2", "admin@telefono.co")
	key := mintKey(t, e, admin)
	tenantID := mustTenant(t, e, admin)

	// 1. Invalid E.164 formats are rejected with HTTP 400.
	for _, badPhone := range []string{"3001234567", "+0573001234567", "+57 300 123 4567", "+12345"} {
		e.call("POST", "/v1/pqr/ingest", "", key, map[string]any{
			"remitterName":  "Ana María Gómez",
			"remitterEmail": "ana.gomez@example.co",
			"remitterPhone": badPhone,
			"subject":       "Cobro duplicado de administración",
			"body":          "Solicito revisar el cobro duplicado de la cuota de administración de octubre.",
		}, 400, nil)
	}

	// 2. When isAnonymous is true, remitterPhone is discarded even if malformed or valid.
	var anonIng service.IngestResult
	e.call("POST", "/v1/pqr/ingest", "", key, map[string]any{
		"isAnonymous":   true,
		"remitterName":  "No Guardar",
		"remitterEmail": "noguardar@example.co",
		"remitterPhone": "+573009998877",
		"subject":       "Queja anónima por ruido en zonas comunes",
		"body":          "Presento queja anónima por fiestas en el salón comunal después de medianoche.",
	}, 202, &anonIng)
	anonStored, err := e.store.GetPqrCase(context.Background(), tenantID, anonIng.CaseID)
	if err != nil {
		t.Fatal(err)
	}
	if anonStored.RemitterPhoneEnc != "" || anonStored.RemitterPhoneMasked != "" || anonStored.RemitterEmailEnc != "" || anonStored.RemitterNameEnc != "" {
		t.Fatalf("anonymous filing retained PII: %+v", anonStored)
	}
	e.call("POST", "/v1/console/cases/"+anonIng.CaseID+"/reveal-contact", admin, "", map[string]string{"reason": "Verificación auditoría"}, 409, nil)

	// 3. Demo workspace suppresses SES sends and records SMS_FALLBACK_READY as SKIPPED_SANDBOX ("not sent (demo workspace)").
	e.deps.Config.DemoWorkspaceNITs = []string{"900333111"}
	var demoIng service.IngestResult
	e.call("POST", "/v1/pqr/ingest", "", key, map[string]any{
		"remitterName":  "Ana María Gómez",
		"remitterEmail": "ana.gomez@example.co",
		"remitterPhone": "+573001234567",
		"customerRef":   "APT-1204",
		"subject":       "Doble cobro de administración y filtración en el techo",
		"body":          "Me cobraron dos veces la cuota de administración y hay una filtración en el techo principal.",
	}, 202, &demoIng)

	stored, err := e.store.GetPqrCase(context.Background(), tenantID, demoIng.CaseID)
	if err != nil {
		t.Fatal(err)
	}
	if !security.IsEncrypted(stored.RemitterPhoneEnc) || stored.RemitterPhoneMasked != "+57 3** *** **67" {
		t.Fatalf("phone not encrypted/masked properly: enc=%q masked=%q", stored.RemitterPhoneEnc, stored.RemitterPhoneMasked)
	}
	if _, err := e.deps.PII.Open(context.Background(), stored.RemitterPhoneEnc, security.AAD(tenantID, "pqr.remitterEmail")); err == nil {
		t.Fatal("phone ciphertext decrypted under wrong field AAD")
	}
	ptPhone, err := e.deps.PII.Open(context.Background(), stored.RemitterPhoneEnc, security.AAD(tenantID, "pqr.remitterPhone"))
	if err != nil || ptPhone != "+573001234567" {
		t.Fatalf("expected +573001234567 under pqr.remitterPhone AAD, got %q (%v)", ptPhone, err)
	}

	detail := e.call("GET", "/v1/console/pqr/"+demoIng.CaseID, admin, "", nil, 200, nil)
	rawJSON, _ := json.Marshal(detail)
	if strings.Contains(string(rawJSON), "+573001234567") || strings.Contains(string(rawJSON), "3001234567") || strings.Contains(string(rawJSON), "enc:v1") {
		t.Fatalf("console endpoint leaked raw phone or ciphertext: %s", rawJSON)
	}
	cv := detail["case"].(map[string]any)
	if cv["remitterPhoneMasked"] != "+57 3** *** **67" {
		t.Fatalf("remitterPhoneMasked = %v, want +57 3** *** **67", cv["remitterPhoneMasked"])
	}

	sawDemoFallback := false
	for _, n := range stored.Notices {
		if n.Kind == domain.NoticeSmsFallbackReady {
			sawDemoFallback = true
			if n.Status != service.NoticeSkippedSandbox || !strings.Contains(n.Detail, "not sent (demo workspace)") {
				t.Fatalf("unexpected demo SMS fallback notice: %+v", n)
			}
		}
	}
	if !sawDemoFallback {
		t.Fatalf("expected SMS_FALLBACK_READY notice in demo workspace, got %+v", stored.Notices)
	}
}

func TestAuditedBreakGlassContactRevealAndManualFeedbackLinks(t *testing.T) {
	e := newEnv(t)
	admin := e.signup("Conjunto Resiliencia", "900.777.222-3", "admin@resiliencia.co")
	otherAdmin := e.signup("Otro Conjunto", "900.888.333-4", "admin@otroconjunto.co")
	key := mintKey(t, e, admin)
	tenantID := mustTenant(t, e, admin)

	var me struct {
		Areas []struct{ ID, Kind string }
	}
	e.call("GET", "/v1/console/me", admin, "", nil, 200, &me)
	var maintID, legalID string
	for _, a := range me.Areas {
		switch a.Kind {
		case "MAINTENANCE":
			maintID = a.ID
		case "LEGAL":
			legalID = a.ID
		}
	}

	e.call("POST", "/v1/console/team", admin, "", map[string]string{
		"fullName": "Especialista Mantenimiento", "email": "maint@resiliencia.co",
		"areaId": maintID, "role": "SPECIALIST", "temporaryPassword": "Temp-Passw0rd",
	}, 201, nil)
	e.call("POST", "/v1/console/team", admin, "", map[string]string{
		"fullName": "Especialista Jurídica", "email": "legal@resiliencia.co",
		"areaId": legalID, "role": "SPECIALIST", "temporaryPassword": "Temp-Passw0rd",
	}, 201, nil)

	var maintSpec, legalSpec struct{ Token string }
	e.call("POST", "/v1/auth/login", "", "", map[string]string{"email": "maint@resiliencia.co", "password": "Temp-Passw0rd"}, 200, &maintSpec)
	e.call("POST", "/v1/auth/login", "", "", map[string]string{"email": "legal@resiliencia.co", "password": "Temp-Passw0rd"}, 200, &legalSpec)

	var ing service.IngestResult
	e.call("POST", "/v1/pqr/ingest", "", key, map[string]any{
		"remitterName":  "Ana María Gómez",
		"remitterEmail": "ana.gomez@example.co",
		"remitterPhone": "+573001234567",
		"customerRef":   "APT-1204",
		"subject":       "Doble cobro de administración y filtración en el techo",
		"body":          "Me cobraron dos veces la cuota de administración de octubre (factura duplicada) y hay filtración en el techo principal.",
	}, 202, &ing)

	revealPath := "/v1/console/cases/" + ing.CaseID + "/reveal-contact"

	// 1. Authz & precondition checks before any bounce/failure.
	e.call("POST", revealPath, "", "", map[string]string{"reason": "Sin sesión"}, 401, nil)
	e.call("POST", revealPath, otherAdmin, "", map[string]string{"reason": "Otro tenant"}, 404, nil)
	e.call("POST", revealPath, legalSpec.Token, "", map[string]string{"reason": "Otra área"}, 404, nil)
	e.call("POST", revealPath, maintSpec.Token, "", map[string]string{"reason": "Sin rebote aún"}, 403, nil)
	e.call("POST", revealPath, admin, "", map[string]string{}, 400, nil)
	e.call("POST", revealPath, admin, "", map[string]string{"reason": "abc"}, 400, nil)

	// 2. Admin break-glass with mandatory reason succeeds, sets Cache-Control: no-store, and writes CONTACT_REVEALED.
	req, _ := http.NewRequest(http.MethodPost, e.srv.URL+revealPath, strings.NewReader(`{"reason":"Verificación administrativa contacto alterno"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+admin)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var adminReveal service.ContactRevealResult
	if err := json.NewDecoder(resp.Body).Decode(&adminReveal); err != nil {
		resp.Body.Close()
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("admin reveal status=%d cache-control=%q", resp.StatusCode, resp.Header.Get("Cache-Control"))
	}
	if adminReveal.RemitterEmail != "ana.gomez@example.co" || adminReveal.RemitterPhone != "+573001234567" || adminReveal.ConfirmURL != "" {
		t.Fatalf("unexpected admin reveal payload: %+v", adminReveal)
	}

	// 3. Approve into PROPOSED_RESOLUTION, then simulate an SES bounce on REMITTER_RESPONSE.
	e.call("POST", "/v1/pqr/"+ing.CaseID+"/approve", maintSpec.Token, "", map[string]string{"finalResponse": markdownResponse}, 200, nil)
	if err := e.deps.RecordDeliveryFeedback(context.Background(), notify.Feedback{
		TenantID:   tenantID,
		CaseID:     ing.CaseID,
		Kind:       "REMITTER_RESPONSE",
		Event:      "Bounce",
		Permanent:  true,
		SubType:    "General",
		Recipients: []string{"ana.gomez@example.co"},
		Diagnostic: "smtp; 550-5.7.26 Unauthenticated email rejected",
		At:         time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}

	// Unassigned specialist still blocked with 404 after bounce.
	e.call("POST", revealPath, legalSpec.Token, "", nil, 404, nil)

	// Assigned specialist can now reveal contact AND receives signed /consulta confirm/object links + manual template.
	var specReveal service.ContactRevealResult
	e.call("POST", revealPath, maintSpec.Token, "", nil, 200, &specReveal)
	if specReveal.RemitterEmail != "ana.gomez@example.co" || specReveal.RemitterPhone != "+573001234567" {
		t.Fatalf("specialist reveal contact mismatch: %+v", specReveal)
	}
	if specReveal.ConfirmURL == "" || specReveal.ObjectURL == "" || specReveal.LookupURL == "" || !strings.Contains(specReveal.ManualMessage, specReveal.ConfirmURL) {
		t.Fatalf("expected signed /consulta confirm/object links and manualMessage on bounced PROPOSED_RESOLUTION: %+v", specReveal)
	}

	// Verify SMS_FALLBACK_READY (READY) was recorded once on the bounced case.
	bouncedCase, _ := e.store.GetPqrCase(context.Background(), tenantID, ing.CaseID)
	readyCount := 0
	for _, n := range bouncedCase.Notices {
		if n.Kind == domain.NoticeSmsFallbackReady && n.Status == service.NoticeStatusReady {
			readyCount++
		}
	}
	if readyCount != 1 {
		t.Fatalf("expected exactly 1 READY SMS_FALLBACK_READY notice after bounce, got %d (%+v)", readyCount, bouncedCase.Notices)
	}

	// Verify the returned HMAC v2 token in confirmUrl genuinely works on /consulta lookup & feedback.
	tok := tokenFrom(t, specReveal.ConfirmURL)
	if !strings.HasPrefix(tok, "v2.") {
		t.Fatalf("expected HMAC v2 token in manual confirmUrl, got %q", tok)
	}
	pubView := e.call("GET", lookupURL(ing.RadicadoNumber, "", tok), "", "", nil, 200, nil)
	if pubRaw, _ := json.Marshal(pubView); strings.Contains(string(pubRaw), "+573001234567") || strings.Contains(string(pubRaw), "+57 3**") {
		t.Fatalf("public lookup leaked phone data: %s", pubRaw)
	}
	e.call("POST", "/public/cases/"+ing.RadicadoNumber+"/feedback", "", "", map[string]string{
		"token":  tok,
		"action": "CONFIRM",
	}, 200, nil)

	// 4. Verify immutable CONTACT_REVEALED audit entries (admin + specialist) with masked actor, source, target, and reason.
	var auditResp struct {
		Items []domain.SecurityAuditLog `json:"items"`
	}
	e.call("GET", "/v1/console/audit", admin, "", nil, 200, &auditResp)
	var reveals []domain.SecurityAuditLog
	for _, a := range auditResp.Items {
		if a.Action == domain.AuditContactRevealed {
			reveals = append(reveals, a)
			if a.TargetResourceID != ing.CaseID || a.ActorMaskedEmail == "" || strings.Contains(a.ActorMaskedEmail, "resiliencia.co") || a.IPOrSource == "" || a.Reason == "" {
				t.Fatalf("incomplete or unmasked CONTACT_REVEALED audit entry: %+v", a)
			}
		}
	}
	if len(reveals) != 2 {
		t.Fatalf("expected 2 CONTACT_REVEALED audit entries, got %d", len(reveals))
	}

	// 5. Account deletion anonymizes CONTACT_REVEALED audit entries including Reason.
	e.call("DELETE", "/v1/console/account", admin, "", map[string]string{"confirm": "DELETE"}, 200, nil)
	anonAudits, err := e.store.ListAudit(context.Background(), e.deps.Hasher.AnonRef(tenantID), 200)
	if err != nil || len(anonAudits) == 0 {
		t.Fatalf("expected anonymized audits after purge, got %d (%v)", len(anonAudits), err)
	}
	for _, a := range anonAudits {
		if a.Action == domain.AuditContactRevealed && (a.Reason != "" || a.ActorMaskedEmail != "" || a.TargetResourceID != "") {
			t.Fatalf("purged CONTACT_REVEALED audit retained identifiers/reason: %+v", a)
		}
	}
}
