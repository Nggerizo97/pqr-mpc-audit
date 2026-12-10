#!/usr/bin/env bash
# Local E2E: sign-up -> API key -> ingest -> MCP investigation -> RBAC specialist -> 402 -> signed top-up -> approve -> audit.
# Runs fully offline against the Go local server (USE_LOCAL_MOCKS=true). No AWS credentials needed.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PORT="${E2E_PORT:-8089}"
BASE="http://127.0.0.1:${PORT}"
DATA_DIR="$(mktemp -d)"
SECRET="e2e_webhook_secret_$(date +%s)"
BIN="${DATA_DIR}/local-server"
PASS=0
FAIL=0

for bin in curl jq openssl go; do
  command -v "$bin" >/dev/null || { echo "missing dependency: $bin"; exit 2; }
done

cleanup() {
  [[ -n "${SERVER_PID:-}" ]] && kill "$SERVER_PID" 2>/dev/null || true
  [[ "${KEEP_DATA:-0}" == "1" ]] && echo "data kept in $DATA_DIR" || rm -rf "$DATA_DIR"
}
trap cleanup EXIT

ok()   { PASS=$((PASS+1)); printf '  \033[32m✔\033[0m %s\n' "$1"; }
fail() { FAIL=$((FAIL+1)); printf '  \033[31m✘\033[0m %s\n' "$1"; }
check() { if [[ "$2" == "$3" ]]; then ok "$1 ($2)"; else fail "$1: got '$2' want '$3'"; fi; }

echo "▶ building local server"
(cd "$ROOT/backend-go" && go build -o "$BIN" ./cmd/local-server)

echo "▶ starting local server on $BASE (data: $DATA_DIR)"
PORT="$PORT" LOCAL_DATA_DIR="$DATA_DIR" USE_LOCAL_MOCKS=true BILLING_WEBHOOK_SECRET="$SECRET" SANDBOX_ENABLED=false \
  "$BIN" >"$DATA_DIR/server.log" 2>&1 &
SERVER_PID=$!
for _ in $(seq 1 50); do curl -fs "$BASE/healthz" >/dev/null 2>&1 && break; sleep 0.1; done
curl -fs "$BASE/healthz" >/dev/null || { cat "$DATA_DIR/server.log"; echo "server did not start"; exit 1; }

# req METHOD PATH [JSON] -> sets STATUS and BODY
req() {
  local method=$1 path=$2 data=${3:-}
  local args=(-s -o "$DATA_DIR/body" -w '%{http_code}' -X "$method" "$BASE$path" -H 'Content-Type: application/json')
  [[ -n "${TOKEN:-}" ]] && args+=(-H "Authorization: Bearer $TOKEN")
  [[ -n "${APIKEY_HDR:-}" ]] && args+=(-H "X-API-Key: $APIKEY_HDR")
  [[ -n "$data" ]] && args+=(--data-binary "$data")
  STATUS=$(curl "${args[@]}")
  BODY=$(cat "$DATA_DIR/body")
}

echo "▶ 1. company sign-up (tenant + ADMIN user)"
SIGNUP='{"companyName":"Administración Conjunto Altos del Río","nitOrTaxId":"900.555.123-4","fullName":"Laura Méndez","email":"admin@altosdelrio.co","password":"Str0ng-Passw0rd"}'
req POST /v1/auth/signup "$SIGNUP"
check "signup returns 201" "$STATUS" "201"
ADMIN_TOKEN=$(jq -r .token <<<"$BODY")
TENANT_ID=$(jq -r .tenant.id <<<"$BODY")
check "admin role" "$(jq -r .user.role <<<"$BODY")" "ADMIN"
check "admin email masked" "$(jq -r .user.emailMasked <<<"$BODY")" "a***n@a**********.co"
check "trial credit balance" "$(jq -r .tenant.creditsBalance <<<"$BODY")" "5"
check "default areas provisioned" "$(jq '.areas | length' <<<"$BODY")" "3"
MAINT_AREA=$(jq -r '.areas[] | select(.kind=="MAINTENANCE") | .id' <<<"$BODY")
req POST /v1/auth/signup "$(jq -c '.email="otro@x.co"' <<<"$SIGNUP")"
check "duplicate NIT rejected" "$(jq -r .error.code <<<"$BODY")" "nit_taken"
req POST /v1/auth/login '{"email":"admin@altosdelrio.co","password":"wrong-password"}'
check "wrong password rejected" "$STATUS" "401"

