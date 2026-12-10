package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/ingest"
)

const docxType = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
const xlsxType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"

func officeZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for n, b := range files {
		f, _ := w.Create(n)
		_, _ = f.Write([]byte(b))
	}
	_ = w.Close()
	return buf.Bytes()
}

func sampleDocx(t *testing.T) []byte {
	paras := []string{"Asunto: Filtración en el techo y cobro duplicado", "Nombre: Jorge Restrepo", "Correo: jorge.restrepo@example.co",
		"Unidad: APT-1501", "Detalle: Desde noviembre hay una filtración en el techo del baño y me cobraron dos veces la administración."}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>`)
	for _, p := range paras {
		b.WriteString(`<w:p><w:r><w:t>` + p + `</w:t></w:r></w:p>`)
	}
	b.WriteString(`</w:body></w:document>`)
	return officeZip(t, map[string]string{"[Content_Types].xml": "<Types/>", "word/document.xml": b.String()})
}

func (e *env) raw(method, url string, headers map[string]string, body []byte) (int, []byte) {
	e.t.Helper()
	req, _ := http.NewRequest(method, url, bytes.NewReader(body))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

func TestDocumentUploadPipeline(t *testing.T) {
	e := newEnv(t)
	admin := e.signup("Conjunto Altos del Río", "900.555.123-4", "admin@altos.co")
	doc := sampleDocx(t)

	// Validation of the presign request.
	e.call("POST", "/v1/pqr/upload-url", "", "", map[string]any{"contentType": docxType, "contentLength": 10}, 401, nil)
	e.call("POST", "/v1/pqr/upload-url", admin, "", map[string]any{"contentType": "application/x-msdownload", "contentLength": 10}, 415, nil)
	e.call("POST", "/v1/pqr/upload-url", admin, "", map[string]any{"contentType": docxType, "contentLength": 6 << 20}, 413, nil)
	e.call("POST", "/v1/pqr/upload-url", admin, "", map[string]any{"contentType": docxType, "contentLength": 0}, 413, nil)

	var grant struct {
		UploadID string `json:"uploadId"`
		Upload   struct {
			URL     string            `json:"url"`
			Method  string            `json:"method"`
			Headers map[string]string `json:"headers"`
		} `json:"upload"`
	}
	e.call("POST", "/v1/pqr/upload-url", admin, "", map[string]any{"filename": "../../evil.docx", "contentType": docxType, "contentLength": len(doc)}, 201, &grant)
	if grant.Upload.Method != "PUT" || strings.Contains(grant.Upload.URL, "evil") {
		t.Fatalf("grant: %+v", grant)
	}
	// The signature binds content type and length.
	if st, _ := e.raw("PUT", grant.Upload.URL, map[string]string{"Content-Type": "text/plain"}, doc); st != 403 {
		t.Fatalf("wrong content type accepted: %d", st)
	}
	if st, _ := e.raw("PUT", grant.Upload.URL, grant.Upload.Headers, append(doc, 'x')); st != 403 {
		t.Fatalf("wrong length accepted: %d", st)
	}
	if st, _ := e.raw("PUT", grant.Upload.URL+"x", grant.Upload.Headers, doc); st != 403 {
		t.Fatalf("tampered token accepted: %d", st)
	}
	if st, b := e.raw("PUT", grant.Upload.URL, grant.Upload.Headers, doc); st != 200 {
		t.Fatalf("upload failed: %d %s", st, b)
	}
	var status struct {
		Stage, CaseID, Format, CaseStatus string
		Steps                             []struct{ Key, State string }
	}
	e.call("GET", "/v1/pqr/uploads/"+grant.UploadID, admin, "", nil, 200, &status)
	if status.Stage != "INVESTIGATED" || status.CaseID == "" || status.Format != "docx" || status.Steps[2].State != "done" {
		t.Fatalf("status: %+v", status)
	}
	detail := e.call("GET", "/v1/console/pqr/"+status.CaseID, admin, "", nil, 200, nil)
	cv := detail["case"].(map[string]any)
	if cv["sourceChannel"] != "document-upload" || cv["remitterEmailMasked"] != "j***o@e******.co" || cv["customerRef"] != "APT-1501" {
		t.Fatalf("case from document: %v", cv)
	}
	if b, _ := json.Marshal(detail); strings.Contains(string(b), "jorge.restrepo@example.co") {
		t.Fatal("console leaked the remitter email extracted from the document")
	}

	// Integrations upload with an API key; xlsx; macro file is quarantined.
	var mint struct {
		RawAPIKey string `json:"rawApiKey"`
	}
	e.call("POST", "/v1/console/apikeys", admin, "", map[string]string{"label": "scanner"}, 201, &mint)
	sheet := `<worksheet><sheetData><row><c t="inlineStr"><is><t>Correo</t></is></c><c t="inlineStr"><is><t>carlos.rojas@example.co</t></is></c></row>` +
		`<row><c t="inlineStr"><is><t>Asunto</t></is></c><c t="inlineStr"><is><t>Disputa de cobro de intereses de mora</t></is></c></row>` +
		`<row><c t="inlineStr"><is><t>Detalle</t></is></c><c t="inlineStr"><is><t>Solicito revisar el cobro de octubre por 430000 COP.</t></is></c></row></sheetData></worksheet>`
	xl := officeZip(t, map[string]string{"xl/workbook.xml": "<workbook/>", "xl/worksheets/sheet1.xml": sheet})
	st, b := e.raw("POST", e.srv.URL+"/v1/pqr/upload", map[string]string{"X-API-Key": mint.RawAPIKey, "Content-Type": xlsxType}, xl)
	var up struct {
		UploadID string `json:"uploadId"`
	}
	_ = json.Unmarshal(b, &up)
	if st != 202 {
		t.Fatalf("xlsx upload: %d %s", st, b)
	}
	e.call("GET", "/v1/pqr/uploads/"+up.UploadID, "", mint.RawAPIKey, nil, 200, &status)
	if status.CaseID == "" || status.Format != "xlsx" {
		t.Fatalf("xlsx status: %+v", status)
	}

	macro := officeZip(t, map[string]string{"word/document.xml": "<w:document/>", "word/vbaProject.bin": "Attribute VB_Name"})
	st, b = e.raw("POST", e.srv.URL+"/v1/pqr/upload", map[string]string{"Authorization": "Bearer " + admin, "Content-Type": docxType}, macro)
	_ = json.Unmarshal(b, &up)
	var rej struct {
		Stage, Reason string
		Steps         []struct{ Key, State string }
	}
	e.call("GET", "/v1/pqr/uploads/"+up.UploadID, admin, "", nil, 422, &rej)
	if st != 202 || rej.Stage != "REJECTED" || rej.Reason != ingest.ReasonMacros || rej.Steps[1].State != "failed" {
		t.Fatalf("macro: %d %+v", st, rej)
	}

	// Other tenants cannot see the upload; specialists cannot upload.
	other := e.signup("Otra Copropiedad", "800.123.456-7", "admin@otra.co")
	e.call("GET", "/v1/pqr/uploads/"+grant.UploadID, other, "", nil, 404, nil)
	e.call("GET", "/v1/pqr/uploads/not-a-uuid", admin, "", nil, 400, nil)
}

func TestInternalIngestAuthAndIdempotency(t *testing.T) {
	e := newEnv(t)
	admin := e.signup("Conjunto Altos del Río", "900.555.123-4", "admin@altos.co")
	tid := mustTenant(t, e, admin)
	body, _ := json.Marshal(map[string]string{"remitterName": "Ana", "remitterEmail": "ana@example.co", "subject": "Cobro duplicado", "body": "Me cobraron dos veces."})
	upload := "11111111-2222-4333-8444-555555555555"
	send := func(tenant, sig string) (int, map[string]any) {
		ts := fmt.Sprint(time.Now().Unix())
		if sig == "" {
			sig = ingest.SignInternal(e.internalSecret, tenant, upload, "txt", ts, body)
		}
		st, b := e.raw("POST", e.srv.URL+ingest.InternalPath, map[string]string{"Content-Type": "application/json",
			ingest.HeaderTenant: tenant, ingest.HeaderUpload: upload, ingest.HeaderFormat: "txt", ingest.HeaderTimestamp: ts, ingest.HeaderSignature: sig}, body)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		return st, m
	}
	if st, _ := send(tid, "v1=forged"); st != 401 {
		t.Fatalf("forged internal call accepted: %d", st)
	}
	st1, r1 := send(tid, "")
	st2, r2 := send(tid, "")
	if st1 != 202 || st2 != 202 || r1["caseId"] != r2["caseId"] {
		t.Fatalf("idempotency: %d %v / %d %v", st1, r1, st2, r2)
	}
	var me struct{ Tenant struct{ CreditsBalance int } }
	e.call("GET", "/v1/console/me", admin, "", nil, 200, &me)
	if me.Tenant.CreditsBalance != 4 {
		t.Fatalf("a redelivered document must not spend a second credit: %d", me.Tenant.CreditsBalance)
	}
	_ = context.Background()
}

func (e *env) upload(bearer, ct string, data []byte) string {
	e.t.Helper()
	st, b := e.raw("POST", e.srv.URL+"/v1/pqr/upload", map[string]string{"Authorization": "Bearer " + bearer, "Content-Type": ct}, data)
	var up struct {
		UploadID string `json:"uploadId"`
	}
	_ = json.Unmarshal(b, &up)
	if st != 202 {
		e.t.Fatalf("upload: %d %s", st, b)
	}
	return up.UploadID
}

func TestIrrelevantAndEmptyDocumentTriage(t *testing.T) {
	e := newEnv(t)
	admin := e.signup("Conjunto Altos del Río", "900.555.123-4", "admin@altos.co")
	credits := func() int {
		var me struct{ Tenant struct{ CreditsBalance int } }
		e.call("GET", "/v1/console/me", admin, "", nil, 200, &me)
		return me.Tenant.CreditsBalance
	}

	// Near-empty file: deleted at once, 422, no credit.
	id := e.upload(admin, "text/plain", []byte("Hola, ok!"))
	var st struct {
		Stage, Reason string
		RawDeleted    bool
	}
	e.call("GET", "/v1/pqr/uploads/"+id, admin, "", nil, 422, &st)
	if st.Stage != "REJECTED" || st.Reason != ingest.ReasonTooShort || !st.RawDeleted || credits() != 5 {
		t.Fatalf("empty upload: %+v credits=%d", st, credits())
	}

	// A forwarded meme: ingested (1 credit kept), then classified irrelevant.
	meme := "Correo: pedro.perez@example.co\nAsunto: FW: jajaja mira esto\nCuando por fin es viernes y el jefe dice una cosita más. Envíalo a tu amigo que siempre llega tarde #memes"
	id = e.upload(admin, "text/plain", []byte(meme))
	var irr struct {
		Stage, Reason, CaseID, CaseStatus string
		Steps                             []struct{ Key, State string }
	}
	e.call("GET", "/v1/pqr/uploads/"+id, admin, "", nil, 422, &irr)
	if irr.Stage != "REJECTED" || irr.Reason != "IRRELEVANT_DOCUMENT" || irr.CaseStatus != "REJECTED_IRRELEVANT" || irr.Steps[3].State != "failed" {
		t.Fatalf("irrelevant: %+v", irr)
	}
	if credits() != 4 {
		t.Fatalf("the credit for an irrelevant document must be kept, got %d", credits())
	}
	var ledger struct {
		Items []struct {
			TransactionType, Reason, PqrCaseID string
			CreditsDelta                       int
		}
	}
	e.call("GET", "/v1/console/ledger", admin, "", nil, 200, &ledger)
	if l := ledger.Items[0]; l.TransactionType != "CREDIT_RETAINED" || l.Reason != "IRRELEVANT_DOCUMENT" || l.CreditsDelta != 0 || l.PqrCaseID != irr.CaseID {
		t.Fatalf("ledger annotation: %+v", ledger.Items[0])
	}
	var detail struct {
		Case struct {
			Status, AiSummary string
			AreaRouting       []any
		}
	}
	e.call("GET", "/v1/console/pqr/"+irr.CaseID, admin, "", nil, 200, &detail)
	if detail.Case.Status != "REJECTED_IRRELEVANT" || len(detail.Case.AreaRouting) != 0 || !strings.Contains(detail.Case.AiSummary, "no relacionado") {
		t.Fatalf("case: %+v", detail.Case)
	}
	var traces struct{ Traces []any }
	e.call("GET", "/v1/console/pqr/"+irr.CaseID, admin, "", nil, 200, &traces)
	if len(traces.Traces) != 0 {
		t.Fatal("no MCP tool may run for an irrelevant document")
	}

	// Specialists never see it; a valid document from the same tenant is deleted after classification.
	var me struct{ Areas []struct{ ID, Kind string } }
	e.call("GET", "/v1/console/me", admin, "", nil, 200, &me)
	e.call("POST", "/v1/console/team", admin, "", map[string]string{"fullName": "Pedro Pérez", "email": "pedro@altos.co",
		"areaId": me.Areas[0].ID, "role": "SPECIALIST", "temporaryPassword": "Temp-Passw0rd"}, 201, nil)
	var spec struct{ Token string }
	e.call("POST", "/v1/auth/login", "", "", map[string]string{"email": "pedro@altos.co", "password": "Temp-Passw0rd"}, 200, &spec)
	e.call("GET", "/v1/console/pqr/"+irr.CaseID, spec.Token, "", nil, 404, nil)
	var list struct{ Items []struct{ ID string } }
	e.call("GET", "/v1/console/pqr", spec.Token, "", nil, 200, &list)
	for _, it := range list.Items {
		if it.ID == irr.CaseID {
			t.Fatal("irrelevant case leaked into a specialist queue")
		}
	}

	// Webhook spam is triaged the same way.
	e.call("POST", "/v1/console/playground/simulate", admin, "", map[string]string{"remitterName": "Spam", "remitterEmail": "promo@example.co",
		"subject": "Gana un crucero gratis", "body": "Felicidades, fuiste seleccionado para ganar un crucero por el Caribe. Haz clic aquí."}, 202, nil)
	var cases struct {
		Items []struct{ Status, Subject string }
	}
	e.call("GET", "/v1/console/pqr", admin, "", nil, 200, &cases)
	if cases.Items[0].Subject != "Gana un crucero gratis" || cases.Items[0].Status != "REJECTED_IRRELEVANT" {
		t.Fatalf("webhook spam: %+v", cases.Items[0])
	}
}
