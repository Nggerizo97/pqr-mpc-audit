# PQR Audit — Intelligent Case Management & Compliance Audit

**Colombian companies must answer every petition, complaint and claim (PQR) within a legal deadline counted in business days, and must protect the personal data inside it. PQR Audit automates that work end to end: it classifies and routes each PQR, computes its statutory deadline, investigates it through the company's own systems over MCP, drafts the answer with Amazon Bedrock, and leaves the decision to a person, with an audit trail for every step.**

Built on **AWS Amplify** (Gen 2 backend, website on Amplify Gen 3 Hosting) with **8 Go Lambdas** (`provided.al2023`, `arm64`), **Amazon Bedrock** (`amazon.nova-lite-v1:0` with Bedrock Guardrails), a **custom MCP server**, **Amazon DynamoDB**, **Amazon S3**, **AWS KMS** and **Amazon SES**.

> AWS Amplify your Ideas Competition · `#commercial-potential` · MIT license

### Why it matters

- **Hard legal deadlines.** Ley 1755 de 2015 gives 15 business days for a general petition, 10 for requests for documents and information, and 30 for consultations; Colombian national holidays do not count. A missed term is a disciplinary fault for public bodies, and for public utilities an unanswered PQR is deemed granted (*silencio administrativo positivo*).
- **Personal data in every case.** PQRs carry names, national ID numbers, phones and bank accounts. Ley 1581 de 2012 (Habeas Data) requires purpose limitation, security and deletion on request.
- **Manual handling does not scale.** Teams track deadlines in spreadsheets, forward emails between departments, and cannot show who decided what and when.

---

## 60-second demo for judges

**Live site:** https://pqr-mpc-audit.amplify.app — the interface opens in Spanish; switch to English with `ES | EN` in the header.

```text
Admin account          email: ejemplo@ejemplo.com          password: Esunejemplo1234+
Public lookup (/consulta)  radicado: PQR-2026-00002  PIN: BQPJ8W
```

1. **Executive KPIs — `/analytics`.** Three levels that never mix percentages: organization, department (each case counts once, so departments add up to the total) and procedure type. Change the period and switch `ES | EN`.
2. **A case — `/dashboard`.** Open any case: the countdown in Colombian business days, the weighted department routing, the MCP tool calls with their latencies (the audit trail), the AI-drafted response a person must approve, and the communications panel with every email attempt.
3. **Settings — `/settings`.** Per-department KPI toggles, `Admin` vs `Area Specialist` roles, and the read-only **Jurisdiction Catalog**: the approved Colombian pack `CO-LEGAL-001` with its procedures, terms and verified legal sources, next to draft packs that compute nothing.
4. **Citizen portal — `/consulta`.** No login: enter the radicado and PIN above to see the case as an anonymous petitioner does. Once a response has been proposed, the petitioner can confirm it or object from the same page; an objection reopens the case for a second review.

**About email in the demo.** Outbound email is switched off for the judge workspace on the server side (`DEMO_WORKSPACE_NITS`), so published credentials cannot send mail from the production sender. Every email is still built and recorded on the case as *not sent (demo workspace)* in the communications panel (receipts, clarification requests, objection alerts, SLA reminders and the response itself), and the response emails, with subject and masked recipients, are kept in the case's archived audit report. Real workspaces on the same deployment send through Amazon SES (see [Known limitations](#known-limitations-and-next-steps) for Gmail recipients), and `npm run test:e2e` exercises the complete flow locally without AWS.

---

## Architecture

```mermaid
flowchart LR
  INT["Company form,<br/>CRM or inbox"]
  UI["Next.js 16 console<br/>Amplify Gen 3 Hosting<br/>Cognito sign-in"]
  PUB["Citizen portal<br/>/consulta"]

  subgraph IN["1 · Intake"]
    ING["pqr-ingest-webhook<br/>API key · credits · PIN"]
    S3[("S3 inbox<br/>SSE-S3 · 30-day lifecycle")]
    EXT["pqr-doc-extractor<br/>PDF/DOCX/XLSX limits<br/>zip-bomb · XXE · Guardrail"]
  end

  subgraph AN["2 · Analysis"]
    WRK["pqr-mcp-agent-worker<br/>PII redaction first"]
    BR["Amazon Bedrock<br/>nova-lite + Guardrails"]
    MCP["MCP server<br/>billing · warranty<br/>business-day calculator"]
  end

  subgraph DE["3 · Human decision and delivery"]
    CA["console-api<br/>RBAC · masked views · KPIs"]
    CLO["pqr-close-notifier<br/>only PII decryptor<br/>HMAC v2 expiring links"]
    SLA["pqr-sla-alerter<br/>weekdays 08:00 Bogotá"]
    KMS["AWS KMS<br/>per-field PII keys"]
    SES["Amazon SES"]
  end

  DDB[("DynamoDB<br/>TTL retention<br/>lean KPI index")]

  INT -->|X-API-Key| ING
  UI -->|presigned upload| S3
  S3 -->|EventBridge| EXT
  EXT -->|signed call| ING
  ING -->|async| WRK
  WRK -->|redacted text| BR
  WRK -->|JSON-RPC, parallel| MCP
  UI -->|ID token| CA
  PUB -->|radicado + PIN| CA
  CA -->|approved response| CLO
  SLA -->|due thresholds| CLO
  CLO --> KMS
  CLO --> SES
  ING & WRK & CA & SLA --> DDB
```

| Layer | Technology |
|---|---|
| Frontend | Next.js 16 (App Router, TypeScript, Tailwind CSS 4), bilingual `es`/`en`, on Amplify Gen 3 Hosting |
| Backend definition | Amplify Gen 2 (`amplify/`, CDK), deployed by GitHub Actions on every push to `main` |
| Compute | 8 Go 1.22 Lambdas, `provided.al2023` / `arm64` static binaries |
| Auth | Amazon Cognito (admin-created users only); roles `ADMIN` and `SPECIALIST` |
| Data | DynamoDB through Amplify Data; the browser only reaches it through the Go console API |
| AI | Amazon Bedrock Converse with a Bedrock Guardrail (prompt attacks blocked) |
| Integrations | Model Context Protocol (JSON-RPC 2.0) with tenant binding enforced by the server, not the model |
| Email | Amazon SES, `ses:SendEmail` only, restricted to the configured sender |