echo "▶ 2. mint an API key (raw value shown once)"
TOKEN=$ADMIN_TOKEN
req POST /v1/console/apikeys '{"label":"Formulario web"}'
check "key minted" "$STATUS" "201"
API_KEY=$(jq -r .rawApiKey <<<"$BODY")
req GET /v1/console/apikeys
grep -q "$API_KEY" <<<"$BODY" && fail "key list exposes raw key" || ok "key list shows prefix only"

echo "▶ 3. ingest a multi-area PQR via webhook"
PQR='{"remitterName":"Ana María Gómez","remitterEmail":"ana.gomez@example.co","customerRef":"APT-1204","subject":"Doble cobro de administración y filtración en el techo","body":"Buenos días. Me cobraron dos veces la cuota de administración de octubre (factura duplicada) y además hay una filtración en el techo de la habitación principal desde las lluvias. Solicito el reembolso del cobro duplicado y la reparación por garantía."}'
TOKEN=""; APIKEY_HDR="sk_test_invalid"
req POST /v1/pqr/ingest "$PQR"
check "invalid API key rejected" "$STATUS" "401"
APIKEY_HDR="$API_KEY"
req POST /v1/pqr/ingest "$PQR"
check "ingest accepted" "$STATUS" "202"
CASE_ID=$(jq -r .caseId <<<"$BODY")
check "credits remaining after ingest" "$(jq -r .creditsRemaining <<<"$BODY")" "4"
APIKEY_HDR=""; TOKEN=$ADMIN_TOKEN

echo "▶ 4. wait for the MCP agent worker"
for _ in $(seq 1 50); do
  req GET "/v1/console/pqr/$CASE_ID"
  [[ "$(jq -r .case.status <<<"$BODY")" == "READY_FOR_REVIEW" ]] && break
  sleep 0.2
done
check "case status" "$(jq -r .case.status <<<"$BODY")" "READY_FOR_REVIEW"
check "legal type" "$(jq -r .case.legalType <<<"$BODY")" "RECLAMO"
check "routed to 2 areas" "$(jq '.case.areaRouting | length' <<<"$BODY")" "2"
check "routing weights sum to 100" "$(jq '[.case.areaRouting[].weight] | add' <<<"$BODY")" "100"
check "primary area is billing" "$(jq -r '.case.areaRouting[0].area' <<<"$BODY")" "Facturación y Cartera"
check "legal SLA (Ley 1755) in business days" "$(jq -r .case.slaBusinessDays <<<"$BODY")" "15"
[[ "$(jq -r .case.slaDeadline <<<"$BODY")" =~ T23:59:59-05:00$ ]] && ok "deadline is end of business day in Bogotá" || fail "deadline format"
for tool in consultar_estado_cartera calcular_dias_habiles_co verificar_garantia_inmueble calcular_ajuste_tarifa; do
  check "MCP trace $tool" "$(jq -r --arg t "$tool" '[.traces[] | select(.toolName==$t)][0].status' <<<"$BODY")" "SUCCESS"
done
grep -q "nota crédito" <<<"$(jq -r .case.draftResponse <<<"$BODY")" && ok "draft cites MCP evidence (nota crédito)" || fail "draft missing MCP evidence"
check "remitter email masked in console" "$(jq -r .case.remitterEmailMasked <<<"$BODY")" "a***z@e******.co"

echo "▶ 5. PII encrypted at rest"
grep -q "ana.gomez@example.co" "$DATA_DIR/db.json" && fail "raw remitter email found in db.json" || ok "no raw remitter email in db.json"
grep -q "Ana María Gómez" "$DATA_DIR/db.json" && fail "raw remitter name found in db.json" || ok "no raw remitter name in db.json"
grep -q "admin@altosdelrio.co" "$DATA_DIR/db.json" && fail "raw user email found in db.json" || ok "no raw user email in db.json"
grep -q '"remitterEmailEnc": "enc:v1:' "$DATA_DIR/db.json" && ok "remitter email stored as enc:v1 blob" || fail "ciphertext missing"

