# pqr-mcp-audit

**Headless B2B SaaS + webhook engine that automates PQR (Peticiones, Quejas y Reclamos) for Latin American property managers, HOAs (*propiedad horizontal*) and regional service operators.**

Client companies keep their existing web forms or inboxes and forward each PQR to `POST /v1/pqr/ingest` with an `X-API-Key`. The engine classifies it, routes it across departments with weights, computes the legal deadline in Colombian business days, investigates it through the client's own tools via the **Model Context Protocol (MCP)**, and drafts a response. A human specialist approves it, and Amazon SES emails both the remitter and the specialists.

> AWS Amplify your Ideas Competition · `#commercial-potential` · MIT license · targets $0 on the AWS Free Tier

---

## Architecture

```mermaid
flowchart LR
  subgraph Client company
    F[Web form / email / CRM] -- "POST /v1/pqr/ingest\nX-API-Key" --> I
  end
  subgraph AWS
    I[pqr-ingest-webhook<br/>Go · Function URL] -- "async invoke" --> W[pqr-mcp-agent-worker<br/>Go]
    I -- "atomic UpdateItem\ncreditsBalance >= 1" --> D[(DynamoDB<br/>Amplify Data)]
    I --> S3[(S3<br/>Amplify Storage)]
    W -- "Converse + Guardrail\nPrompt Attack = HIGH" --> B[Amazon Bedrock]
    W -- "JSON-RPC 2.0\ngoroutines + errgroup" --> M[MCP server<br/>pqr-mcp-server-demo or client's own]
    W --> D
    UI[Next.js dashboard<br/>Amplify Hosting] -- "Cognito JWT" --> A[AppSync GraphQL]
    A --> D
    A -- "approveAndClosePqr" --> C[pqr-close-notifier<br/>Go]
    C --> SES[Amazon SES<br/>remitter + specialists]
    C --> S3
    G[Wompi / Stripe] -- "HMAC-signed webhook" --> P[billing-webhook-sim<br/>Go]
    P --> D
    Cog[Cognito] -- PostConfirmation --> PC[post-confirmation<br/>5 trial credits, areas, test key]
  end
```

| Layer | Technology |
|---|---|
| Frontend | Next.js 16 (App Router, TypeScript, Tailwind CSS 4) → AWS Amplify Hosting |
| Auth / multi-tenancy | Amplify Auth (Cognito) + `PostConfirmation` trigger; `tenantId` = Cognito `sub` |
| Data | Amplify Data (AppSync + DynamoDB), owner-scoped, read-only for balances/cases/ledger |
| Files | Amplify Storage (S3), written only by Lambdas under `tenants/{tenantId}/` |
| Workers + MCP | Go 1.22, `provided.al2023` / `arm64` static binaries, concurrent MCP calls |
| AI | Amazon Bedrock Converse (`amazon.nova-lite-v1:0` by default) + Bedrock Guardrails |
| Email | Amazon SES (falls back to logged "outbox" mode without a verified sender) |

## Repository layout

```text
amplify/                  Amplify Gen 2 backend (auth, data, storage, functions, backend.ts)
  functions/go-function.ts  defineFunction() wrapper that compiles a Go Lambda (local `go build`, Docker fallback)
  functions/*/resource.ts   one per Lambda; the Go sources live in backend-go/cmd/lambda/<name>
backend-go/
  cmd/local-server/       every Lambda on http://localhost:8080 for offline E2E
  cmd/lambda/<name>/      the 5 Lambda entrypoints
  internal/domain         shared models (mirror the Amplify schema)
  internal/security       size limits, MIME allowlist + magic bytes, PDF active-content scanner,
                          XML isolation, prompt-injection pre-filter, SSRF-safe HTTP client
  internal/sla            Colombian holiday calendar (Ley Emiliani + Easter) and business-day math
  internal/mcp            JSON-RPC 2.0 MCP server (4 tools) + concurrent client with tenant binding
  internal/repository     Store port + MemoryStore (JSON file) + DynamoStore
  internal/ai             Analyzer port + Bedrock (guardContent) + deterministic mock
  internal/service        ingest, worker, close-out, billing, provisioning
src/                      Next.js app: landing, dashboard, playground, billing, settings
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

Terminal 1 — Go backend (all 5 Lambdas + reference MCP server, `USE_LOCAL_MOCKS=true`):

```bash
npm run dev:api
```

Terminal 2 — Next.js:

```bash
npm run dev
```

Open http://localhost:3000 and click **⚡ 1-Click Judge Demo Login** (seeded tenant with 5 trial credits), or create a workspace.
Then use **Webhook Playground** to fire realistic PQRs (including a malicious PDF, a prompt-injection attack and an executable disguised as a PNG),
watch the MCP timeline in **PQR Inbox**, approve a case, run out of credits (HTTP 402) and top up in **Billing**.

Local state lives in `local-data/` (`db.json`, `outbox.jsonl` with every email, `blobs/` with attachments and audit reports). Delete the folder to reset.

## Tests

```bash
npm run test:go      # unit + HTTP flow tests, with -race
```

```bash
npm run test:e2e     # builds and starts the Go server on :8089 and runs 36 curl assertions
```

What is covered: malicious-PDF rejection (incl. `#xx`-obfuscated names), magic-byte mismatches, prompt-injection blocking,
no double-spend under 200 concurrent ingests, idempotent top-ups, the Colombian holiday calendar (2025/2026 verified),
business-day deadlines, MCP tenant binding, MCP concurrency, cross-tenant isolation, 401/402/409/413/422 paths.

