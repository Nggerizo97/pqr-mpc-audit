package httpapi

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/service"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/sla"
)

// sla5 is the end of the 5th business day after now (Bogotá).
func sla5() time.Time { return sla.AddBusinessDays(time.Now(), domain.ConformityWindowBusinessDays) }

type fullCase struct {
	Case struct {
		ID                    string
		Status                string
		IsAnonymous           bool
		LookupPin             string
		RemitterEmailMasked   string
		NotificationStatus    string
		Notices               []domain.CaseNotice
		ConformityDeadline    *time.Time
		ReopenCount           int
		ObjectionReason       string
		SecondReviewCompleted bool
		ObjectionReview       *domain.ObjectionReview
		PriorResponses        []domain.IssuedResponse
		ClosureReason         string
		DraftResponse         string
		FinalResponse         string
		BusinessDaysRemaining int
	}
}

type publicResp struct {
	Case  map[string]any
	Error *service.APIError
}

var anonymousPQR = map[string]any{
	"isAnonymous": true,
	"subject":     "Ruido excesivo en zonas comunes después de las 10 pm",
	"body":        "Los fines de semana hay fiestas en el salón comunal hasta la madrugada y la administración no aplica el manual de convivencia.",
}

const markdownResponse = "Respetado(a) [[REMITENTE]]:\n\n**Decisión:** se reconoce el *doble cobro* de octubre.\n\n- Se anula la factura duplicada.\n- Se programa la reparación del techo.\n\nAtentamente,\nAdministración"

func (e *env) caseOf(admin, id string) fullCase {
	e.t.Helper()
	var c fullCase
	e.call("GET", "/v1/console/pqr/"+id, admin, "", nil, 200, &c)
	return c
}

func lookupURL(radicado, pin, token string) string {
	q := url.Values{"radicado": {radicado}}
	if pin != "" {
		q.Set("pin", pin)
	}
	if token != "" {
		q.Set("token", token)
	}
	return "/public/cases/lookup?" + q.Encode()
}