echo "▶ 6. RBAC: invite a maintenance SPECIALIST"
req POST /v1/console/team "$(jq -cn --arg a "$MAINT_AREA" '{fullName:"Pedro Pérez",email:"pedro@altosdelrio.co",areaId:$a,role:"SPECIALIST",temporaryPassword:"Temp-Passw0rd"}')"
check "specialist invited" "$STATUS" "201"
TOKEN=""
req POST /v1/auth/login '{"email":"pedro@altosdelrio.co","password":"Temp-Passw0rd"}'
check "specialist signs in" "$STATUS" "200"
SPEC_TOKEN=$(jq -r .token <<<"$BODY")
TOKEN=$SPEC_TOKEN
req GET /v1/console/pqr
check "specialist sees the case routed to maintenance" "$(jq -r '.items[0].id' <<<"$BODY")" "$CASE_ID"
for path in /v1/console/apikeys /v1/console/team /v1/console/audit /v1/console/ledger; do
  req GET "$path"
  check "specialist blocked from $path" "$STATUS" "403"
done
req GET /v1/console/me
check "specialist cannot see credits" "$(jq -r '.tenant.creditsBalance // "hidden"' <<<"$BODY")" "hidden"

echo "▶ 7. security: malicious PDF"
EVIL=$(printf '%%PDF-1.7\n1 0 obj << /OpenAction << /S /JavaScript /JS (app.alert(1)) >> >> endobj' | base64 | tr -d '\n')
TOKEN=""; APIKEY_HDR="$API_KEY"
req POST /v1/pqr/ingest "$(jq -c --arg b "$EVIL" '. + {attachments:[{filename:"soporte.pdf",contentType:"application/pdf",contentBase64:$b}]}' <<<"$PQR")"
check "malicious PDF -> 422" "$STATUS" "422"
check "case flagged REJECTED_SECURITY" "$(jq -r .result.status <<<"$BODY")" "REJECTED_SECURITY"

echo "▶ 8. exhaust credits -> HTTP 402"
for _ in 1 2 3; do req POST /v1/pqr/ingest "$PQR"; done
check "last trial credit consumed" "$(jq -r .creditsRemaining <<<"$BODY")" "0"
req POST /v1/pqr/ingest "$PQR"
check "no credits -> 402 Payment Required" "$STATUS" "402"
APIKEY_HDR=""; TOKEN=$ADMIN_TOKEN

echo "▶ 9. signed payment gateway webhook (+50 credits, idempotent)"
EVENT=$(jq -cn --arg t "$TENANT_ID" '{event:"transaction.updated",gateway:"WOMPI_SIM",reference:"E2E-REF-0001",status:"APPROVED",tenantId:$t,credits:50,amountUsd:25}')
SIG="sha256=$(printf '%s' "$EVENT" | openssl dgst -sha256 -hmac "$SECRET" -hex | awk '{print $NF}')"
STATUS=$(curl -s -o "$DATA_DIR/body" -w '%{http_code}' -X POST "$BASE/v1/billing/webhook/simulate" -H "X-Signature: sha256=forged" --data-binary "$EVENT")
check "forged signature rejected" "$STATUS" "401"
for _ in 1 2; do
  STATUS=$(curl -s -o "$DATA_DIR/body" -w '%{http_code}' -X POST "$BASE/v1/billing/webhook/simulate" -H "X-Signature: $SIG" --data-binary "$EVENT")
done
check "replayed webhook acknowledged as duplicate" "$(jq -r .duplicate "$DATA_DIR/body")" "true"
req GET /v1/console/me
check "balance after top-up" "$(jq -r .tenant.creditsBalance <<<"$BODY")" "50"
check "plan upgraded" "$(jq -r .tenant.plan <<<"$BODY")" "PAYG"
TOKEN=""; APIKEY_HDR="$API_KEY"
req POST /v1/pqr/ingest "$PQR"
check "ingest works again after top-up" "$STATUS" "202"
APIKEY_HDR=""

