// Package ai classifies PQRs and drafts responses. The Bedrock implementation
// runs behind Amazon Bedrock Guardrails; the mock implementation is
// deterministic so the full pipeline can be tested offline.
package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/security"
)

// RemitterPlaceholder stands in for the remitter's name in drafts. The real
// name is encrypted at rest and only substituted by pqr-close-notifier at the
// moment the email is sent, so drafts and final responses carry no PII.
const RemitterPlaceholder = "[[REMITENTE]]"

// ErrGuardrailBlocked means the prompt-attack guardrail (or its local
// emulation) intervened. The case must be marked REJECTED_SECURITY.
var ErrGuardrailBlocked = errors.New("guardrail intervened")

// RoutingHint is the model's (untrusted) routing suggestion.
type RoutingHint struct {
	Area   string `json:"area"`
	Weight int    `json:"weight"`
}

// Analysis is the model's (untrusted) classification, validated by Normalize.
type Analysis struct {
	LegalType  domain.LegalType `json:"legalType"`
	Summary    string           `json:"summary"`
	Routing    []RoutingHint    `json:"routing"`
	Componente string           `json:"componente"`
	// IsValidPQR is false when the content is unrelated to any customer
	// request (meme, selfie, blank scan, spam). Missing means true.
	IsValidPQR      *bool  `json:"is_valid_pqr,omitempty"`
	RejectionReason string `json:"rejection_reason,omitempty"`
}

// Valid reports the (defaulted) is_valid_pqr verdict.
func (a Analysis) Valid() bool { return a.IsValidPQR == nil || *a.IsValidPQR }

// AnalyzeInput is what the classifier sees.
type AnalyzeInput struct {
	Subject string
	Body    string
	Areas   []domain.DepartmentArea
}

// ToolEvidence is one MCP result passed to the drafter. Tool output is untrusted,
// even when it came from a configured tenant MCP endpoint.
type ToolEvidence struct {
	Tool   string          `json:"tool"`
	Output json.RawMessage `json:"output"`
	Error  string          `json:"error,omitempty"`
}

// DraftInput is what the response drafter sees.
type DraftInput struct {
	Case      domain.PqrCase
	Analysis  Analysis
	Evidence  []ToolEvidence
	Deadline  time.Time
	Company   string
	AreaNames []string
}

// Analyzer is implemented by MockAnalyzer and BedrockAnalyzer.
type Analyzer interface {
	Analyze(ctx context.Context, in AnalyzeInput) (Analysis, error)
	DraftResponse(ctx context.Context, in DraftInput) (string, error)
	Name() string
}

var componentes = map[string]bool{"ESTRUCTURAL": true, "IMPERMEABILIZACION": true, "ACABADOS": true, "INSTALACIONES": true}

// Normalize validates untrusted model output against the tenant's real areas:
// unknown areas are dropped, weights are clamped and rescaled to sum 100, the
// legal type is forced into the enum, and free text is cleaned and capped.
func Normalize(a Analysis, areas []domain.DepartmentArea) (Analysis, []domain.AreaWeight) {
	if !domain.ValidLegalType(a.LegalType) {
		a.LegalType = domain.LegalPeticion
	}
	a.Summary = security.CleanText(a.Summary, 1200)
	a.RejectionReason = security.CleanText(a.RejectionReason, 300)
	if !a.Valid() && a.RejectionReason == "" {
		a.RejectionReason = "El contenido no corresponde a una petición, queja, reclamo o recurso."
	}
	if !componentes[a.Componente] {
		a.Componente = ""
	}
	byKey := map[string]domain.DepartmentArea{}
	for _, ar := range areas {
		byKey[strings.ToLower(ar.Name)] = ar
		if _, ok := byKey[strings.ToLower(ar.Kind)]; !ok {
			byKey[strings.ToLower(ar.Kind)] = ar
		}
	}
	agg := map[string]int{}
	order := []string{}
	for _, h := range a.Routing {
		ar, ok := byKey[strings.ToLower(strings.TrimSpace(h.Area))]
		if !ok || h.Weight <= 0 {
			continue
		}
		if _, seen := agg[ar.ID]; !seen {
			order = append(order, ar.ID)
		}
		agg[ar.ID] += min(h.Weight, 100)
	}
	if len(agg) == 0 && len(areas) > 0 {
		pick := areas[0]
		for _, ar := range areas {
			if ar.Kind == domain.AreaGeneral || ar.Kind == domain.AreaLegal {
				pick = ar
				break
			}
		}
		agg[pick.ID], order = 100, []string{pick.ID}
	}
	total := 0
	for _, w := range agg {
		total += w
	}
	names := map[string]string{}
	for _, ar := range areas {
		names[ar.ID] = ar.Name
	}
	out := make([]domain.AreaWeight, 0, len(order))
	sum := 0
	for _, id := range order {
		w := int(math.Round(float64(agg[id]) * 100 / float64(total)))
		out = append(out, domain.AreaWeight{AreaID: id, Area: names[id], Weight: w})
		sum += w
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Weight > out[j].Weight })
	if len(out) > 0 {
		out[0].Weight += 100 - sum // absorb rounding
	}
	a.Routing = nil
	for _, w := range out {
		a.Routing = append(a.Routing, RoutingHint{Area: w.Area, Weight: w.Weight})
	}
	return a, out
}

// extractJSON returns the outermost {...} in s (models sometimes wrap JSON in prose).
func extractJSON(s string) (string, error) {
	i, j := strings.Index(s, "{"), strings.LastIndex(s, "}")
	if i < 0 || j <= i {
		return "", fmt.Errorf("no JSON object in model output")
	}
	return s[i : j+1], nil
}

func formatCOP(v float64) string {
	n := int64(v)
	s := fmt.Sprint(n)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	return "$" + b.String()
}
