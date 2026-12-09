#!/usr/bin/env bash
# Local E2E: ingest -> MCP investigation -> 402 Payment Required -> signed top-up -> approve & close.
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
PORT="$PORT" LOCAL_DATA_DIR="$DATA_DIR" USE_LOCAL_MOCKS=true BILLING_WEBHOOK_SECRET="$SECRET" \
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

echo "▶ 1. sign up a tenant (Cognito PostConfirmation stand-in)"
req POST /v1/dev/signup '{"companyName":"Administración Conjunto Altos del Río","nitOrTaxId":"900.555.123-4","email":"admin@altosdelrio.co"}'
check "signup returns 201" "$STATUS" "201"
TOKEN=$(jq -r .token <<<"$BODY")
API_KEY=$(jq -r .provisioned.rawApiKey <<<"$BODY")
TENANT_ID=$(jq -r .provisioned.tenant.id <<<"$BODY")
check "raw test key prefix" "${API_KEY:0:8}" "sk_test_"

req GET /v1/console/me
check "trial credit balance" "$(jq -r .tenant.creditsBalance <<<"$BODY")" "5"
check "default areas provisioned" "$(jq '.areas | length' <<<"$BODY")" "3"

echo "▶ 2. ingest a multi-area PQR via webhook"
PQR='{"remitterName":"Ana María Gómez","remitterEmail":"ana.gomez@example.co","customerRef":"APT-1204","subject":"Doble cobro de administración y filtración en el techo","body":"Buenos días. Me cobraron dos veces la cuota de administración de octubre (factura duplicada) y además hay una filtración en el techo de la habitación principal desde las lluvias. Solicito el reembolso del cobro duplicado y la reparación por garantía."}'
TOKEN_SAVED=$TOKEN; TOKEN=""; APIKEY_HDR="sk_test_invalid"
req POST /v1/pqr/ingest "$PQR"
check "invalid API key rejected" "$STATUS" "401"
APIKEY_HDR="$API_KEY"
req POST /v1/pqr/ingest "$PQR"
check "ingest accepted" "$STATUS" "202"
CASE_ID=$(jq -r .caseId <<<"$BODY")
check "credits remaining after ingest" "$(jq -r .creditsRemaining <<<"$BODY")" "4"
APIKEY_HDR=""; TOKEN=$TOKEN_SAVED

echo "▶ 3. wait for the MCP agent worker"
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

echo "▶ 4. security: malicious PDF and prompt injection"
EVIL=$(printf '%%PDF-1.7\n1 0 obj << /OpenAction << /S /JavaScript /JS (app.alert(1)) >> >> endobj' | base64 | tr -d '\n')
TOKEN=""; APIKEY_HDR="$API_KEY"
req POST /v1/pqr/ingest "$(jq -c --arg b "$EVIL" '. + {attachments:[{filename:"soporte.pdf",contentType:"application/pdf",contentBase64:$b}]}' <<<"$PQR")"
check "malicious PDF -> 422" "$STATUS" "422"
check "case flagged REJECTED_SECURITY" "$(jq -r .result.status <<<"$BODY")" "REJECTED_SECURITY"

echo "▶ 5. exhaust credits -> HTTP 402"
for _ in 1 2 3; do req POST /v1/pqr/ingest "$PQR"; done
check "last trial credit consumed" "$(jq -r .creditsRemaining <<<"$BODY")" "0"
req POST /v1/pqr/ingest "$PQR"
check "no credits -> 402 Payment Required" "$STATUS" "402"
APIKEY_HDR=""; TOKEN=$TOKEN_SAVED

echo "▶ 6. signed payment gateway webhook (+50 credits, idempotent)"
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
APIKEY_HDR=""; TOKEN=$TOKEN_SAVED

echo "▶ 7. human approval -> dual email + audit archive"
req POST "/v1/pqr/$CASE_ID/approve" '{"finalResponse":""}'
check "approve & close" "$STATUS" "200"
check "case closed" "$(jq -r .case.status <<<"$BODY")" "CLOSED"
check "dual email sent" "$(jq '.emails | length' <<<"$BODY")" "2"
check "remitter email" "$(jq -r '.emails[] | select(.kind=="REMITTER_RESPONSE") | .to[0]' <<<"$BODY")" "ana.gomez@example.co"
AUDIT_KEY=$(jq -r .case.auditReportKey <<<"$BODY")
[[ -f "$DATA_DIR/blobs/$AUDIT_KEY" ]] && ok "audit report archived ($AUDIT_KEY)" || fail "audit report missing"
req POST "/v1/pqr/$CASE_ID/approve" '{"finalResponse":""}'
check "double approval blocked" "$STATUS" "409"
TOKEN=""; req POST "/v1/pqr/$CASE_ID/approve" '{"finalResponse":""}'
check "approval without session rejected" "$STATUS" "401"
TOKEN=$TOKEN_SAVED

req GET /v1/console/ledger
check "ledger entries (1 trial + 6 consumption + 1 top-up)" "$(jq '.items | length' <<<"$BODY")" "8"

echo
echo "Result: $PASS passed, $FAIL failed"
[[ "$FAIL" -eq 0 ]]
