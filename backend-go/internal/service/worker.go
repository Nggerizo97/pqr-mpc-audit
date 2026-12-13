package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"unicode/utf8"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/ai"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/ingest"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/mcp"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/privacy"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/repository"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/security"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/sla"
)

// Worker is the agentic investigation worker (pqr-mcp-agent-worker).
type Worker struct{ *Deps }

// Process classifies a RECEIVED case, investigates it through MCP tools
// concurrently, computes the legal SLA and drafts a response for human review.
func (w *Worker) Process(ctx context.Context, tenantID, caseID string) error {
	c, err := w.Store.GetPqrCase(ctx, tenantID, caseID)
	if err != nil {
		return err
	}
	if c.Status != domain.StatusReceived {
		return nil // idempotent: already processed (e.g. duplicate async invoke)
	}
	c.Status = domain.StatusAnalyzing
	if err := w.Store.UpdatePqrCase(ctx, &c, domain.StatusReceived); err != nil {
		if errors.Is(err, repository.ErrConflict) {
			return nil
		}
		return err
	}
	tenant, err := w.Store.GetTenant(ctx, tenantID)
	if err != nil {
		return err
	}
	areas, err := w.Store.ListAreas(ctx, tenantID)
	if err != nil {
		return err
	}

	// Identifiers masked before the text reaches the AI (count only, for the
	// pii_redaction_events KPI; the text itself is never stored redacted or not).
	c.PiiRedactions = privacy.CountPII(c.Subject + "\n" + c.RawBody)

	// 1. Classification behind the guardrail.
	analysis, err := w.Analyzer.Analyze(ctx, ai.AnalyzeInput{Subject: c.Subject, Body: c.RawBody, Areas: areas})
	if errors.Is(err, ai.ErrGuardrailBlocked) {
		c.Status = domain.StatusRejectedSecurity
		c.SecurityFlags = append(c.SecurityFlags, security.FlagGuardrailBlocked)
		c.AiSummary = "Bedrock Guardrails (Prompt Attack = HIGH) bloqueó el contenido. No se ejecutaron herramientas MCP."
		w.settleInbox(ctx, c, "GUARDRAIL_BLOCKED")
		return w.Store.UpdatePqrCase(ctx, &c, domain.StatusAnalyzing)
	}
	if err != nil {
		// Degrade gracefully to the deterministic classifier; a human still reviews.
		analysis, err = ai.MockAnalyzer{}.Analyze(ctx, ai.AnalyzeInput{Subject: c.Subject, Body: c.RawBody, Areas: areas})
		if errors.Is(err, ai.ErrGuardrailBlocked) {
			c.Status = domain.StatusRejectedSecurity
			c.SecurityFlags = append(c.SecurityFlags, security.FlagPromptInjection)
			return w.Store.UpdatePqrCase(ctx, &c, domain.StatusAnalyzing)
		}
		c.SecurityFlags = append(c.SecurityFlags, "AI_FALLBACK_HEURISTIC")
	}
	analysis, routing := ai.Normalize(analysis, areas)

	// Wrong file / spam: no routing, no MCP calls, no draft, hidden from
	// specialists. The credit already consumed at ingest is kept (anti-spam)
	// and the reason is recorded as an append-only ledger annotation.
	if !analysis.Valid() {
		c.Status = domain.StatusRejectedIrrelevant
		c.AiSummary = "Rechazado automáticamente como no relacionado: " + analysis.RejectionReason
		c.SecurityFlags = append(c.SecurityFlags, "IRRELEVANT_CONTENT")
		c.AreaRouting, c.PrimaryAreaID = nil, ""
		balance := 0
		if t, err := w.Store.GetTenant(ctx, tenantID); err == nil {
			balance = t.CreditsBalance
		}
		_ = w.Store.AppendLedger(ctx, domain.BillingEntry{
			ID: repository.NewID(), TenantID: tenantID, PqrCaseID: c.ID, TransactionType: domain.TxCreditRetained,
			CreditsDelta: 0, BalanceAfter: balance, ReferenceCode: c.RadicadoNumber, Reason: domain.LedgerReasonIrrelevant, CreatedAt: w.now(),
		})
		w.settleInbox(ctx, c, domain.LedgerReasonIrrelevant)
		return w.Store.UpdatePqrCase(ctx, &c, domain.StatusAnalyzing)
	}
	c.LegalType = analysis.LegalType
	c.AreaRouting = routing
	c.AiSummary = analysis.Summary

	kinds := map[string]bool{}
	areaByID := map[string]domain.DepartmentArea{}
	for _, a := range areas {
		areaByID[a.ID] = a
	}
	var areaNames []string
	for _, r := range routing {
		kinds[areaByID[r.AreaID].Kind] = true
		areaNames = append(areaNames, fmt.Sprintf("%s (%d%%)", r.Area, r.Weight))
	}
	primarySLA := 0
	if len(routing) > 0 {
		c.PrimaryAreaID = routing[0].AreaID
		primarySLA = areaByID[routing[0].AreaID].SlaBusinessDays
	}

	// 2. Legal deadline in Colombian business days.
	dl := sla.ComputeDeadline(c.CreatedAt, c.LegalType, primarySLA)
	c.SlaDeadline, c.SlaBusinessDays = &dl.DueAt, dl.BusinessDays
	c.BusinessDaysRemaining = sla.BusinessDaysBetween(w.now(), dl.DueAt)

	// 3. MCP investigation. tenantId comes from the case record (bound to the
	// API key at ingest) and customerId from the authenticated webhook payload;
	// the LLM only contributes the validated warranty component enum.
	// The tenant's MCP URL is encrypted at rest (config key; only this worker may decrypt it).
	endpoint := ""
	if tenant.McpEndpointEnc != "" && w.ConfigCipher != nil {
		if u, err := w.ConfigCipher.Open(ctx, tenant.McpEndpointEnc, security.AAD(tenantID, "tenant.mcpEndpointUrl")); err == nil {
			endpoint = u
		} else {
			c.SecurityFlags = append(c.SecurityFlags, "MCP_URL_DECRYPT_FAILED")
		}
	}
	if endpoint == "" || security.ValidateMcpURL(endpoint, w.Config.AllowLocalNetwork) != nil {
		endpoint = w.Config.DefaultMcpURL
	}
	client := w.mcpClient(tenantID, endpoint)
	phase1 := []mcp.Call{{Tool: mcp.ToolDiasHabiles, Args: map[string]any{
		"fechaRadicacion": c.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
		"diasHabiles":     sla.LegalBusinessDays[c.LegalType],
		"tipoPeticion":    string(c.LegalType),
	}}}
	if c.CustomerRef != "" && kinds[domain.AreaBilling] {
		phase1 = append(phase1, mcp.Call{Tool: mcp.ToolEstadoCartera, Args: map[string]any{"customerId": c.CustomerRef}})
	}
	if c.CustomerRef != "" && kinds[domain.AreaMaintenance] {
		comp := analysis.Componente
		if comp == "" {
			comp = "ACABADOS"
		}
		phase1 = append(phase1, mcp.Call{Tool: mcp.ToolGarantia, Args: map[string]any{"customerId": c.CustomerRef, "componente": comp}})
	}
	results := client.CallConcurrent(ctx, phase1)

	// Phase 2 depends on phase-1 output (trusted system data, not the LLM).
	for _, r := range results {
		if r.Tool != mcp.ToolEstadoCartera || r.Err != nil {
			continue
		}
		var cart struct {
			Duplicados []struct {
				Periodo  string `json:"periodo"`
				ValorCOP int    `json:"valorCOP"`
			} `json:"cobrosDuplicados"`
		}
		if json.Unmarshal(r.Output, &cart) == nil && len(cart.Duplicados) > 0 {
			dup := cart.Duplicados[0]
			results = append(results, client.CallTool(ctx, mcp.Call{Tool: mcp.ToolAjusteTarifa, Args: map[string]any{
				"customerId": c.CustomerRef, "periodo": dup.Periodo, "montoCOP": dup.ValorCOP, "motivo": "COBRO_DUPLICADO",
			}}))
		}
	}

	evidence := make([]ai.ToolEvidence, 0, len(results))
	for i, r := range results {
		st, errMsg := domain.TraceSuccess, ""
		if r.Err != nil {
			st, errMsg = domain.TraceError, r.Err.Error()
		}
		inPayload := capTracePayload(r.Input, maxMcpPayloadBytes)
		outPayload := capTracePayload(r.Output, maxMcpPayloadBytes)
		_ = w.Store.AppendMcpTrace(ctx, domain.McpTraceLog{
			ID: repository.NewID(), PqrCaseID: c.ID, TenantID: tenantID, StepOrder: i + 1, ToolName: r.Tool,
			InputPayload: string(inPayload), OutputPayload: string(outPayload), LatencyMs: r.LatencyMs, Status: st, Timestamp: r.StartedAt,
		})
		evidence = append(evidence, ai.ToolEvidence{Tool: r.Tool, Output: outPayload, Error: errMsg})
	}

	// 4. Draft for the human specialist.
	din := ai.DraftInput{Case: c, Analysis: analysis, Evidence: evidence, Deadline: dl.DueAt, Company: tenant.CompanyName, AreaNames: areaNames}
	draft, err := w.Analyzer.DraftResponse(ctx, din)
	if errors.Is(err, ai.ErrGuardrailBlocked) {
		c.Status = domain.StatusRejectedSecurity
		c.SecurityFlags = append(c.SecurityFlags, security.FlagGuardrailBlocked)
		return w.Store.UpdatePqrCase(ctx, &c, domain.StatusAnalyzing)
	}
	if err != nil || strings.TrimSpace(draft) == "" {
		draft = ai.TemplateDraft(din)
	}
	c.DraftResponse = draft
	c.Status = domain.StatusReadyForReview
	w.settleInbox(ctx, c, "")
	if err := w.Store.UpdatePqrCase(ctx, &c, domain.StatusAnalyzing); err != nil {
		return err
	}
	// Constancia de radicación to the petitioner (sent by the PII-holding notifier).
	if w.Notifier != nil {
		if err := w.Notifier.SendNotice(ctx, tenantID, caseID, domain.NoticeReceipt); err != nil {
			log.Printf("worker: receipt for %s not sent: %v", caseID, err)
		}
	}
	return nil
}