// 1. Anonymous PQR: no email, PIN issued, no remitter email attempted (and no
// FAILED status), department still notified, public lookup by radicado + PIN.
func TestAnonymousPQRLifecycle(t *testing.T) {
	e := newEnv(t)
	admin := e.signup("Conjunto Anónimo", "900.111.222-3", "admin@anonimo.co")
	key := mintKey(t, e, admin)

	var ing service.IngestResult
	e.call("POST", "/v1/pqr/ingest", "", key, anonymousPQR, 202, &ing)
	if !ing.Anonymous || len(ing.LookupPin) != service.PinLength || strings.ContainsAny(ing.LookupPin, "0O1IL") {
		t.Fatalf("anonymous ingest: %+v", ing)
	}
	if !strings.Contains(ing.LookupURL, "/consulta?radicado="+ing.RadicadoNumber) {
		t.Fatalf("lookup url %q", ing.LookupURL)
	}
	stored, _ := e.store.GetPqrCase(context.Background(), mustTenant(t, e, admin), ing.CaseID)
	if stored.RemitterEmailEnc != "" || stored.RemitterNameEnc != "" || stored.RemitterEmailMasked != "" || stored.LookupKey == "" {
		t.Fatalf("anonymous case must hold no identity and no placeholder email: %+v", stored)
	}

	c := e.caseOf(admin, ing.CaseID)
	if !c.Case.IsAnonymous || c.Case.LookupPin != ing.LookupPin || c.Case.Status != "READY_FOR_REVIEW" {
		t.Fatalf("case view: %+v", c.Case)
	}
	if len(c.Case.Notices) != 1 || c.Case.Notices[0].Status != "SKIPPED_NO_EMAIL" {
		t.Fatalf("receipt must be skipped, not failed: %+v", c.Case.Notices)
	}

	e.call("POST", "/v1/pqr/"+ing.CaseID+"/approve", admin, "", map[string]string{"finalResponse": markdownResponse}, 200, nil)
	c = e.caseOf(admin, ing.CaseID)
	if c.Case.Status != "PROPOSED_RESOLUTION" || c.Case.NotificationStatus != "SENT" {
		t.Fatalf("anonymous approval must not fail delivery: %s %s", c.Case.Status, c.Case.NotificationStatus)
	}
	if n := len(mailsOfKind(e, "REMITTER_RESPONSE")); n != 0 {
		t.Fatalf("no petitioner email may be attempted for an anonymous PQR (sent %d)", n)
	}
	if audit := mailsOfKind(e, "SPECIALIST_AUDIT"); len(audit) != 1 || !strings.Contains(audit[0].Text, "anónimo") {
		t.Fatalf("department audit email missing or not marked anonymous: %+v", audit)
	}

	// Public lookup: PIN is case-insensitive; the view carries the approved
	// response but none of the internal fields.
	var pub publicResp
	raw := e.call("GET", lookupURL(strings.ToLower(ing.RadicadoNumber), strings.ToLower(ing.LookupPin), ""), "", "", nil, 200, &pub)
	if pub.Case["status"] != "PROPOSED_RESOLUTION" || !strings.Contains(pub.Case["response"].(string), "Peticionario(a)") ||
		pub.Case["canGiveFeedback"] != true || pub.Case["feedbackToken"] == "" {
		t.Fatalf("public view: %+v", pub.Case)
	}
	b, _ := json.Marshal(raw)
	for _, leak := range []string{"aiSummary", "draftResponse", "areaRouting", "securityFlags", "notices", "auditReportKey", "rawBody",
		"closedByLabel", "lookupPin", "Los fines de semana", ai_placeholder} {
		if strings.Contains(string(b), leak) {
			t.Fatalf("public lookup leaked %q: %s", leak, b)
		}
	}
	e.call("GET", lookupURL(ing.RadicadoNumber, "ABCDEF", ""), "", "", nil, 404, nil)
	e.call("GET", lookupURL("PQR-2026-99999", ing.LookupPin, ""), "", "", nil, 404, nil)

	// The anonymous petitioner can still confirm from the portal with the token the lookup returned.
	e.call("POST", "/public/cases/"+ing.RadicadoNumber+"/feedback", "", "",
		map[string]string{"token": pub.Case["feedbackToken"].(string), "action": "CONFIRM"}, 200, &pub)
	if pub.Case["status"] != "CLOSED_CONFIRMED" || pub.Case["closureReason"] != domain.ClosureCitizenConfirmed {
		t.Fatalf("confirm: %+v", pub.Case)
	}
}

const ai_placeholder = "[[REMITENTE]]"

// An explicit anonymous flag discards an email even if one was sent; a bad email is rejected.
func TestAnonymousFlagDiscardsIdentityAndBadEmailRejected(t *testing.T) {
	e := newEnv(t)
	admin := e.signup("Conjunto Reserva", "900.111.333-4", "admin@reserva.co")
	key := mintKey(t, e, admin)
	body := map[string]any{"isAnonymous": true, "remitterName": "Juan Pérez", "remitterEmail": "juan@example.co",
		"subject": anonymousPQR["subject"], "body": anonymousPQR["body"]}
	var ing service.IngestResult
	e.call("POST", "/v1/pqr/ingest", "", key, body, 202, &ing)
	stored, _ := e.store.GetPqrCase(context.Background(), mustTenant(t, e, admin), ing.CaseID)
	if stored.RemitterEmailEnc != "" || stored.RemitterNameEnc != "" || stored.RemitterNameMasked != "Anónimo" || ing.LookupPin == "" {
		t.Fatalf("identity kept for an anonymous PQR: %+v", stored)
	}
	e.call("POST", "/v1/pqr/ingest", "", key, map[string]any{"remitterEmail": "no-es-un-correo", "subject": "Asunto", "body": "Texto suficientemente largo."}, 400, nil)
	// Not flagged and no email: still accepted, treated as anonymous (PIN, no email attempts).
	e.call("POST", "/v1/pqr/ingest", "", key, map[string]any{"remitterName": "Marta", "subject": "Asunto válido", "body": "Texto suficientemente largo."}, 202, &ing)
	if !ing.Anonymous || ing.LookupPin == "" {
		t.Fatalf("no-email PQR must get a lookup PIN: %+v", ing)
	}
}