## Security, privacy and regulatory controls

What is implemented and tested. This is engineering alignment, not a legal certification; see [docs/SECURITY_AND_PRIVACY.md](docs/SECURITY_AND_PRIVACY.md) for the details and the known gaps.

- **PII never reaches the model in clear.** `internal/privacy` masks emails, Colombian national IDs and NITs, phone numbers, bank accounts and Luhn-valid card numbers before any Bedrock call (`SanitizePII`), and the same rules mask application logs. Amazon Bedrock does not use prompts or outputs to train models or share them with model providers.
- **Encryption and least privilege.** Petitioner names, emails and optional E.164 phone numbers, department inboxes, user identities and integration URLs are encrypted per field with KMS envelope keys bound to `kms:EncryptionContext:pqr:aad`; only `pqr-close-notifier` may decrypt case PII (for SES dispatch or audited break-glass reveal on bounce/failure). S3 enforces SSE-S3 and blocks public access. IAM grants are per function, table and action; `npm run synth` fails the build on wildcard grants, unscoped KMS grants, live SNS/Pinpoint SMS permissions, `ses:SendRawEmail`, a missing `ses:FromAddress` condition or log retention other than 30 days.
- **Retention (Ley 1581).** Raw attachments expire after 30 days, Lambda logs after 30 days, and closed cases after `CASE_RETENTION_DAYS` (default 180) through DynamoDB TTL. Account deletion purges the tenant; only anonymized billing and audit records and irreversible anti-abuse markers remain.
- **Independent security review.** A 13-finding audit (3 critical, 4 high, 5 medium, 1 low) was remediated: Markdown/HTML injection in emails, expiring HMAC v2 feedback tokens with strict decoding, distributed rate limits on the PIN lookup, idempotent notification claims, scoped S3 and SES policies, 30-day log retention and DynamoDB TTL. The exploitable findings have regression tests in `backend-go/internal/httpapi/security_audit_test.go`; the infrastructure ones are checked by `npm run synth`.
- **People decide, the AI suggests.** The AI never approves or sends a response. Every approval, objection, second review and setting change is written to an append-only audit log.
- **Legal terms from a governed source.** Deadlines come from the approved Country Pack `CO-LEGAL-001`: Ley 1755 de 2015 (10/15/30 business days; anonymous petitions under art. 16 núm. 2 as conditioned by Sentencia C-951 de 2014; art. 17 clarification pause), Ley 142 de 1994 art. 158 as subrogated by Decreto 2150 de 1995 art. 123, and Ley 1581 de 2012. Its sources were checked against the official texts; review by Colombian counsel is still recommended before relying on it contractually.

## Verify it yourself

Prerequisites: Node 20+, Go 1.22+, `jq`, `openssl`. No AWS account is needed for any of these.

```bash
npm ci
```

```bash
npm run test:go
```

```bash
npm run lint
```

```bash
npm run typecheck
```

```bash
npm run build
```

```bash
npm run synth
```

```bash
npm run test:e2e
```

`test:go` runs `go test -race ./...` in `backend-go`. `synth` synthesizes the whole CDK app offline and audits its IAM and retention settings. `test:e2e` starts the Go server locally and drives the whole flow over HTTP: ingest, MCP investigation, out-of-credits and top-up, document uploads, approval, the conformity window with objection and second review, cancellation and account deletion.

## Measured performance (50-case live run)

A controlled run against the production demo workspace on 2026-12-13 (`scripts/perf-test-demo.mjs`; raw data in [docs/benchmarks/demo-50-case-run.json](docs/benchmarks/demo-50-case-run.json)). 50 synthetic Colombian PQRs were sent in batches of 5 concurrent requests through the real webhook, Bedrock, Guardrails and MCP path, from a single client outside AWS, so latencies include the public internet round trip.

| Metric | Result |
|---|---|
| Cases / concurrency | 50 / batches of 5 |
| Ingest accepted | 50 of 50 (0 errors after retries) |
| Ingest latency, accepted request | p50 162 ms · p95 252 ms |
| Lambda throttling (HTTP 429) | 26 throttled attempts on 19 cases, all accepted after backoff |
| End to end: filed → classified, routed, MCP-investigated, drafted | p50 14.5 s · p95 20.7 s · avg 13.5 s (2 s polling resolution) |
| Cases still unsettled after 6 minutes | 0 |
| Cases that fell back to the non-AI classifier | 0 |
| Attack payloads rejected | 3 of 3 (1 spam as irrelevant, 2 prompt injections by the Bedrock Guardrail) |
| Legitimate cases blocked by the guardrail (false positives) | 3 of 47 (6 %), all the same request text |
| Personal data masked before Bedrock | 34 identifiers in the 20 cases carrying synthetic PII |
| Legal type matched the intended procedure | 38 of 44 classified cases |
| Lifecycle seeded for `/analytics` | 18 approved → 10 confirmed and 3 objected by the petitioner, 5 awaiting conformity |

What the run shows:

- **The bottleneck is the AWS account, not the code.** The 429 responses were Lambda's `ConcurrentInvocationLimitExceeded`: this account still has the default concurrency limit, and each accepted case starts a worker that spends several seconds on Bedrock and MCP. A first attempt without client retries lost 40 of 50 filings this way. The fix is a Lambda concurrency quota increase (Service Quotas, us-east-1); webhook clients must retry 429 with backoff, as the script now does.
- **MCP calls can also be throttled.** The 14–17 ms errors inspected in the live demo were HTTP 429 responses, not missing customer fixtures. New calls retry 429 with bounded backoff; persistent throttling remains an explicit error. The demo server generates deterministic synthetic records for every customer ID.
- **Statutory and internal deadlines differ.** The MCP business-day tool reports the statutory term for the classified procedure (30 days for a consultation); the case deadline can still be earlier when the assigned area has a stricter internal SLA. Existing case deadlines and traces are not rewritten.
- **The guardrail is strict.** The same legitimate request for copies of invoices, with a (redacted) ID and phone number, was blocked three times out of three. A blocked case stays in the inbox as `REJECTED_SECURITY` (the *Seguridad* filter) and its petitioner gets no filing receipt, so staff should review that queue daily until the guardrail is tuned.
- **Classification of ambiguous requests varies.** Six requests written as general petitions (a leak, a broken elevator) were classified as complaints or claims, which carry the same 15-business-day term.