echo "▶ 10. specialist approves -> dual email (PII decrypted only at dispatch)"
TOKEN=$SPEC_TOKEN
req POST "/v1/pqr/$CASE_ID/approve" '{"finalResponse":""}'
check "approve & send" "$STATUS" "200"
check "case awaits the petitioner's conformity" "$(jq -r .case.status <<<"$BODY")" "PROPOSED_RESOLUTION"
[[ -n "$(jq -r '.case.conformityDeadline // empty' <<<"$BODY")" ]] && ok "5-business-day conformity window opened" || fail "no conformity deadline"
RADICADO=$(jq -r .case.radicadoNumber <<<"$BODY")
check "notification sent" "$(jq -r .notification.status <<<"$BODY")" "SENT"
check "dual email sent" "$(jq '.notification.emails | length' <<<"$BODY")" "2"
check "remitter recipient masked in response" "$(jq -r '.notification.emails[] | select(.kind=="REMITTER_RESPONSE") | .toMasked[0]' <<<"$BODY")" "a***z@e******.co"
SUBJECT=$(jq -r '.notification.emails[] | select(.kind=="SPECIALIST_AUDIT") | .subject' <<<"$BODY")
[[ "$SUBJECT" == *"respuesta propuesta"*"Especialista (ID: usr_"* && "$SUBJECT" != *"@"* ]] && ok "audit subject has no email ($SUBJECT)" || fail "audit subject: $SUBJECT"
grep -q "ana.gomez@example.co\|pedro@altosdelrio.co" "$DATA_DIR/outbox.jsonl" && fail "raw email in outbox" || ok "outbox log holds masked recipients only"
AUDIT_KEY=$(jq -r .case.auditReportKey <<<"$BODY")
[[ -f "$DATA_DIR/blobs/$AUDIT_KEY" ]] && ok "audit report archived" || fail "audit report missing"
req POST "/v1/pqr/$CASE_ID/approve" '{"finalResponse":""}'
check "double approval blocked" "$STATUS" "409"
TOKEN=""; req POST "/v1/pqr/$CASE_ID/approve" '{"finalResponse":""}'
check "approval without session rejected" "$STATUS" "401"

echo "▶ 10b. conformity window: objection -> second review -> closure (public endpoints, no session)"
RESP_MAIL=$(grep '"kind":"REMITTER_RESPONSE"' "$DATA_DIR/outbox.jsonl" | tail -1)
FB_TOKEN=$(jq -r .text <<<"$RESP_MAIL" | grep -o 'token=[^&[:space:]]*' | head -1 | cut -d= -f2- | python3 -c 'import sys,urllib.parse;print(urllib.parse.unquote(sys.stdin.read().strip()))')
[[ -n "$FB_TOKEN" ]] && ok "response email carries a signed follow-up link" || fail "no follow-up token in the response email"
[[ "$(jq -r .html <<<"$RESP_MAIL")" == *"<html"* ]] && ok "response email has an HTML part" || fail "no HTML part"
jq -r .text <<<"$RESP_MAIL" | grep -q '\*\*' && fail "raw ** in the plain-text email" || ok "plain-text email has no raw Markdown"
TOKEN=""
req GET "/public/cases/lookup?radicado=$RADICADO&token=$FB_TOKEN"
check "public lookup by email link" "$STATUS" "200"
check "public view status" "$(jq -r .case.status <<<"$BODY")" "PROPOSED_RESOLUTION"
[[ "$(jq -r '.case.aiSummary, .case.draftResponse, .case.areaRouting // empty' <<<"$BODY" | tr -d 'null\n')" == "" ]] && ok "public view hides internal fields" || fail "public view leaked internal fields"
req POST "/public/cases/PQR-1999-00001/feedback" "$(jq -cn --arg t "$FB_TOKEN" '{token:$t,action:"CONFIRM"}')"
check "token bound to its radicado" "$STATUS" "401"
req POST "/public/cases/$RADICADO/feedback" "$(jq -cn --arg t "$FB_TOKEN" '{token:$t,action:"OBJECT",reason:"El reembolso no ha llegado y el parqueadero sigue inundado cuando llueve."}')"
check "petitioner objects within the window" "$(jq -r .case.status <<<"$BODY")" "OBJECTED"
TOKEN=$SPEC_TOKEN
req POST "/v1/console/pqr/$CASE_ID/finalize" '{}'
check "closure blocked until the second review" "$(jq -r .error.code <<<"$BODY")" "second_review_required"
for _ in $(seq 1 30); do req GET "/v1/console/pqr/$CASE_ID"; [[ "$(jq -r '.case.objectionReview // empty' <<<"$BODY")" != "" ]] && break; sleep 0.1; done
check "objection reviewed against the prior response" "$(jq -r '.case.objectionReview.unresolvedPoints | length > 0' <<<"$BODY")" "true"
check "reopen count" "$(jq -r .case.reopenCount <<<"$BODY")" "1"
grep -q '"kind":"SPECIALIST_OBJECTION"' "$DATA_DIR/outbox.jsonl" && ok "department alerted of the objection" || fail "no objection alert"
req POST "/v1/console/pqr/$CASE_ID/second-review" '{"response":"Respetado(a) [[REMITENTE]]: **Segunda revisión.** El reembolso se giró el 5 de diciembre y el parqueadero se impermeabilizará la próxima semana."}'
check "second review closes the case" "$(jq -r .case.status <<<"$BODY")" "CLOSED_CONFIRMED"
check "closure reason" "$(jq -r .case.closureReason <<<"$BODY")" "SECOND_REVIEW"