const maxMcpPayloadBytes = 32 << 10

func capTracePayload(b []byte, max int) []byte {
	if len(b) <= max {
		return b
	}
	cut := max - 256
	if cut < 0 {
		cut = 0
	}
	for cut > 0 && !utf8.RuneStart(b[cut]) {
		cut--
	}
	wrapped, err := json.Marshal(map[string]any{
		"truncated":     true,
		"originalBytes": len(b),
		"preview":       strings.ToValidUTF8(string(b[:cut]), ""),
	})
	if err != nil {
		return b[:cut]
	}
	return wrapped
}

// settleInbox finishes the raw S3 upload a case came from: deleted when the
// case is a valid PQR (its data now lives encrypted in the case), otherwise
// tagged pqr-status=quarantine so the 1-day lifecycle rule removes it.
func (w *Worker) settleInbox(ctx context.Context, c domain.PqrCase, quarantineReason string) {
	if c.SourceUploadID == "" || w.Inbox == nil {
		return
	}
	key := ingest.InboxKey(c.TenantID, c.SourceUploadID)
	var err error
	if quarantineReason == "" {
		err = w.Inbox.Delete(ctx, key)
	} else {
		err = w.Inbox.SetTags(ctx, key, map[string]string{
			ingest.InboxTagKey: ingest.InboxTagValue, ingest.TagStatus: ingest.StatusQuarantine,
			ingest.TagReason: quarantineReason, ingest.TagCase: c.ID, ingest.TagFormat: c.SourceFormat,
		})
	}
	if err != nil && !errors.Is(err, ingest.ErrObjectNotFound) {
		log.Printf("worker: inbox object for case %s: %v", c.ID, err)
	}
}