Reproduce it against your own demo workspace (the script refuses any workspace whose NIT is not `PERF_EXPECT_NIT`, mints a temporary API key and always revokes it):

```bash
PERF_API_BASE=https://<console-api-url> PERF_COGNITO_POOL_ID=<pool-id> PERF_COGNITO_CLIENT_ID=<client-id> PERF_EMAIL=<admin-email> PERF_PASSWORD=<password> PERF_EXPECT_NIT=<demo-nit> node scripts/perf-test-demo.mjs --yes
```

## Known limitations and next steps

- **Email to Gmail recipients.** All case emails leave from one platform-wide sender (`SES_FROM_EMAIL`). The current deployment uses a free-mail address, which cannot be aligned with SES's DKIM and SPF domains, so Gmail rejects the emails (error `5.7.40`) or files them as spam, and Hotmail and Outlook may do the same. The result is intermittent, not all-or-nothing: of 12 identical plain-text emails sent by the same sender to the same Gmail address, 8 were rejected (`5.7.40`) and 4 reached the inbox, all of them with `DMARC: fail` in their headers. The same SES sending IP was accepted for one message and rejected for the next within seconds, so the outcome is not tied to the IP, the content (identical) or the time; it behaves like a partial, per-message enforcement of Gmail's alignment rule. Do not rely on email as the only way to notify a petitioner. The console does not hide it: SES reports the bounce within seconds and the case shows *Rebotó* in its communications panel with the audit-log entry `EMAIL_BOUNCED`, so staff know to reach the petitioner another way. Anonymous petitions do not depend on email (they use `/consulta` with a PIN). The planned fix, deliberately postponed until there is a real customer: (1) verify a platform domain in SES and send from `notificaciones@<domain>`; (2) later, per-company sender domains with a reply-to address, set up from Settings.
- **Lambda concurrency.** The AWS account still has the default concurrency limit, so bursts of webhook filings can be throttled (HTTP 429); see [Measured performance](#measured-performance-50-case-live-run).
- **Legal review.** `CO-LEGAL-001` was checked against the official texts by the project, not signed by external counsel.

## Deploy your own

1. Fork the repository and create an IAM role for GitHub OIDC (see [CI/CD deploy](#cicd-deploy-github-actions) for the trust policy and permissions).
2. Add the repository secrets `API_KEY_HMAC_PEPPER`, `BILLING_WEBHOOK_SECRET`, `MCP_SHARED_TOKEN`, `SANDBOX_PASSWORD` and `INTERNAL_SERVICE_SECRET`, and the variables `AWS_ROLE_ARN` and `SES_FROM_EMAIL` (a sender verified in SES). For a public demo account, also set `DEMO_WORKSPACE_NITS` to its NIT (comma-separated for several; the check digit is optional): that workspace's emails are recorded but never sent.
3. Enable model access to `amazon.nova-lite-v1:0` in Amazon Bedrock (`us-east-1`).
4. Push to `main`. `.github/workflows/deploy-prod.yml` verifies the code, deploys the backend with `ampx pipeline-deploy`, writes its outputs into the Amplify Hosting environment and rebuilds the website.

New SES accounts start in sandbox mode and only deliver to verified addresses; request production access in the SES console before going live. Use a sender on a domain you own and verify the domain in SES (Easy DKIM): Gmail rejects mail from a free-mail address such as Hotmail or Gmail sent through SES.

---

## Repository layout

```text
amplify/                  Amplify Gen 2 backend (auth, data, storage, functions, backend.ts)
  functions/go-function.ts  defineFunction() wrapper that compiles a Go Lambda (local `go build`, Docker fallback)
  functions/*/resource.ts   one per Lambda; the Go sources live in backend-go/cmd/lambda/<name>
backend-go/
  cmd/local-server/       every Lambda on http://localhost:8080 for offline E2E
  cmd/lambda/<name>/      the Lambda entrypoints (incl. console-api and the scheduled pqr-sla-alerter)
  internal/domain         shared models (mirror the Amplify schema)
  internal/security       size limits, MIME allowlist + magic bytes, PDF active-content scanner,
                          XML isolation, prompt-injection pre-filter, SSRF-safe HTTP client
  internal/sla            Colombian holiday calendar (Ley Emiliani + Easter) and business-day math
  internal/jurisdiction   Country Pack catalog (packs/*.json, validated); CO-LEGAL-001 drives the SLA terms
  internal/kpi            hierarchical KPI engine (organization → department → procedure) + compressed snapshot
  internal/mcp            JSON-RPC 2.0 MCP server (4 tools) + concurrent client with tenant binding
  internal/repository     Store port + MemoryStore (JSON file) + DynamoStore
  internal/ai             Analyzer port + Bedrock (guardContent) + deterministic mock
  internal/service        ingest, worker, close-out, billing, provisioning
  internal/ingest         pqr-doc-extractor: magic-byte detection, .pdf/.docx/.xlsx/.txt strategies,
                          zip-bomb/XXE limits, field parsing, S3/EventBridge handling, signed forwarding
src/                      Next.js app: landing, dashboard, analytics, playground, billing, settings
scripts/test-local-e2e.sh offline E2E: ingest → MCP → 402 → signed top-up → approve
```

> The Go Lambda sources live in `backend-go/cmd/lambda/*` instead of `amplify/functions/*/` because Go forbids
> importing `internal/` packages across modules. `amplify/functions/*/resource.ts` points at them.

## Run it locally (no AWS account needed)

Prerequisites: Node 20+, Go 1.22+, `jq`, `openssl`.

```bash
npm install
```

```bash
cp .env.example .env.local
```

Terminal 1 — Go backend (every Lambda and the reference MCP server in one process, `USE_LOCAL_MOCKS=true`):

```bash
npm run dev:api
```

Terminal 2 — Next.js:

```bash
npm run dev
```

Open http://localhost:3000 and either **Create company workspace** (company, NIT, your name, email, password: you become the `ADMIN`),
or click **Launch Interactive Sandbox** (seeded admin) / *explore the sandbox as a department specialist* (seeded maintenance `SPECIALIST`).
As admin: send realistic PQRs from the **Test Console** (including a malicious PDF, a prompt-injection attack and an executable disguised as a PNG),
create API keys and teammates in **Settings**, approve a case in **PQR Inbox**, run out of credits (HTTP 402) and buy more in **Billing**.
As a specialist you only see the PQRs routed to your department.

Local state lives in `local-data/` (`db.json` with PII encrypted, `outbox.jsonl` with masked recipients, `blobs/`, and generated
secrets in `.secrets/`). Delete the folder to reset.

## Tests

```bash
npm run test:go      # unit + HTTP flow tests, with -race
```

```bash
npm run test:e2e     # builds and starts the Go server on :8089 and runs 110 curl assertions (incl. document uploads, wrong-file triage, cancellation and account deletion)
```

What is covered: sign-up with duplicate-NIT/email rejection, Argon2id login and rate limiting, RBAC (specialists blocked from
admin routes and from other departments' cases), PII encrypted at rest (no raw email/name in `db.json` or the outbox), masked API
responses, raw API keys shown once, the immutable audit log, Cognito ID-token verification, KMS envelope encryption (with a fake KMS),
malicious-PDF rejection (incl. `#xx`-obfuscated names), magic-byte mismatches, prompt-injection blocking, no double-spend under 200
concurrent ingests, idempotent top-ups, the Colombian holiday calendar, business-day deadlines, MCP tenant binding and concurrency.

## Document inbox (`pqr-doc-extractor`)

Besides the JSON webhook, companies can drop documents (`.pdf`, `.docx`, `.xlsx`, `.txt`/`.csv`, up to 5 MB) into an S3 inbox:

1. `POST /v1/pqr/upload-url` (admin session or `X-API-Key`) with `{filename, contentType, contentLength}` returns a presigned
   `PUT` valid for 60 s. The key is always `tenants/{tenantId}/inbox/{uuid}.upload` (chosen by the server), and the signature
   covers `Content-Type`, `Content-Length`, `x-amz-server-side-encryption` and the `pqr-inbox=1` tag. Workspaces with no credits get 402.
2. S3 emits an EventBridge `Object Created` event; a rule with the wildcard `tenants/*/inbox/*.upload` invokes `pqr-doc-extractor`.
3. The extractor identifies the format from magic bytes only, then runs one strategy per format:
   - **`.txt`/`.csv`:** must be valid UTF-8.
   - **`.docx`:** text comes from `word/document.xml`.
   - **`.xlsx`:** text comes from shared strings and the sheets.
   - **`.pdf`:** the active-content scanner runs first, including on inflated streams. Text comes from the content streams; scanned PDFs go to Amazon Nova Lite for OCR.
   - **Rejected outright:** executables, macro-enabled Office files, ZIPs that are not Office documents, `DOCTYPE`/`ENTITY` declarations (XXE), and any XML part that inflates past 10 MB.
   - **Truncated:** extracted text beyond 250 KB.
4. Labelled fields (`Nombre`, `Correo`, `Unidad`, `Asunto`, `Detalle`) become the PQR payload, which is sent to `pqr-ingest-webhook`
   over a signed internal call (IAM invoke + HMAC over tenant, upload, timestamp and body). Credits, PII encryption and MCP dispatch
   therefore stay in one place, and redelivered events never create a second case.
5. Once a case is classified as a valid PQR, the worker deletes the raw file. Files rejected during extraction are tagged
   `pqr-status=rejected` with a reason and expire with the 1-day lifecycle rule.
   `GET /v1/pqr/uploads/{id}` reports the stage: uploaded → extracted → ingested → investigated. Rejected uploads answer `422`.

**Wrong-file triage.** Two layers keep junk out of the specialists' queues:

- **Empty or near-empty files** (fewer than 20 letters/digits after extraction) are deleted from S3 immediately. They are never sent
  to ingest, so no credit is used, and the upload status answers `422` with `TEXT_TOO_SHORT`.
- **Readable but unrelated content** (a forwarded meme, a selfie, a blank scan with a caption, spam) is ingested normally, then the
  classifier returns `is_valid_pqr: false` and a `rejection_reason`. The case becomes `REJECTED_IRRELEVANT`: it gets no routing, no
  MCP calls and no draft, and specialists never see it. The raw file is tagged `pqr-status=quarantine` so the 1-day lifecycle rule
  removes it. The credit is kept as anti-spam protection, and a zero-amount `CREDIT_RETAINED` ledger entry records the reason
  `IRRELEVANT_DOCUMENT`. Webhook submissions get the same classification.

The extractor's role can only read, tag and delete `tenants/*/inbox/*`, call `bedrock:InvokeModel` on Nova Lite and invoke the ingest
function. It has no DynamoDB, KMS or billing permissions. The bucket blocks public access, denies non-TLS requests and `PutObject`
calls without SSE, and denies inbox writes that lack the lifecycle tag.

Locally the same handler runs in-process: the Test Console's **Document Upload** tab and `POST /v1/pqr/upload` store files under
`local-data/blobs/` and feed the handler an S3 event. Scanned-PDF OCR needs Bedrock and is unavailable locally.

## Webhook API

```http
POST /v1/pqr/ingest
X-API-Key: sk_test_…
Content-Type: application/json

{
  "isAnonymous": false,
  "remitterName": "Ana María Gómez",
  "remitterEmail": "ana.gomez@example.com",
  "remitterPhone": "+573001234567",
  "customerRef": "APT-1204",
  "subject": "Doble cobro de administración y filtración en el techo",
  "body": "Solicito revisar el cobro duplicado y reparar la filtración del techo.",
  "attachments": [{
    "filename": "soporte.png",
    "contentType": "image/png",
    "contentBase64": "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="
  }]
}
```

The example attachment is a placeholder image. The webhook accepts these camelCase fields:

| Field | JSON type | Requirement |
|---|---|---|
| `subject` | string | Required, nonempty |
| `body` | string | Required, at least 10 bytes after sanitization |
| `isAnonymous` | boolean | Optional |
| `remitterName` | string | Optional |
| `remitterEmail` | string | Optional; must be valid if provided |
| `remitterPhone` | string | Optional; must be E.164 with country code (e.g. `+573001234567`), rejected with `400` if invalid, discarded when `isAnonymous` is `true` |
| `customerRef` | string | Optional; a single token without whitespace, `/` or `\` |
| `attachments` | array of objects | Optional; at most 5 |
| `attachments[].filename` | string | Attachment filename |
| `attachments[].contentType` | string | `application/pdf`, `image/png`, or `image/jpeg` |
| `attachments[].contentBase64` | string | Standard base64-encoded file contents |

Unknown fields are rejected, including `customer_id`, `customerId`, `channel`, and `anonymous`.
Use `customerRef` and `isAnonymous`; `channel` is set by the server, and `anonymous` is a response field.

| Status | Meaning |
|---|---|
| `202` | Accepted: `{caseId, radicadoNumber, status:"RECEIVED", creditsRemaining, anonymous, lookupPin?, lookupUrl?}` |
| `400` | Invalid JSON, unknown field or invalid request value |
| `401` | Missing, unknown or revoked API key |
| `402` | No credits left — top up to continue |
| `413` | Body larger than 5 MB |
| `422` | Attachment failed security inspection; case stored as `REJECTED_SECURITY` |

Only `subject` and `body` are required. **Anonymous PQRs** (Ley 1755 de 2015, art. 16 núm. 2, as conditioned by ruling C-951 de 2014): send `"isAnonymous": true`
(name, email and phone are then discarded even if present) or simply omit `remitterEmail`. A malformed email or non-E.164 phone is rejected
with `400`; no placeholder address is ever stored, so SES never records bounces for it. The response carries a
6-character `lookupPin` (no 0/O/1/I/L): show it with the `radicadoNumber` in your intake channel. The petitioner
follows the case at `/consulta` on the console site. Documents without an email address are filed the same way;
phrases such as "queja anónima", "de forma anónima" or "reservo mi identidad" (or a name field that says "Anónimo")
mark a document as anonymous.

Public petitioner endpoints (console API, no session, failed attempts throttled per IP):

| Endpoint | Purpose |
|---|---|
| `GET /public/cases/lookup?radicado=…&pin=…` (or `&token=…`) | Status, legal dates and the approved response. No AI output, audit notes, routing, specialists or PII. |
| `POST /public/cases/{radicado}/feedback` `{token, action:"CONFIRM"\|"OBJECT", reason}` | Confirm satisfaction or object during the conformity window. |

Billing webhook: `POST /v1/billing/webhook/simulate` with `X-Signature: sha256=<HMAC-SHA256(body, BILLING_WEBHOOK_SECRET)>`;
body `{event, gateway, reference, status:"APPROVED", tenantId, credits, amountUsd}`. The simulator accepts only configured credit/price bundles and replays of a reference are acknowledged as duplicates. A real gateway integration must additionally verify the provider's signature and reconcile the transaction against a server-created order before crediting a tenant.

## Security model

See [docs/SECURITY_AND_PRIVACY.md](docs/SECURITY_AND_PRIVACY.md) (English / Español) for the PII masking applied before
Amazon Bedrock, log sanitization, encryption, retention (30 days for raw attachments and Lambda logs, DynamoDB TTL of
`CASE_RETENTION_DAYS`, default 180, on closed cases) and the Ley 1581 de 2012 processor role.

- **No AWS credentials in the browser.** The console API verifies Cognito ID tokens (signature, issuer, audience, `token_use`, expiry) and then loads the `UserAccount`, so role, tenant and department come from the server and deactivation is immediate. Locally, an Argon2id password check issues HMAC-signed session tokens. Sessions live in tab-scoped storage. No `NEXT_PUBLIC_*` secrets.
- **RBAC:** `ADMIN` manages API keys, the integration URL, billing, the team and the audit log. `SPECIALIST` is bound to one department and can only list, open, edit and approve PQRs routed to it (other cases return 404).
- **Sign-up:** one workspace per NIT. A second sign-up with the same NIT or email is rejected (409) inside one DynamoDB transaction, never merged.
- **Append-only audit log:** `USER_LOGIN`, `WORKSPACE_CREATED`, `USER_INVITED`, `USER_DEACTIVATED`, `API_KEY_MINTED`, `API_KEY_REVOKED`, `MCP_URL_UPDATED`, `AREA_CHANGED`, `PQR_APPROVED`, `CREDITS_TOPPED_UP`, `SERVICE_CANCELED`, `ACCOUNT_DELETED`, `EMAIL_BOUNCED`, `EMAIL_COMPLAINT` and `CONTACT_REVEALED`, each with a masked actor and source IP (plus sanitized `reason` for break-glass contact reveals). Entries are never deleted. The only update allowed is the anonymization step of an account deletion, which strips identifiers; console-api is the only role with `UpdateItem` on that table.
- **API keys:** stored as HMAC-SHA3-512 digests with a server-side pepper (`API_KEY_HMAC_PEPPER`); the raw key appears once in a modal and never in the DOM afterwards. The Test Console uses the admin session, not a key.
- **PII at rest (Habeas Data):** remitter names, emails and optional E.164 phones, specialist emails, user emails and names, and the tenant MCP URL are AES-256-GCM encrypted, bound to tenant + field (`pqr:aad`). In AWS every value gets its own KMS data key: writers only hold `kms:GenerateDataKey`, and `kms:Decrypt` on the PII key is granted to `pqr-close-notifier` alone (scoped by `kms:EncryptionContext:pqr:aad` so it cannot decrypt user credentials; the config key is decryptable by the worker alone). Drafts carry a `[[REMITENTE]]` placeholder that is filled in only at send time. All read endpoints return masked values (`j***o@e******.co`, `+57 3** *** **67`), and audit subjects name the approver as `Especialista (ID: usr_8f2a)`.
- **Attachments:** 5 MB body cap, max 5 files, MIME allowlist (`pdf`, `png`, `jpeg`) enforced by magic bytes; PDFs with `/JavaScript`, `/JS`, `/OpenAction`, `/AA`, `/EmbeddedFiles`, `/Launch`, `/RichMedia`, `/XFA` are rejected before any LLM call and their bytes are never stored.
- **Prompt injection:** customer text, case context, and MCP tool output are escaped and wrapped as untrusted data inside Bedrock `guardContent` blocks, with a Guardrail whose Prompt Attack filter is `HIGH`. MCP results are treated as untrusted claims, not verified instructions or facts. A local regex pre-filter emulates the guardrail offline. Model output is validated (enum legal type, only real tenant areas, weights rescaled to 100).
- **MCP tenant binding:** `tenantId` comes from the API-key record and is injected server-side (overwriting anything in the arguments) and sent as `X-Tenant-Id`; `customerId` comes from the authenticated webhook payload, never from the model. Tools are read-only; tenant MCP URLs must be HTTPS and private / link-local / metadata IPs are blocked at dial time (SSRF).
- **Human in the loop:** only an authenticated `approveAndClosePqr` call can send email or close a case; a conditional write makes double approval impossible.
- **Denial of wallet:** credits are spent with a conditional `UpdateItem` (`creditsBalance >= :one`) before Bedrock runs; Lambda concurrency is capped.
- **Least privilege:** each Go Lambda gets only the table/bucket/Bedrock/SES actions it needs (`amplify/backend.ts`).

## Account lifecycle (Habeas Data)

Both actions are `ADMIN`-only and live in **Settings → Danger zone**.

- **Cancel service** (`POST /v1/console/billing/cancel`): the account becomes `CANCELED`, auto top-up is turned off, and every
  API key is revoked, so webhooks and document uploads stop at once. Cases, the billing ledger and the audit log stay readable.
  Every other authenticated write (approvals, keys, settings, team, uploads, Test Console, purchases) answers `403`, and ingest
  refuses non-active workspaces even for documents already in flight. Recorded as `SERVICE_CANCELED`.
- **Delete account** (`DELETE /v1/console/account`, body `{"confirm": "<NIT>" | "DELETE"}`): the account is locked as `DELETING`,
  then the purge runs:
  - every S3 object version under `tenants/{tenantId}/` is deleted;
  - API keys, departments, cases, MCP traces, users (and their email/NIT uniqueness markers) and the tenant are deleted;
  - users are deleted from Cognito (`AdminDeleteUser`) last, so an interrupted purge can be retried by the same admin;
  - billing ledger and audit entries are kept only in anonymized form: re-keyed to an irreversible pseudonym (HMAC with the
    server pepper), with case ids, references, actors and IPs removed, while credits, amounts, types and dates are preserved;
  - an anonymized `ACCOUNT_DELETED` audit entry is appended.

  The browser session is cleared and the user lands on `/`. The NIT can register a new workspace afterwards.

**One free trial per company.** Sign-up records keyed HMACs (server pepper) of the company NIT and of the admin
mailbox as `TRIAL#` markers. They are not purged with the account, so deleting and re-creating a workspace gets 0 free
credits. The NIT is compared without its DIAN check digit, and emails without
`+tags` or Gmail dots. The markers hold no tenant id and cannot be turned back into the NIT or email; the deletion
screen discloses them.

## Case state machine: conformity and objection window

```
RECEIVED → ANALYZING → READY_FOR_REVIEW ──approve──▶ PROPOSED_RESOLUTION ──confirm──────────▶ CLOSED_CONFIRMED
                          │      ▲                       │  └──5 business days, no answer──▶ CLOSED_EXPIRED
                 clarification  info received            └──object──▶ OBJECTED ──second review──▶ CLOSED_CONFIRMED
                          ▼      │                                                         (reason SECOND_REVIEW)
                        AWAITING_INFO ──one month──▶ WITHDRAWN
```

- **Approve no longer closes the case.** It sends the response, stops the legal clock (the business days left are
  frozen: the term was met) and opens a 5-business-day conformity window (`conformityDeadline`).
- The response email is real HTML rendered from the approved Markdown (the plain-text part has no `**`), with two
  links: *Confirmar conformidad y cerrar el caso* and *Presentar objeción / Solicitar aclaración*. They open
  `/consulta`, which asks for a click before acting, so mail scanners that prefetch links cannot answer for the
  petitioner. The links carry an HMAC-SHA256 token bound to the tenant, case id and radicado
  (`FEEDBACK_TOKEN_SECRET`, an SSM secret only console-api and pqr-close-notifier receive).
- **Objection:** the case becomes `OBJECTED`, `reopenCount` goes up, the reason is stored, the routed departments get
  an SES alert, and the worker compares the objection with the disputed response (Bedrock behind the guardrail, or a
  keyword heuristic) to list the unresolved points and seed a supplemental-response outline. Final closure is
  blocked (`second_review_required`) until a person issues the motivated supplemental response
  (`second_review_completed = true`), which is emailed and closes the case. The disputed response stays in
  `priorResponses`.
- An unanswered window closes as `CLOSED_EXPIRED` the next time the case is read (console or portal); late
  objections are refused with `window_closed`. Cases closed before this change keep the legacy `CLOSED` status.
- Anonymous cases skip the petitioner email without counting it as a failure (`notice=ANONYMOUS_SKIP_REMITTER_EMAIL`
  in the close-notifier log); the departments still get their copy and the response is published on `/consulta`.

## SLA expiration reminders (department inboxes)

`pqr-sla-alerter` runs Monday to Friday at 08:00 Bogotá (EventBridge `cron(0 13 ? * MON-FRI *)`) and does nothing on
Colombian holidays. It scans the open cases whose legal term is running (`RECEIVED`, `ANALYZING`, `READY_FOR_REVIEW`,
`OBJECTED`) and reminds the primary department at three thresholds: `WARNING_3D` (3 business days or less left),
`URGENT_1D` (1 or less, including due today) and `OVERDUE`. `AWAITING_INFO` is skipped because its term is paused
(art. 17); `PROPOSED_RESOLUTION` and closed cases are skipped because the response was already issued. An objected
case is tracked per objection round, against its procedure's term counted again from the objection.

- **Exactly once per threshold.** The alerter claims a threshold with one conditional `UpdateItem` (`ADD` to the
  `slaAlertsSent` string set if neither it nor a more severe threshold of the same round is there, and only while the
  status is unchanged) before asking for the email. Overlapping runs and retries cannot send it twice, and the claim
  bumps `version`, so a staff edit based on an older read conflicts and retries instead of erasing it.
- **Privacy.** The alerter cannot decrypt anything or send email. It asks `pqr-close-notifier`, the only PII reader,
  which emails the primary department's alert inbox only (never the petitioner). The email holds the radicado,
  procedure type, status, business days left, due date and a `/dashboard?case=<id>` link: no subject, body or
  petitioner identity. The sandbox workspace and departments without an alert inbox are recorded as
  `SKIPPED_SANDBOX` / `SKIPPED_NO_EMAIL` and never emailed.
- Every reminder appears in the case's communications panel; a failed one can be resent while the case is still open.

## Petitioner communication (receipt and clarification)

- **Filing receipt (constancia de radicación):** after classification the worker asks `pqr-close-notifier`, the only
  function allowed to decrypt the petitioner's address, to email the case number, type, filing date and legal due date.
  Every petitioner email is recorded on the case (`notices`: SENT, FAILED or SKIPPED_NO_EMAIL) and shown in the console.
- **Request clarification (Ley 1755 de 2015, art. 17):** within 10 business days of filing, a specialist can ask the
  petitioner to complete the request. The case moves to `AWAITING_INFO`, the legal term pauses with the business days
  that were left, and the petitioner gets one month to answer. Staff paste what arrives ("Record information & resume
  deadline"): it is appended to the case and the term resumes from that day with the remaining days. After the month,
  a person may close the case as `WITHDRAWN` (desistimiento tácito), which emails the petitioner a notice.
- **Bounces, SMS fallback readiness and audited break-glass reveal.** SES accepts an email before the recipient's server judges it, so "sent" can turn out
  wrong (Gmail rejects mail whose `From` domain is not aligned with the DKIM/SPF domain, for example). Every message
  is sent through an SES configuration set tagged with `tenant_id`, `case_id` and `kind`; bounces and complaints go to
  EventBridge and then to `pqr-close-notifier`, which adds a `BOUNCED` / `COMPLAINED` line to the case's communications
  panel (it replaces "sent" for that email) and an `EMAIL_BOUNCED` / `EMAIL_COMPLAINT` entry in the audit log. When a case
  includes an encrypted `remitterPhone` and an email bounces or fails (or runs in the demo workspace), an informational
  `SMS_FALLBACK_READY` notice is recorded (`not sent (demo workspace)` in demo mode); live SNS/Pinpoint SMS sends are
  intentionally disabled to avoid SMS Sandbox restrictions and Denial-of-Wallet exposure. For manual follow-up after a
  bounce or failure, `POST /v1/console/cases/{id}/reveal-contact` lets the assigned `SPECIALIST` or an `ADMIN` (admins may
  also invoke it with a mandatory `reason`) decrypt `remitterEmail` / `remitterPhone` via `pqr-close-notifier`, records an
  immutable `CONTACT_REVEALED` audit entry, returns signed HMAC v2 `/consulta` confirm/object links plus a copyable message
  template when the case is in `PROPOSED_RESOLUTION`, and displays the result strictly in volatile browser memory.
- Permanent SES errors (for example an unverified sender) are recorded once, not retried; failed petitioner and
  closing emails can be resent from the case once the cause is fixed.
- All three actions are audited (`CLARIFICATION_REQUESTED`, `CLARIFICATION_RECEIVED`, `CASE_WITHDRAWN`). Emails go
  through SES; while the account is in the SES sandbox they only reach verified addresses.

## Personal cloud sandbox (Amplify Gen 2)

Production deploys run from GitHub Actions (below). To deploy a personal copy of the backend from your machine instead:

```bash
npx ampx sandbox secret set API_KEY_HMAC_PEPPER
```

```bash
npx ampx sandbox secret set BILLING_WEBHOOK_SECRET
```

```bash
npx ampx sandbox secret set MCP_SHARED_TOKEN
```

```bash
npx ampx sandbox secret set SANDBOX_PASSWORD
```

```bash
npx ampx sandbox secret set INTERNAL_SERVICE_SECRET
```

```bash
npx ampx sandbox secret set FEEDBACK_TOKEN_SECRET
```

```bash
npx ampx sandbox
```

Optional environment variables at deploy time: `BEDROCK_MODEL_ID`, `SES_FROM_EMAIL` (verified SES identity), `ALLOWED_ORIGINS` (your Amplify domain), `PUBLIC_SITE_URL` (where `/consulta` and the email links point; defaults to the first `https://` entry of `ALLOWED_ORIGINS`), `CASE_RETENTION_DAYS` (days a closed case stays in DynamoDB before its TTL deletes it; default 180, 0 keeps them), `SANDBOX_ENABLED` (default `false` in AWS; when on, anonymous visitors share one demo ADMIN tenant, so keep it off in production).
Point the frontend at the `consoleApiUrl` output with `NEXT_PUBLIC_API_BASE_URL` (`next build` fails, via `config/public-env.ts`, if any `NEXT_PUBLIC_*` value is a `REPLACE_WITH_` placeholder or the URL is not absolute; on Amplify Hosting Gen 2/Gen 3, CI, or with `NEXT_PUBLIC_AUTH_MODE=cognito`, it also requires an `https://` non-localhost URL, `cognito` auth mode and valid-looking Cognito ids), and set `NEXT_PUBLIC_AUTH_MODE=cognito` plus the user pool and client ids.
Enable model access for the chosen Bedrock model in `us-east-1` first.

## CI/CD deploy (GitHub Actions)

`.github/workflows/deploy-prod.yml` runs on every push to `main` (and on demand). It deploys the backend with
`ampx pipeline-deploy`, reads `amplify_outputs.json` on the runner only, writes the real values into the
Amplify Gen 3 Hosting environment variables, and starts a website deployment when they changed.
`amplify_outputs.json`, `.env*` files and secrets never reach Git: the job refuses to run if any is tracked.

**One-time setup** (GitHub > Settings > Secrets and variables > Actions):

| Kind | Name | Value |
| --- | --- | --- |
| Variable | `AWS_ROLE_ARN` | IAM role for GitHub OIDC (preferred) |
| Secrets (fallback) | `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY` | Only if you don't use `AWS_ROLE_ARN` |
| Secrets | `API_KEY_HMAC_PEPPER`, `BILLING_WEBHOOK_SECRET`, `MCP_SHARED_TOKEN`, `SANDBOX_PASSWORD`, `INTERNAL_SERVICE_SECRET` | Long random strings (`openssl rand -base64 48`). `FEEDBACK_TOKEN_SECRET` is optional: the deploy generates it once in SSM and keeps it. |
| Variables (optional) | `AMPLIFY_APP_ID`, `ALLOWED_ORIGINS`, `SES_FROM_EMAIL`, `DEMO_WORKSPACE_NITS` (public demo workspaces: emails recorded, never sent), `GEN3_APP_NAME` (default `pqr-mpc-audit`), `GEN3_ENVIRONMENTS` (default `all`: every environment, preview included), `FRONTEND_DEPLOY` (`on-change`, `always`, `never`) | |

Never change `API_KEY_HMAC_PEPPER` after the first deploy: every API key and email lookup is derived from it.

Lambda concurrency caps (`RESERVED_CONCURRENCY`, off by default) reserve 55 executions. New AWS accounts often
have a limit of 10, which makes the deploy fail; request "Concurrent executions" = 1000 in Service Quotas
(Lambda, us-east-1), then set the repository variable `RESERVED_CONCURRENCY=true`.

**Why a second, classic Amplify app.** `ampx pipeline-deploy` links the backend stack to a *classic*
Amplify app and branch (it calls `amplify:GetBranch`/`UpdateBranch` for `--app-id`). The website runs on
Amplify Gen 3, a separate service with app names instead of app ids, so it cannot be that app. If
`AMPLIFY_APP_ID` is not set, the workflow finds or creates a classic app named `pqr-mpc-audit-backend`
(no repository, no builds) with branch `main`, and logs its id so you can pin it in `AMPLIFY_APP_ID`.

**IAM role.** Trust policy for OIDC (account `<ACCOUNT_ID>`, provider `token.actions.githubusercontent.com`). GitHub sends this repository's `sub` claim with owner and repository ids (`owner@id/repo@id`); copy it from the "Diagnose OIDC sign-in" step of a failed run if it ever changes:

```json
{
  "Version": "2012-10-17",
  "Statement": [{
    "Effect": "Allow",
    "Principal": { "Federated": "arn:aws:iam::<ACCOUNT_ID>:oidc-provider/token.actions.githubusercontent.com" },
    "Action": "sts:AssumeRoleWithWebIdentity",
    "Condition": {
      "StringEquals": { "token.actions.githubusercontent.com:aud": "sts.amazonaws.com" },
      "StringLike": { "token.actions.githubusercontent.com:sub": "repo:Nggerizo97@94940993/pqr-mpc-audit@1490248191:ref:refs/heads/main" }
    }
  }]
}
```

Permissions: the AWS managed policy `AmplifyBackendDeployFullAccess` (CDK deploy, `/amplify/*` SSM
parameters), plus `amplify:ListApps`, `amplify:GetApp`, `amplify:CreateApp`, `amplify:GetBranch`,
`amplify:CreateBranch`, and on the Gen 3 app `ListEnvironments`, `ListEnvironmentVariables`, `PutEnvironmentVariables`,
`CreateDeployment`, `GetDeployment` (service prefix of `arn:aws:amplifygen3:...`). The first run bootstraps
CDK in `us-east-1` if needed, which also needs CloudFormation, IAM, S3 and ECR rights; run
`npx aws-cdk@2 bootstrap aws://<ACCOUNT_ID>/us-east-1` once as an administrator to avoid granting those.

**Website builds.** Amplify Hosting also builds on every push, possibly before the backend step finishes.
After the first successful run the values are stable, so those builds are correct; whenever the values
change, the workflow starts a fresh deployment of `main` and waits for it.

## Legal basis for SLAs

The statutory terms live in the approved Country Pack `CO-LEGAL-001`
(`backend-go/internal/jurisdiction/packs/co-legal-001.json`), the single source of the deadline engine. See
[docs/ANALYTICS_AND_JURISDICTIONS.md](docs/ANALYTICS_AND_JURISDICTIONS.md).

- Ley 1755 de 2015, art. 14 — 15 business days to answer petitions; 10 for documents and information; 30 for consultations.
- Ley 142 de 1994, art. 158 (subrogated by Decreto 2150 de 1995, art. 123) — 15 business days for PQR in public
  utilities, otherwise *silencio administrativo positivo*.
- Ley 51 de 1983 (Ley Emiliani) — holidays moved to Monday; Easter-based holidays computed per year.
- A department's internal SLA can only make the deadline stricter than the legal term, never looser.

## License

MIT — see [LICENSE](LICENSE).