echo "▶ 10c. anonymous PQR (no email): radicado + PIN, no petitioner email, public lookup"
TOKEN=""; APIKEY_HDR="$API_KEY"
req POST /v1/pqr/ingest '{"isAnonymous":true,"subject":"Ruido en el salón comunal","body":"Fiestas todos los sábados hasta la madrugada; solicito que se aplique el manual de convivencia."}'
check "anonymous PQR accepted" "$STATUS" "202"
ANON_RAD=$(jq -r .radicadoNumber <<<"$BODY"); ANON_PIN=$(jq -r .lookupPin <<<"$BODY"); ANON_ID=$(jq -r .caseId <<<"$BODY")
[[ "$ANON_PIN" =~ ^[A-Z2-9]{6}$ ]] && ok "6-character lookup PIN issued" || fail "bad PIN: $ANON_PIN"
APIKEY_HDR=""
req GET "/public/cases/lookup?radicado=$ANON_RAD&pin=$(tr 'A-Z' 'a-z' <<<"$ANON_PIN")"
check "lookup by radicado + PIN" "$STATUS" "200"
req GET "/public/cases/lookup?radicado=$ANON_RAD&pin=ZZZZZZ"
check "wrong PIN refused" "$STATUS" "404"
TOKEN=$ADMIN_TOKEN
for _ in $(seq 1 30); do req GET "/v1/console/pqr/$ANON_ID"; [[ "$(jq -r .case.status <<<"$BODY")" == "READY_FOR_REVIEW" ]] && break; sleep 0.1; done
req POST "/v1/pqr/$ANON_ID/approve" '{"finalResponse":"Respetado(a) peticionario(a): se aplicará el manual de convivencia y se restringe el horario del salón comunal."}'
check "anonymous approval does not fail delivery" "$(jq -r .notification.status <<<"$BODY")" "SENT"
check "no petitioner email attempted" "$(jq '[.notification.emails[] | select(.kind=="REMITTER_RESPONSE")] | length' <<<"$BODY")" "0"
grep -q "ANONYMOUS_SKIP_REMITTER_EMAIL" "$DATA_DIR/server.log" && ok "notice=ANONYMOUS_SKIP_REMITTER_EMAIL logged" || fail "skip not logged"
TOKEN=""
req GET "/public/cases/lookup?radicado=$ANON_RAD&pin=$ANON_PIN"
[[ "$(jq -r .case.response <<<"$BODY")" == *"manual de convivencia"* ]] && ok "response published on the lookup page" || fail "response not on the lookup page"
TOKEN=$ADMIN_TOKEN

echo "▶ 11. document inbox: .docx via presigned PUT and .xlsx via direct upload"
python3 - "$DATA_DIR" <<'PY'
import sys, zipfile
d = sys.argv[1]
paras = ["Asunto: Filtración en el techo y cobro duplicado", "Nombre: Jorge Restrepo", "Correo: jorge.restrepo@example.co",
         "Unidad: APT-1501", "Detalle: Desde noviembre hay una filtración en el techo del baño y me cobraron dos veces la cuota de administración."]
body = "".join(f"<w:p><w:r><w:t>{p}</w:t></w:r></w:p>" for p in paras)
with zipfile.ZipFile(f"{d}/queja.docx", "w", zipfile.ZIP_DEFLATED) as z:
    z.writestr("[Content_Types].xml", "<Types xmlns='http://schemas.openxmlformats.org/package/2006/content-types'/>")
    z.writestr("word/document.xml", f"<?xml version='1.0' encoding='UTF-8'?><w:document xmlns:w='http://schemas.openxmlformats.org/wordprocessingml/2006/main'><w:body>{body}</w:body></w:document>")
rows = [["Correo", "carlos.rojas@example.co"], ["Nombre", "Carlos Rojas"], ["Unidad", "APT-0803"],
        ["Asunto", "Disputa de cobro de intereses de mora"], ["Detalle", "Solicito revisar el cobro de octubre por 430000 COP."]]