// 2. IN_REVIEW → PROPOSED_RESOLUTION → OBJECTED (closure blocked until the second
// review) → CLOSED_CONFIRMED, with clean HTML email and signed follow-up links.
func TestConformityObjectionSecondReviewFlow(t *testing.T) {
	e := newEnv(t)
	admin := e.signup("Conjunto Objeción", "900.111.444-5", "admin@objecion.co")
	var ing service.IngestResult
	e.call("POST", "/v1/pqr/ingest", "", mintKey(t, e, admin), multiArea, 202, &ing)
	if c := e.caseOf(admin, ing.CaseID); c.Case.Status != "READY_FOR_REVIEW" || c.Case.IsAnonymous || c.Case.LookupPin != "" {
		t.Fatalf("identified PQR: %+v", c.Case)
	}

	e.call("POST", "/v1/pqr/"+ing.CaseID+"/approve", admin, "", map[string]string{"finalResponse": markdownResponse}, 200, nil)
	c := e.caseOf(admin, ing.CaseID)
	if c.Case.Status != "PROPOSED_RESOLUTION" || c.Case.ConformityDeadline == nil {
		t.Fatalf("approval must propose, not close: %+v", c.Case)
	}
	frozen := c.Case.BusinessDaysRemaining
	if want := sla5(); !c.Case.ConformityDeadline.Equal(want) {
		t.Fatalf("conformity deadline %v, want %v", c.Case.ConformityDeadline, want)
	}

	// Clean email: HTML part, no raw Markdown in the text part, two signed links.
	resp := mailsOfKind(e, "REMITTER_RESPONSE")
	if len(resp) != 1 {
		t.Fatalf("response emails: %d", len(resp))
	}
	m := resp[0]
	if strings.Contains(m.Text, "**") || !strings.Contains(m.HTML, "<strong>Decisión:</strong>") || !strings.Contains(m.HTML, "<li") ||
		!strings.Contains(m.Text, "• Se anula la factura duplicada.") || !strings.Contains(m.Text, "Ana María Gómez") {
		t.Fatalf("email formatting:\nTEXT:\n%s\nHTML:\n%s", m.Text, m.HTML)
	}
	for _, label := range []string{"Confirmar conformidad y cerrar el caso", "Presentar objeción / Solicitar aclaración", "action=confirm", "action=object"} {
		if !strings.Contains(m.HTML, label) || !strings.Contains(m.Text, label) {
			t.Fatalf("email missing %q", label)
		}
	}
	token := tokenFrom(t, m.Text)

	// Closure is blocked while the window is open.
	e.call("POST", "/v1/console/pqr/"+ing.CaseID+"/finalize", admin, "", nil, 409, nil)
	// Tokens are bound to the radicado and cannot be forged.
	e.call("POST", "/public/cases/PQR-2026-00999/feedback", "", "", map[string]string{"token": token, "action": "CONFIRM"}, 401, nil)
	e.call("POST", "/public/cases/"+ing.RadicadoNumber+"/feedback", "", "", map[string]string{"token": token[:len(token)-3] + "AAA", "action": "CONFIRM"}, 401, nil)
	e.call("POST", "/public/cases/"+ing.RadicadoNumber+"/feedback", "", "", map[string]string{"token": token, "action": "OBJECT", "reason": "corto"}, 400, nil)

	// The petitioner objects within the window.
	objection := "No estoy de acuerdo. El reembolso del cobro duplicado no ha llegado a mi cuenta bancaria. Además el parqueadero sigue inundado cada vez que llueve."
	var pub publicResp
	e.call("POST", "/public/cases/"+ing.RadicadoNumber+"/feedback", "", "", map[string]string{"token": token, "action": "OBJECT", "reason": objection}, 200, &pub)
	if pub.Case["status"] != "OBJECTED" {
		t.Fatalf("objection: %+v", pub.Case)
	}
	c = e.caseOf(admin, ing.CaseID)
	if c.Case.Status != "OBJECTED" || c.Case.ReopenCount != 1 || c.Case.ObjectionReason != objection || c.Case.SecondReviewCompleted {
		t.Fatalf("objected case: %+v", c.Case)
	}
	if c.Case.BusinessDaysRemaining != frozen {
		t.Fatalf("SLA must stay paused: %d -> %d", frozen, c.Case.BusinessDaysRemaining)
	}
	if alerts := mailsOfKind(e, "SPECIALIST_OBJECTION"); len(alerts) != 1 || !strings.Contains(alerts[0].Text, "parqueadero") {
		t.Fatalf("department not alerted: %+v", alerts)
	}
	// The automated review flagged the point the first response never addressed.
	r := c.Case.ObjectionReview
	if r == nil || r.ForReopenCount != 1 || len(r.UnresolvedPoints) == 0 || !anyContains(r.UnresolvedPoints, "parqueadero") {
		t.Fatalf("objection review: %+v", r)
	}
	if !strings.Contains(c.Case.DraftResponse, "Respuesta complementaria") {
		t.Fatalf("draft not seeded for the second review: %q", c.Case.DraftResponse)
	}

	// Final closure stays blocked until the second review; the window no longer applies.
	var errResp struct{ Error service.APIError }
	e.call("POST", "/v1/console/pqr/"+ing.CaseID+"/finalize", admin, "", nil, 409, &errResp)
	if errResp.Error.Code != "second_review_required" {
		t.Fatalf("finalize while objected: %+v", errResp)
	}
	e.call("POST", "/public/cases/"+ing.RadicadoNumber+"/feedback", "", "", map[string]string{"token": token, "action": "CONFIRM"}, 409, nil)
	e.call("POST", "/v1/console/pqr/"+ing.CaseID+"/second-review", admin, "", map[string]string{"response": markdownResponse}, 400, nil) // same text: not motivated

	supplemental := "Respetado(a) [[REMITENTE]]:\n\n**Segunda revisión.** El reembolso se giró el 5 de diciembre a la cuenta registrada; adjuntamos el soporte. El parqueadero se impermeabilizará la próxima semana.\n\nAtentamente,"
	e.call("POST", "/v1/console/pqr/"+ing.CaseID+"/second-review", admin, "", map[string]string{"response": supplemental}, 200, nil)
	c = e.caseOf(admin, ing.CaseID)
	if c.Case.Status != "CLOSED_CONFIRMED" || !c.Case.SecondReviewCompleted || c.Case.ClosureReason != domain.ClosureSecondReview ||
		len(c.Case.PriorResponses) != 1 || c.Case.PriorResponses[0].Text != markdownResponse || c.Case.FinalResponse != supplemental {
		t.Fatalf("second review: %+v", c.Case)
	}
	resp = mailsOfKind(e, "REMITTER_RESPONSE")
	if len(resp) != 2 || !strings.Contains(resp[1].Subject, "Respuesta complementaria") || strings.Contains(resp[1].Text, "action=") {
		t.Fatalf("supplemental email: %+v", resp)
	}
	// The portal shows the final answer and the one it replaced; no more feedback.
	e.call("GET", lookupURL(ing.RadicadoNumber, "", token), "", "", nil, 200, &pub)
	if pub.Case["status"] != "CLOSED_CONFIRMED" || pub.Case["canGiveFeedback"] != false || pub.Case["previousResponse"] == nil {
		t.Fatalf("closed public view: %+v", pub.Case)
	}
	e.call("POST", "/v1/console/pqr/"+ing.CaseID+"/second-review", admin, "", map[string]string{"response": supplemental + " bis"}, 409, nil)
}