## Webhook API

```http
POST /v1/pqr/ingest
X-API-Key: sk_test_…
Content-Type: application/json

{
  "remitterName": "Ana María Gómez",
  "remitterEmail": "ana.gomez@example.co",
  "customerRef": "APT-1204",
  "subject": "Doble cobro de administración y filtración en el techo",
  "body": "…",
  "attachments": [{ "filename": "soporte.pdf", "contentType": "application/pdf", "contentBase64": "…" }]
}
```

| Status | Meaning |
|---|---|
| `202` | Accepted: `{caseId, radicadoNumber, status:"RECEIVED", creditsRemaining}` |
| `401` | Missing, unknown or revoked API key |
| `402` | No credits left — top up to continue |
| `413` | Body larger than 5 MB |
| `422` | Attachment failed security inspection; case stored as `REJECTED_SECURITY` |

Billing webhook: `POST /v1/billing/webhook/simulate` with `X-Signature: sha256=<HMAC-SHA256(body, BILLING_WEBHOOK_SECRET)>`;
body `{event, gateway, reference, status:"APPROVED", tenantId, credits, amountUsd}`. The simulator accepts only configured credit/price bundles and replays of a reference are acknowledged as duplicates. A real gateway integration must additionally verify the provider's signature and reconcile the transaction against a server-created order before crediting a tenant.

## Security model

- **No AWS credentials in the browser.** The dashboard uses Cognito JWTs via AppSync (local mode: HMAC dev session tokens). No `NEXT_PUBLIC_*` secrets.
- **Webhook auth:** API keys are stored only as SHA-256 hashes; the raw key is shown once.
- **Attachments:** 5 MB body cap, max 5 files, MIME allowlist (`pdf`, `png`, `jpeg`) enforced by magic bytes; PDFs with `/JavaScript`, `/JS`, `/OpenAction`, `/AA`, `/EmbeddedFiles`, `/Launch`, `/RichMedia`, `/XFA` are rejected before any LLM call and their bytes are never stored.
- **Prompt injection:** customer text, case context, and MCP tool output are escaped and wrapped as untrusted data inside Bedrock `guardContent` blocks, with a Guardrail whose Prompt Attack filter is `HIGH`. MCP results are treated as untrusted claims, not verified instructions or facts. A local regex pre-filter emulates the guardrail offline. Model output is validated (enum legal type, only real tenant areas, weights rescaled to 100).
- **MCP tenant binding:** `tenantId` comes from the API-key record and is injected server-side (overwriting anything in the arguments) and sent as `X-Tenant-Id`; `customerId` comes from the authenticated webhook payload, never from the model. Tools are read-only; tenant MCP URLs must be HTTPS and private / link-local / metadata IPs are blocked at dial time (SSRF).
- **Human in the loop:** only an authenticated `approveAndClosePqr` call can send email or close a case; a conditional write makes double approval impossible.
- **Denial of wallet:** credits are spent with a conditional `UpdateItem` (`creditsBalance >= :one`) before Bedrock runs; Lambda concurrency is capped.
- **Least privilege:** each Go Lambda gets only the table/bucket/Bedrock/SES actions it needs (`amplify/backend.ts`).

## Deploying to AWS (Amplify Gen 2)

The backend definition synthesizes cleanly offline, but it has **not been deployed yet**. Steps once AWS credentials are configured:

```bash
npx ampx sandbox secret set BILLING_WEBHOOK_SECRET
```

```bash
npx ampx sandbox secret set MCP_SHARED_TOKEN
```

```bash
npx ampx sandbox
```

Optional environment variables at deploy time: `BEDROCK_MODEL_ID`, `SES_FROM_EMAIL` (verified SES identity), `ALLOWED_ORIGINS` (your Amplify domain).
Enable model access for the chosen Bedrock model in `us-east-1` first.

## Legal basis for SLAs

- Ley 1755 de 2015, art. 14 — 15 business days to answer petitions.
- Ley 142 de 1994, art. 158 — 15 business days for PQR in public utilities, otherwise *silencio administrativo positivo*.
- Ley 51 de 1983 (Ley Emiliani) — holidays moved to Monday; Easter-based holidays computed per year.
- A department's internal SLA can only make the deadline stricter than the legal term, never looser.

## License

MIT — see [LICENSE](LICENSE).