shared = sorted({v for r in rows for v in r})
idx = {v: i for i, v in enumerate(shared)}
sheet = "".join("<row>" + "".join(f"<c t='s'><v>{idx[v]}</v></c>" for v in r) + "</row>" for r in rows)
with zipfile.ZipFile(f"{d}/disputa.xlsx", "w", zipfile.ZIP_DEFLATED) as z:
    z.writestr("[Content_Types].xml", "<Types xmlns='http://schemas.openxmlformats.org/package/2006/content-types'/>")
    z.writestr("xl/workbook.xml", "<workbook xmlns='http://schemas.openxmlformats.org/spreadsheetml/2006/main'/>")
    z.writestr("xl/sharedStrings.xml", "<sst xmlns='http://schemas.openxmlformats.org/spreadsheetml/2006/main'>" + "".join(f"<si><t>{v}</t></si>" for v in shared) + "</sst>")
    z.writestr("xl/worksheets/sheet1.xml", f"<worksheet xmlns='http://schemas.openxmlformats.org/spreadsheetml/2006/main'><sheetData>{sheet}</sheetData></worksheet>")
with zipfile.ZipFile(f"{d}/macro.docx", "w") as z:
    z.writestr("word/document.xml", "<w:document/>")
    z.writestr("word/vbaProject.bin", "Attribute VB_Name")
PY
DOCX_TYPE="application/vnd.openxmlformats-officedocument.wordprocessingml.document"
XLSX_TYPE="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
TOKEN=$ADMIN_TOKEN
DOCX_SIZE=$(wc -c <"$DATA_DIR/queja.docx" | tr -d ' ')
req POST /v1/pqr/upload-url "$(jq -cn --arg t "$DOCX_TYPE" --argjson n "$DOCX_SIZE" '{filename:"queja.docx",contentType:$t,contentLength:$n}')"
check "presigned upload URL issued" "$STATUS" "201"
DOCX_ID=$(jq -r .uploadId <<<"$BODY"); PUT_URL=$(jq -r .upload.url <<<"$BODY")
check "upload URL expires in 60 s" "$(jq -r .expiresInSeconds <<<"$BODY")" "60"
STATUS=$(curl -s -o /dev/null -w '%{http_code}' -X PUT "$PUT_URL" -H "Content-Type: text/plain" --data-binary @"$DATA_DIR/queja.docx")
check "PUT with a different Content-Type is refused" "$STATUS" "403"
STATUS=$(curl -s -o /dev/null -w '%{http_code}' -X PUT "$PUT_URL" -H "Content-Type: $DOCX_TYPE" --data-binary @"$DATA_DIR/queja.docx")
check "docx uploaded to the inbox" "$STATUS" "200"
upload_status() {
  for _ in $(seq 1 50); do
    req GET "/v1/pqr/uploads/$1"
    [[ "$(jq -r .stage <<<"$BODY")" =~ ^(INVESTIGATED|REJECTED)$ ]] && break
    sleep 0.2
  done
}
upload_status "$DOCX_ID"
check "docx pipeline reached MCP investigation" "$(jq -r .stage <<<"$BODY")" "INVESTIGATED"
check "docx detected by magic bytes" "$(jq -r .format <<<"$BODY")" "docx"
DOCX_CASE=$(jq -r .caseId <<<"$BODY")
req GET "/v1/console/pqr/$DOCX_CASE"
check "docx case channel" "$(jq -r .case.sourceChannel <<<"$BODY")" "document-upload"
check "docx remitter extracted and masked" "$(jq -r .case.remitterEmailMasked <<<"$BODY")" "j***o@e******.co"
grep -q "jorge.restrepo@example.co" <<<"$BODY" && fail "docx case exposes raw email" || ok "docx case exposes no raw email"

STATUS=$(curl -s -o "$DATA_DIR/body" -w '%{http_code}' -X POST "$BASE/v1/pqr/upload" -H "X-API-Key: $API_KEY" -H "Content-Type: $XLSX_TYPE" --data-binary @"$DATA_DIR/disputa.xlsx")
check "xlsx uploaded with an API key" "$STATUS" "202"
XLSX_ID=$(jq -r .uploadId "$DATA_DIR/body")
upload_status "$XLSX_ID"
check "xlsx pipeline reached MCP investigation" "$(jq -r .stage <<<"$BODY")" "INVESTIGATED"
check "xlsx detected by magic bytes" "$(jq -r .format <<<"$BODY")" "xlsx"