// Confirmation closes; a repeated click is harmless. An unanswered window
// expires to CLOSED_EXPIRED, after which objections are refused.
func TestConformityConfirmAndExpiry(t *testing.T) {
	e := newEnv(t)
	admin := e.signup("Conjunto Ventana", "900.111.555-6", "admin@ventana.co")
	key := mintKey(t, e, admin)
	var a, b service.IngestResult
	e.call("POST", "/v1/pqr/ingest", "", key, multiArea, 202, &a)
	e.call("POST", "/v1/pqr/ingest", "", key, pazYSalvo, 202, &b)
	for _, id := range []string{a.CaseID, b.CaseID} {
		e.call("POST", "/v1/pqr/"+id+"/approve", admin, "", map[string]string{"finalResponse": markdownResponse}, 200, nil)
	}
	tokA := tokenFrom(t, mailsOfKind(e, "REMITTER_RESPONSE")[0].Text)
	tokB := tokenFrom(t, mailsOfKind(e, "REMITTER_RESPONSE")[1].Text)
	for i := 0; i < 2; i++ {
		e.call("POST", "/public/cases/"+a.RadicadoNumber+"/feedback", "", "", map[string]string{"token": tokA, "action": "confirm"}, 200, nil)
	}
	if c := e.caseOf(admin, a.CaseID); c.Case.Status != "CLOSED_CONFIRMED" || c.Case.ClosureReason != domain.ClosureCitizenConfirmed {
		t.Fatalf("confirm: %+v", c.Case)
	}

	e.deps.Now = func() time.Time { return time.Now().Add(15 * 24 * time.Hour) } // past 5 business days (incl. holiday weeks)
	var errResp struct {
		Error service.APIError
		Case  map[string]any
	}
	e.call("POST", "/public/cases/"+b.RadicadoNumber+"/feedback", "", "", map[string]string{"token": tokB, "action": "OBJECT", "reason": "No estoy de acuerdo con la respuesta."}, 409, &errResp)
	if errResp.Error.Code != "window_closed" || errResp.Case["status"] != "CLOSED_EXPIRED" {
		t.Fatalf("late objection: %+v", errResp)
	}
	if c := e.caseOf(admin, b.CaseID); c.Case.Status != "CLOSED_EXPIRED" || c.Case.ClosureReason != domain.ClosureWindowExpired {
		t.Fatalf("expiry: %+v", c.Case)
	}
}