// AuditObjection compares the petitioner's objection with the response it
// disputes and flags the unresolved points for the second-level reviewer. It
// also seeds the draft editor with a supplemental-response outline. A human
// still writes and approves the supplemental response.
func (w *Worker) AuditObjection(ctx context.Context, tenantID, caseID string) error {
	c, err := w.Store.GetPqrCase(ctx, tenantID, caseID)
	if err != nil {
		return err
	}
	if c.Status != domain.StatusObjected || c.SecondReviewCompleted ||
		(c.ObjectionReview != nil && c.ObjectionReview.ForReopenCount == c.ReopenCount) {
		return nil // idempotent: closed meanwhile, or this objection was already reviewed
	}
	in := ai.ObjectionInput{Radicado: c.RadicadoNumber, Subject: c.Subject, OriginalBody: c.RawBody,
		PriorResponse: c.FinalResponse, Objection: c.ObjectionReason}
	source := "heuristic"
	var findings ai.ObjectionFindings
	if r, ok := w.Analyzer.(ai.ObjectionReviewer); ok {
		findings, err = r.ReviewObjection(ctx, in)
		if errors.Is(err, ai.ErrGuardrailBlocked) {
			c.SecurityFlags = append(c.SecurityFlags, security.FlagGuardrailBlocked+":OBJECTION")
		}
		if err == nil {
			source = w.Analyzer.Name()
		}
	}
	if source == "heuristic" {
		findings = ai.ReviewObjectionHeuristic(in)
	}
	review := &domain.ObjectionReview{
		UnresolvedPoints: findings.UnresolvedPoints, Summary: findings.Summary, Source: source,
		GeneratedAt: w.now(), ForReopenCount: c.ReopenCount,
	}
	draft := ai.SupplementalDraft(c.RadicadoNumber, c.Subject, findings)
	// The reviewer may already be editing: retry on a concurrent save, keep their draft.
	for i := 0; i < 3; i++ {
		c.ObjectionReview = review
		if c.DraftResponse == "" || c.DraftResponse == c.FinalResponse {
			c.DraftResponse = draft
		}
		err = w.Store.UpdatePqrCase(ctx, &c, domain.StatusObjected)
		if !errors.Is(err, repository.ErrConflict) {
			return err
		}
		if c, err = w.Store.GetPqrCase(ctx, tenantID, caseID); err != nil {
			return err
		}
		if c.Status != domain.StatusObjected || c.SecondReviewCompleted {
			return nil
		}
	}
	return err
}