STATUS=$(curl -s -o "$DATA_DIR/body" -w '%{http_code}' -X POST "$BASE/v1/pqr/upload" -H "Authorization: Bearer $ADMIN_TOKEN" -H "Content-Type: $DOCX_TYPE" --data-binary @"$DATA_DIR/macro.docx")
MACRO_ID=$(jq -r .uploadId "$DATA_DIR/body")
upload_status "$MACRO_ID"
check "macro-enabled document quarantined" "$(jq -r .reason <<<"$BODY")" "OFFICE_MACROS"
printf 'MZ\x90\x00 not a document' >"$DATA_DIR/fake.docx"
STATUS=$(curl -s -o "$DATA_DIR/body" -w '%{http_code}' -X POST "$BASE/v1/pqr/upload" -H "Authorization: Bearer $ADMIN_TOKEN" -H "Content-Type: $DOCX_TYPE" --data-binary @"$DATA_DIR/fake.docx")
FAKE_ID=$(jq -r .uploadId "$DATA_DIR/body")
upload_status "$FAKE_ID"
check "executable disguised as .docx rejected" "$(jq -r .reason <<<"$BODY")" "EXECUTABLE_CONTENT"
ls "$DATA_DIR/blobs/tenants/$TENANT_ID/inbox/$DOCX_ID.upload" >/dev/null 2>&1 && fail "processed upload still in inbox" || ok "processed raw upload deleted from inbox"

echo "▶ 12. triage: near-empty file and an irrelevant 'wrong file'"
req GET /v1/console/me
CREDITS_BEFORE=$(jq -r .tenant.creditsBalance <<<"$BODY")
printf '  \n ok \n' >"$DATA_DIR/blank.txt"
STATUS=$(curl -s -o "$DATA_DIR/body" -w '%{http_code}' -X POST "$BASE/v1/pqr/upload" -H "Authorization: Bearer $ADMIN_TOKEN" -H "Content-Type: text/plain" --data-binary @"$DATA_DIR/blank.txt")
BLANK_ID=$(jq -r .uploadId "$DATA_DIR/body")
upload_status "$BLANK_ID"
check "near-empty upload answers 422" "$STATUS" "422"
check "near-empty upload reason" "$(jq -r .reason <<<"$BODY")" "TEXT_TOO_SHORT"
check "near-empty raw file deleted immediately" "$(jq -r .rawDeleted <<<"$BODY")" "true"
[[ -e "$DATA_DIR/blobs/tenants/$TENANT_ID/inbox/$BLANK_ID.upload" ]] && fail "blank file still in inbox" || ok "blank file not kept in inbox"
req GET /v1/console/me
check "no credit charged for an empty file" "$(jq -r .tenant.creditsBalance <<<"$BODY")" "$CREDITS_BEFORE"

printf 'Correo: pedro.perez@example.co\nAsunto: FW: jajaja mira esto\nCuando por fin es viernes y el jefe dice una cosita mas. Envialo a tu amigo que siempre llega tarde #memes\n' >"$DATA_DIR/meme.txt"
STATUS=$(curl -s -o "$DATA_DIR/body" -w '%{http_code}' -X POST "$BASE/v1/pqr/upload" -H "Authorization: Bearer $ADMIN_TOKEN" -H "Content-Type: text/plain" --data-binary @"$DATA_DIR/meme.txt")
MEME_ID=$(jq -r .uploadId "$DATA_DIR/body")
upload_status "$MEME_ID"
check "irrelevant upload answers 422" "$STATUS" "422"
check "irrelevant upload reason" "$(jq -r .reason <<<"$BODY")" "IRRELEVANT_DOCUMENT"
check "irrelevant case status" "$(jq -r .caseStatus <<<"$BODY")" "REJECTED_IRRELEVANT"
MEME_CASE=$(jq -r .caseId <<<"$BODY")
check "raw file quarantined for the 1-day lifecycle" "$(jq -r '."pqr-status"' "$DATA_DIR/blobs/tenants/$TENANT_ID/inbox/$MEME_ID.upload.tags.json" 2>/dev/null)" "quarantine"
req GET /v1/console/me
check "credit retained for an irrelevant document" "$(jq -r .tenant.creditsBalance <<<"$BODY")" "$((CREDITS_BEFORE - 1))"
req GET /v1/console/ledger
check "ledger records IRRELEVANT_DOCUMENT" "$(jq -r --arg c "$MEME_CASE" '[.items[] | select(.pqrCaseId==$c and .transactionType=="CREDIT_RETAINED")][0].reason' <<<"$BODY")" "IRRELEVANT_DOCUMENT"
TOKEN=$SPEC_TOKEN
req GET "/v1/console/pqr/$MEME_CASE"
check "irrelevant case hidden from specialists" "$STATUS" "404"
TOKEN=$ADMIN_TOKEN