// Repeated bad PINs from one client are throttled.
func TestPublicLookupThrottled(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 10; i++ {
		e.call("GET", lookupURL("PQR-2026-00001", "ZZZZZZ", ""), "", "", nil, 404, nil)
	}
	e.call("GET", lookupURL("PQR-2026-00001", "ZZZZZZ", ""), "", "", nil, 429, nil)
}

func TestStateMachineTransitions(t *testing.T) {
	for _, tc := range []struct {
		from, to domain.CaseStatus
		ok       bool
	}{
		{domain.StatusReadyForReview, domain.StatusProposedResolution, true},
		{domain.StatusReadyForReview, domain.StatusClosedConfirmed, false},
		{domain.StatusProposedResolution, domain.StatusObjected, true},
		{domain.StatusProposedResolution, domain.StatusClosedExpired, true},
		{domain.StatusObjected, domain.StatusClosedExpired, false},
		{domain.StatusObjected, domain.StatusClosedConfirmed, true},
		{domain.StatusClosedConfirmed, domain.StatusObjected, false},
	} {
		if got := domain.CanTransition(tc.from, tc.to); got != tc.ok {
			t.Errorf("%s -> %s: got %v", tc.from, tc.to, got)
		}
	}
	now := time.Now()
	past, future := now.Add(-time.Hour), now.Add(time.Hour)
	c := domain.PqrCase{Status: domain.StatusObjected}
	if ok, why := c.ClosureAllowed(now); ok || why != "second_review_required" {
		t.Fatal("objected case closable without second review")
	}
	c.SecondReviewCompleted = true
	if ok, _ := c.ClosureAllowed(now); !ok {
		t.Fatal("second review should allow closure")
	}
	c = domain.PqrCase{Status: domain.StatusProposedResolution, ConformityDeadline: &future}
	if ok, _ := c.ClosureAllowed(now); ok {
		t.Fatal("open window must block closure")
	}
	c.ConformityDeadline = &past
	if ok, _ := c.ClosureAllowed(now); !ok {
		t.Fatal("expired window should allow closure")
	}
}

