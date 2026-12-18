# Agent Engineering, Security & UX Rules

This document codifies the engineering, security, legal-compliance, and UI/UX rules applied across `pqr-mpc-audit`. Any AI agent or contributor modifying this repository must follow these rules without exception.

---

## 1. Core Engineering Philosophy (Minimalist Senior Mode)

1. **Read Before Writing:** Before editing, inspect every caller, test, fixture, i18n dictionary entry, and type export touched by the change. Identify what could break existing DynamoDB records, webhook integrations, or citizen links.
2. **Smallest Complete Change:** Solve the whole requirement with the least new code:
   - Reuse helpers, components, and patterns already in `src/` and `backend-go/` before writing new ones.
   - Add **zero** unrequested abstractions, wrappers, feature flags, config knobs, or `"for later"` scaffolding.
   - Never add a third-party dependency for a few lines of standard-library or browser code.
   - Prefer deletion over addition while keeping all existing error handling, trust-boundary validation, and accessibility intact.
3. **Human-Grade Code Hygiene:**
   - Comment only the *why* the code cannot express on its own, in one concise line. Strip boilerplate or AI-filler comments.
   - Do **not** put decorative emojis in source comments, log messages, or UI labels/buttons. Use clean typography or minimal inline SVGs with `aria-hidden="true"`.
   - Never commit personal names, personal handles, or personal email addresses (`@hotmail.com`, `@gmail.com`, etc.) in UI defaults, seed data, or test vectors. Use neutral corporate placeholders (`@example.co`, `@empresa.co`).
   - Document deliberate shortcuts inline using: `// shortcut: <known limit>, <when to upgrade>`.
4. **Every Non-Trivial Change Ships With a Check:** New branches, parsers, pagination logic, state transitions, or security guards require a targeted unit or integration test.
5. **End-of-Task Transparency:** Conclude engineering summaries with 1–2 lines stating what was intentionally skipped or not checked locally, and any operational risk the operator must know before deploying.

---

## 2. Domain Contracts, Colombian Compliance & Bilingual i18n

1. **Immutable Wire & Storage Enums:** Never translate or rename backend enum values, DynamoDB field names, or API JSON keys:
   - **Case statuses:** `RECEIVED`, `ANALYZING`, `READY_FOR_REVIEW`, `AWAITING_INFO`, `PROPOSED_RESOLUTION`, `OBJECTED`, `CLOSED_CONFIRMED`, `CLOSED_EXPIRED`, `WITHDRAWN`, `CLOSED` (legacy compatibility), `REJECTED_SECURITY`, `REJECTED_IRRELEVANT`.
   - **Roles & routing categories:** `ADMIN`, `SPECIALIST`, `BILLING`, `MAINTENANCE`, `LEGAL`, `GENERAL`.
2. **Compile-Time Bilingual Parity (`es` / `en`):**
   - All UI labels live in `src/lib/i18n.ts` (and legal page copy in `src/lib/legal.ts`).
   - Spanish (`es-CO`) is the default language; `const en: Dict` is typed against `typeof es` so missing or mismatched keys fail `npm run typecheck`. Every UI addition must update both `es` and `en`.
3. **Ley 1755 de 2015 Statutory Invariants:**
   - **Business-day SLAs (`backend-go/internal/sla`):** Always compute deadlines in `America/Bogota` business days excluding weekends and Colombian national holidays (Ley Emiliani included): 15 days for general petitions/complaints/claims/appeals, 10 days for `PETICION_DOCUMENTOS`, and 30 days for `CONSULTA`. Filings on non-business days start counting on the next business day.
   - **Anonymous Filings (art. 16 núm. 2, as conditioned by Sentencia C-951 de 2014):** When `isAnonymous == true`, discard `remitterName`, `remitterEmail`, and `remitterPhone`; when `isAnonymous == true` or `remitterEmail` is empty, generate a `radicadoNumber` + 6-character `lookupPin`, publish responses only on `/consulta`, and **never** invoke `ses:SendEmail` for petitioner notices (`ANONYMOUS_SKIP_REMITTER_EMAIL` / `SKIPPED_NO_EMAIL`).
   - **Art. 17 Clarification Pause:** Clarification requests are allowed only within 10 business days of filing, pause the SLA clock (`AWAITING_INFO`), and grant the petitioner 1 calendar month before tacit withdrawal (`WITHDRAWN`).
   - **Human-in-the-Loop & Conformity Window:** AI never approves or sends responses. Human approval transitions `READY_FOR_REVIEW` -> `PROPOSED_RESOLUTION` (5-business-day conformity window). Citizen objections move the case to `OBJECTED` (`reopenCount++`), blocking closure until a human completes `POST /v1/console/pqr/{id}/second-review`.

---

## 3. Security, Privacy & Habeas Data (Ley 1581 de 2012)

1. **Strict Multi-Tenant Isolation & BOLA Prevention:**
   - Derive `tenantId` exclusively from the authenticated `auth.Principal` or verified API key hash—never from request bodies, query params, or AI tool arguments.
   - Enforce `service.CanAccessCase(p, c)` on every case read/mutation. Return `404 not_found` (never `403`) when a specialist requests a case outside their `AreaID`, and keep `REJECTED_IRRELEVANT` cases out of specialist queues.
