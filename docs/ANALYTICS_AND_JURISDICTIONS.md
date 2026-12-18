# Executive Analytics (KPI engine) and Country Packs

## 1. Executive Analytics

`/analytics` in the console. Admins see the whole organization; specialists see only their own department.

### Three levels, no mixed percentages

| Level | Rows | Rule |
|---|---|---|
| 1. Organization overview | one | All cases of the tenant. |
| 2. Department breakdown | one per department, plus "not routed" and deleted departments | Each case counts **once**, under its primary area, so departments add up to the organization total (tested). A removed department is retired, not erased: it leaves the console and routing, its contact data is dropped, and its name stays so its row reads "Name (deleted department)". |
| 3. Procedure type | one per procedure of the active Country Pack, plus special tracks | Tracks (anonymous petitions, objected / second review) are overlapping subsets and are never added to totals. |

Every rate carries its own numerator and denominator and is `null` (shown as *n/a*) when the denominator is 0.
Rates are never averaged across rows.

| KPI (`kpi.Catalog`) | Definition |
|---|---|
| `deadline_compliance` | answered on time ÷ (answered with a legal deadline in the period + pending cases already overdue now) |
| `resolution_time` | Colombian business days from filing to the first response (average and median) |
| `pending_backlog` | cases the team still owes work on; *overdue* = legal deadline passed and the term not paused (`AWAITING_INFO` is paused) |
| `objection_rate` | responses objected by the petitioner ÷ responses proposed in the period |
| `reopened_cases` | objections lodged against the period's responses |
| `pii_redaction_events` | identifiers (emails, phones, national IDs, account and card numbers) masked by `privacy.SanitizePII` before the AI |

Periods: last 30 days, last 90 days, and all retained cases. Flow metrics are anchored to their own event (filed,
answered, proposed); pending and overdue always describe the current state. A proposal whose conformity window has
passed counts as closed even before anyone opens it (the same lazy settlement as the inbox).

**Retention limits history.** Closed cases are deleted `CASE_RETENTION_DAYS` after closing (default 180), so "all
retained" never reaches further back than that. Long-term trend history would need monthly rollups that outlive the
cases (counts only); they are not built yet.

### Department KPI configuration

Settings → Departments → *KPIs del área*. Each department chooses which catalog KPIs it shows. The choice is stored on
the `DepartmentArea` record as `disabledKpis` (the exclusions), so records created before this feature have no
attribute and keep every KPI active. `PUT /v1/console/areas/{id}/kpis` with `{"activeKpis": [...]}`; unknown KPIs are
rejected; the change is written to the audit log (`AREA_CHANGED`).

### Read and write cost

The dashboard must stay cheap as the case table grows, so it never scans full case items:

1. **Lean index.** `PqrCase.byTenantKpi` is a GSI with an `INCLUDE` projection of the small attributes of
   `domain.CaseFacts` only (status, legal type, area, dates, counters). Aggregating a tenant reads a few hundred bytes
   per case instead of the whole item (body, responses, notices, clarifications). Keep `domain.CaseFactsAttributes`
   and the projection in `amplify/data/resource.ts` in sync; adding an attribute later means recreating the index.
2. **Shared snapshot.** The aggregation result is stored gzip-compressed (a few KB) in the Tenant table as
   `KPI#<tenantId>`. Every user of the tenant reads that one item (eventually consistent `GetItem`) while it is less
   than 5 minutes old; after that the next view rebuilds it. A manual *Refresh* rebuilds at most once every 30 seconds.
3. **Per view:** one `GetItem` of the snapshot plus one `Query` of the department list (tiny), regardless of case count.
   **Per rebuild (≤ 1 per tenant per 5 minutes, only while someone is looking):** one query of the lean index plus one
   `PutItem` of a few KB. **Writes on the case path:** one extra small index entry per case write.
4. **First deploy.** DynamoDB backfills the new index after the deploy. Until it is active the query fails and the
   engine falls back to the existing `byTenant` index with the same projection: correct, only more read units.

The snapshot holds counts only (no case ids, names, subjects or text), expires through the `expiresAt` TTL 7 days
after its last rebuild and is deleted with the account.

## 2. Country Packs (jurisdiction catalog)

A Country Pack describes one jurisdiction: procedures with their statutory term in business days, legal basis,
workflow states, AI assignment mode, suggested KPIs, official legal sources and governance. Packs are JSON files in
`backend-go/internal/jurisdiction/packs/`, embedded in the Go binary and shown read-only in Settings → *Catálogo
jurisdiccional* (`GET /v1/console/jurisdictions`, admins).

| Pack | Status | Notes |
|---|---|---|
| `CO-LEGAL-001` Colombia | **approved**, active | Ley 1755 de 2015, Ley 1581 de 2012, Ley 142 de 1994 / Decreto 2150 de 1995, Sentencia C-951 de 2014. It is the single source of `sla.LegalBusinessDays`. |
| `EU-GDPR-001` European Union | under_review | GDPR art. 12(3) uses calendar months, which the business-day engine does not support yet. Computes no deadlines. |
| `MX-LEGAL-001` México | draft | Terms not researched. Computes no deadlines. |

### Rules enforced by `Pack.Validate` (run by `go test` in CI before every deploy)

- `pack_id` like `CO-LEGAL-001`, starting with the ISO country code; BCP 47 language; semver version.
- Every procedure has `ai_assignment.human_override: true`: the AI suggests, a person decides.
- `ai_suggested` procedures map to a legal type the classifier emits, at most once per pack.
- Default metrics come from the KPI catalog.
- **Approved packs:** every term > 0 business days; workflow states are states of the case engine; every legal source
  is verified (`reviewed_by`, `verified_on`); technical and legal validation `passed`; `approved_by` and
  `approved_on` set. Draft and under-review packs may leave a term at 0 only with a `term_note`, and may not name an
  approver.
- One approved pack per country; the default pack must exist and be approved. Unknown JSON fields are rejected, so a
  typo cannot silently drop a rule. An invalid embedded catalog stops the service at start-up.

### Contributing a pack

1. **Propose.** A legal contributor writes `packs/<cc>-<name>-<nnn>.json` with status `draft`: procedures, terms,
   official sources (reference URLs to the official gazette or legislature).
2. **Technical validation.** `go test ./internal/jurisdiction ./internal/sla ./internal/kpi` passes. If the
   jurisdiction needs something the engine lacks (calendar-month terms, another holiday calendar), that work lands
   first and `technical_validation` stays `pending`.
3. **Legal validation.** A lawyer qualified in that jurisdiction verifies every source and term; their name and date
   go into `legal_sources[].reviewed_by` / `verified_on` and `governance.legal_validation`.
4. **Approval.** The platform owner sets `status: approved`, `approved_by`, `approved_on`, and releases it through a
   reviewed pull request. Nothing in a draft or under-review pack reaches the deadline engine.

**CO-LEGAL-001's legal validation is internal**: its terms and articles were checked against the official texts
published by the Secretaría del Senado on 2026-12-12, but no external counsel has signed it. Have a Colombian lawyer
review it before relying on it contractually, then record their name in the pack. The catalog describes software
configuration and is not legal advice.