echo "▶ 13. ledger and security audit log"
TOKEN=$ADMIN_TOKEN
req GET /v1/console/ledger
check "ledger entries (1 trial + 10 consumption + 1 top-up + 1 retained note)" "$(jq '.items | length' <<<"$BODY")" "13"
req GET /v1/console/audit
for action in WORKSPACE_CREATED USER_LOGIN API_KEY_MINTED USER_INVITED CREDITS_TOPPED_UP PQR_APPROVED; do
  check "audit log has $action" "$(jq --arg a "$action" '[.items[] | select(.action==$a)] | length > 0' <<<"$BODY")" "true"
done
grep -q "@altosdelrio.co" <<<"$BODY" && fail "audit log exposes raw emails" || ok "audit log actors are masked"

echo "▶ 14. cancel service, then delete the account (Habeas Data purge)"
TOKEN=$SPEC_TOKEN
req POST /v1/console/billing/cancel '{}'
check "specialist cannot cancel the service" "$STATUS" "403"
TOKEN=$ADMIN_TOKEN
req POST /v1/console/billing/cancel '{}'
check "admin cancels the service" "$STATUS" "200"
check "account is CANCELED" "$(jq -r .tenant.accountStatus <<<"$BODY")" "CANCELED"
TOKEN=""; APIKEY_HDR="$API_KEY"
req POST /v1/pqr/ingest "$PQR"
check "webhook refused after cancellation (keys revoked)" "$STATUS" "401"
APIKEY_HDR=""; TOKEN=$ADMIN_TOKEN
req POST /v1/console/playground/simulate "$PQR"
check "no new PQRs while canceled" "$STATUS" "403"
req GET /v1/console/pqr
check "case history still readable" "$STATUS" "200"
req GET /v1/console/ledger
check "billing ledger still readable" "$STATUS" "200"
req GET /v1/console/audit
check "SERVICE_CANCELED audited" "$(jq -r '.items[0].action' <<<"$BODY")" "SERVICE_CANCELED"

req DELETE /v1/console/account '{"confirm":"not-the-nit"}'
check "wrong confirmation refused" "$STATUS" "400"
req DELETE /v1/console/account '{"confirm":"900.555.123-4"}'
check "account deleted with the company NIT" "$STATUS" "200"
check "all users purged" "$(jq -r .report.usersDeleted <<<"$BODY")" "2"
[[ "$(jq -r .report.storageObjectsDeleted <<<"$BODY")" -ge 1 ]] && ok "stored files purged" || fail "no stored files purged"
req GET /v1/console/me
check "old session no longer works" "$STATUS" "401"
TOKEN=""
req POST /v1/auth/login '{"email":"admin@altosdelrio.co","password":"Str0ng-Passw0rd"}'
check "deleted admin cannot sign in" "$STATUS" "401"
[[ -e "$DATA_DIR/blobs/tenants/$TENANT_ID" ]] && fail "tenant files remain on disk" || ok "tenant folder removed from storage"
grep -q "$TENANT_ID" "$DATA_DIR/db.json" && fail "db.json still references the tenant id" || ok "no record references the tenant id"
grep -q "Laura Méndez\|altosdelrio" "$DATA_DIR/db.json" && fail "db.json still holds tenant PII" || ok "no tenant PII left in db.json"
grep -q '"ACCOUNT_DELETED"' "$DATA_DIR/db.json" && ok "anonymized ACCOUNT_DELETED entry appended" || fail "ACCOUNT_DELETED entry missing"
req POST /v1/auth/signup "$SIGNUP"
check "the NIT can register a new workspace" "$STATUS" "201"

echo
echo "▶ 15. server logs hold operational metadata only (Ley 1581 data minimization)"
grep -qE "ana\.gomez@example\.co|carlos\.rojas@example\.co|jorge\.restrepo@example\.co|pedro@altosdelrio\.co" "$DATA_DIR/server.log" && fail "raw petitioner/specialist email in server log" || ok "no raw email addresses in server log"
grep -q "duration_ms=" "$DATA_DIR/server.log" && ok "request log carries duration_ms" || fail "no duration_ms in request log"

echo "Result: $PASS passed, $FAIL failed"
[[ "$FAIL" -eq 0 ]]