2. **PII Envelope Encryption, Break-Glass Reveal & Pre-AI Redaction:**
   - Seal petitioner names/emails/E.164 phones, specialist alert emails, user names/emails, and tenant MCP URLs with AES-256-GCM / AWS KMS envelope encryption bound to `security.AAD(tenantID, field)` (enforced via `kms:EncryptionContext:pqr:aad` IAM conditions). Return only masked values (`MaskEmail`, `MaskName`, `MaskPhone`, `MaskURL`) from read endpoints.
   - Keep `pqr-close-notifier` as the **sole** Lambda holding `kms:Decrypt` on `PqrPiiKey`. Decrypt case contact PII only inside `pqr-close-notifier` either immediately before calling `Mailer.Send` or via audited break-glass `POST /v1/console/cases/{id}/reveal-contact` (restricted to `ADMIN` or the case's assigned `SPECIALIST`, allowed only on delivery bounce/failure or `ADMIN` with mandatory `reason`, appending immutable `CONTACT_REVEALED` to `SecurityAuditLog`, and displayed strictly in volatile React memory—never `localStorage` or `sessionStorage`). Keep `[[REMITENTE]]` in drafts until send time, and keep live SNS/Pinpoint SMS disabled (`SMS_FALLBACK_READY` is informational only).
   - Route all untrusted text (PQR subject/body, extracted documents, objections, MCP outputs) through `privacy.SanitizePII` and untrusted-data delimiters (`guarded()`) before Amazon Bedrock calls.
   - Wrap all Lambda/server loggers in `privacy.NewRedactingWriter` and never log raw HTTP bodies, query strings, tokens, PINs, or extracted PDF text.
3. **Cryptographic, Upload & Webhook Hardening:**
   - Use constant-time comparison (`hmac.Equal` or `subtle.ConstantTimeCompare`) for webhook signatures, `FEEDBACK_TOKEN_SECRET` tokens, password reset codes, and `MCP_SHARED_TOKEN`.
   - Bind feedback tokens to `caseID`, `radicadoNumber`, and an expiration timestamp using strict canonical raw-URL base64 encoding (`base64.RawURLEncoding.Strict()`).
   - Validate all outbound MCP and presigned upload URLs against SSRF (`https://` required outside localhost; private/link-local/metadata IPs blocked).
   - Enforce 5 MB upload limits, magic-byte MIME verification, 50-page PDF caps, active-PDF (`/JavaScript`, `/OpenAction`) blocking, Office macro rejection, and zip-bomb / XXE guards before downstream processing.
4. **XSS, Header Injection & Email Compliance:**
   - Render Markdown through `src/components/Markdown.tsx` (React elements only, never `dangerouslySetInnerHTML`; allowlist `http:` and `https:` URLs only).
   - Strip CR/LF and control characters (`security.CleanSingleLine`) on email subjects/names, and substitute HTML-escaped `remitterName` **after** Markdown-to-HTML rendering.
   - Keep statutory transactional + Habeas Data footers on petitioner PQR emails and admin inbox-preference notes on internal department alert emails (`SPECIALIST_AUDIT`, `SPECIALIST_OBJECTION`, `SPECIALIST_SLA_ALERT`). Every outbound case email carries `notify.CaseTags` so SES bounce and complaint events can be recorded on the case (`service.RecordDeliveryFeedback`).
5. **Optimistic Concurrency & Least-Privilege Infra:**
   - Guard all DynamoDB state transitions and notification claims (`SENDING`) with conditional writes (`expectedStatus` / version checks) so concurrent clicks or retries are idempotent.
   - Scope IAM policies in `amplify/` to explicit table, bucket, KMS key, SSM parameter, Bedrock model/guardrail, and SES ARNs—avoid wildcard `Resource: "*"` grants.

---

## 4. Next.js 16, Performance, Accessibility & Legal UX

1. **Next.js 16 App Router (`cacheComponents: true`):**
   - Check `node_modules/next/dist/docs/` before modifying Next.js config, routing, or caching directives.
   - Export only Next.js-sanctioned symbols (`default`, `metadata`, `viewport`, etc.) from `page.tsx` and `layout.tsx`; keep shared React components in `src/components/`.
   - On `/consulta`, scrub bearer `token` and `action` query parameters from `window.location` on mount via `window.history.replaceState` and never trigger state mutations on `GET` (mail scanners prefetch links).
2. **Perceived Speed & Network Discipline:**
   - Render `Skeleton` placeholders (`aria-busy="true"`) while initial data loads so false empty states never flash.
   - Debounce search/filter inputs by `300ms` and paginate case lists (`20` per page in UI; bounded `limit <= 200` on `GET /v1/console/pqr`).
   - Coalesce concurrent identical `GET` requests in `src/lib/api.ts`, pause background polling when `document.visibilityState !== "visible"`, and track editor dirty state via `useRef` when wiring polling effects so typing never triggers refetches.
3. **WCAG 2.2 AA Accessibility:**
   - Keep visible keyboard `:focus-visible` outlines (`src/app/globals.css`), `Escape`-key dismissal on dismissible modals, explicit `type="button"` on non-submit buttons, `aria-current="page"` on active navigation links, `aria-expanded` on disclosures, and labels/`aria-label`s on every form control.
   - Maintain readable contrast (`text-slate-500` or darker for secondary copy on white/`slate-50`; reserve `slate-300`/`slate-400` for borders or disabled states).
4. **Legal & Consent Surfaces:**
   - Keep `/legal/privacy`, `/legal/terms`, `/legal/refunds`, and `/legal/cookies` consistent with `docs/SECURITY_AND_PRIVACY.md` (do not duplicate conflicting retention numbers).
   - Keep the commercial footer (`SiteFooter`), non-blocking bottom `CookieBanner` (`localStorage["pqr.cookieNotice.v1"]`), and explicit Privacy Policy consent checkboxes on sign-up and intake forms.

---

## 5. Verification Gate (Required Before Completion)

Run and pass all applicable checks before considering any change complete:

```bash
npm run lint
npm run typecheck
npm run build          # On Windows, delete .next first if next typegen ran immediately prior
cd backend-go && go test -race ./...   # Use `go test ./...` locally on Windows hosts without gcc
npm run synth          # Required whenever amplify/ infrastructure changes
```