func tokenFrom(t *testing.T, text string) string {
	t.Helper()
	i := strings.Index(text, "token=")
	if i < 0 {
		t.Fatalf("no token link in:\n%s", text)
	}
	rest := text[i+len("token="):]
	if j := strings.IndexAny(rest, "&\n "); j >= 0 {
		rest = rest[:j]
	}
	tok, err := url.QueryUnescape(rest)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func anyContains(ss []string, sub string) bool {
	for _, s := range ss {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// A scanned or typed document without an email address becomes an anonymous
// case with a lookup PIN instead of being rejected.
func TestAnonymousDocumentUpload(t *testing.T) {
	e := newEnv(t)
	admin := e.signup("Conjunto Documento", "900.111.666-7", "admin@documento.co")
	doc := []byte("Queja anónima sobre el ruido del gimnasio del conjunto\nLas máquinas funcionan desde las 4 de la mañana y nadie controla el horario establecido.")
	uploadID := e.upload(admin, "text/plain", doc)
	var status struct{ Stage, CaseID string }
	e.call("GET", "/v1/pqr/uploads/"+uploadID, admin, "", nil, 200, &status)
	if status.CaseID == "" {
		t.Fatalf("no case from the anonymous document: %+v", status)
	}
	c := e.caseOf(admin, status.CaseID)
	if !c.Case.IsAnonymous || len(c.Case.LookupPin) != service.PinLength || c.Case.RemitterEmailMasked != "" {
		t.Fatalf("anonymous document case: %+v", c.Case)
	}
}

// Terminal cases carry the DynamoDB TTL (180 days by default); open ones do not.
func TestClosedCasesGetRetentionTTL(t *testing.T) {
	e := newEnv(t)
	admin := e.signup("Conjunto Retención", "900.111.777-8", "admin@retencion.co")
	var ing service.IngestResult
	e.call("POST", "/v1/pqr/ingest", "", mintKey(t, e, admin), multiArea, 202, &ing)
	e.call("POST", "/v1/pqr/"+ing.CaseID+"/approve", admin, "", map[string]string{"finalResponse": markdownResponse}, 200, nil)
	tenant := mustTenant(t, e, admin)
	c, _ := e.store.GetPqrCase(context.Background(), tenant, ing.CaseID)
	if c.ExpiresAt != 0 {
		t.Fatalf("open case must not expire: %d", c.ExpiresAt)
	}
	tok := tokenFrom(t, mailsOfKind(e, "REMITTER_RESPONSE")[0].Text)
	e.call("POST", "/public/cases/"+ing.RadicadoNumber+"/feedback", "", "", map[string]string{"token": tok, "action": "CONFIRM"}, 200, nil)
	c, _ = e.store.GetPqrCase(context.Background(), tenant, ing.CaseID)
	want := time.Now().Add(180 * 24 * time.Hour).Unix()
	if c.Status != domain.StatusClosedConfirmed || c.ExpiresAt < want-60 || c.ExpiresAt > want+60 {
		t.Fatalf("expiresAt %d, want ~%d (status %s)", c.ExpiresAt, want, c.Status)
	}
	var v struct {
		Case struct{ ExpiresAt *time.Time }
	}
	e.call("GET", "/v1/console/pqr/"+ing.CaseID, admin, "", nil, 200, &v)
	if v.Case.ExpiresAt == nil {
		t.Fatal("console does not show the deletion date")
	}
}
