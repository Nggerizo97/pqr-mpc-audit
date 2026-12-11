package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/mcp"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/security"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/sla"
)

// MockAnalyzer is a deterministic keyword classifier used when
// USE_LOCAL_MOCKS=true. It emulates the Bedrock prompt-attack guardrail with
// the local injection pre-filter.
type MockAnalyzer struct{}

func (MockAnalyzer) Name() string { return "mock-deterministic" }

var kindKeywords = map[string][]string{
	domain.AreaBilling:     {"factura", "cobro", "cobraron", "cartera", "pago", "cuota", "administración", "administracion", "doble", "duplicad", "saldo", "tarifa", "reembolso", "intereses"},
	domain.AreaMaintenance: {"filtración", "filtracion", "gotera", "techo", "cubierta", "humedad", "daño", "garantía", "garantia", "reparación", "reparacion", "tubería", "tuberia", "ascensor", "grieta", "fisura"},
	domain.AreaLegal:       {"tutela", "abogado", "demanda", "superintendencia", "recurso", "reposición", "reposicion", "apelación", "apelacion", "habeas data", "derecho de petición"},
}

var (
	reRecurso    = regexp.MustCompile(`(?i)recurso|reposici[oó]n|apelaci[oó]n`)
	reReclamo    = regexp.MustCompile(`(?i)reclam|cobr|factur|reembolso|devoluci[oó]n|garant[ií]a|duplicad`)
	reQueja      = regexp.MustCompile(`(?i)queja|inconform|mal servicio|maltrato|grosero|demora`)
	reDocumentos = regexp.MustCompile(`(?i)petici[oó]n\s+de\s+(?:documentos|informaci[oó]n)|copia\s+de\s+(?:actas|documentos|contratos|estados\s+financieros|soportes|expediente)|entrega\s+de\s+(?:documentos|copias)|acceso\s+a\s+(?:documentos|informaci[oó]n)`)
	reConsulta   = regexp.MustCompile(`(?i)petici[oó]n\s+de\s+consulta|consulta\s+(?:jur[ií]dica|formal|conceptual|sobre\s+interpretaci[oó]n)|concepto\s+jur[ií]dico`)
	// rePQRVocabulary: any sign of a customer request. Content without it is
	// treated as irrelevant (the offline stand-in for the model's is_valid_pqr).
	rePQRVocabulary = regexp.MustCompile(`(?i)solicit|reclam|queja|petici|cobr|factur|pago|pagu|cuota|administraci|daño|dano|repar|garant|filtra|gotera|humedad|servicio|saldo|cuenta|contrato|arriendo|inmueble|apartamento|apto|conjunto|copropiedad|recurso|reposici|derecho|devoluci|reembolso|manten|porter|vigilan|ruido|multa|certificad|paz y salvo|consulta|informaci|respuesta|parqueadero|residente|ascensor|request|complaint|claim|refund|invoice|billing|repair|warranty|inquiry`)
)

func (MockAnalyzer) Analyze(_ context.Context, in AnalyzeInput) (Analysis, error) {
	text := in.Subject + "\n" + in.Body
	if hits := security.DetectPromptInjection(text); len(hits) > 0 {
		return Analysis{}, ErrGuardrailBlocked
	}
	lower := strings.ToLower(text)
	a := Analysis{}
	if !rePQRVocabulary.MatchString(text) {
		valid := false
		a.IsValidPQR, a.LegalType = &valid, domain.LegalPeticion
		a.RejectionReason = "El contenido no contiene ninguna solicitud, queja, reclamo o consulta de un cliente (posible archivo equivocado o spam)."
		a.Summary = "Contenido sin relación con una PQR."
		return a, nil
	}
	switch {
	case reRecurso.MatchString(text):
		a.LegalType = domain.LegalRecurso
	case reReclamo.MatchString(text):
		a.LegalType = domain.LegalReclamo
	case reQueja.MatchString(text):
		a.LegalType = domain.LegalQueja
	case reDocumentos.MatchString(text):
		a.LegalType = domain.LegalPeticionDocumentos
	case reConsulta.MatchString(text):
		a.LegalType = domain.LegalConsulta
	default:
		a.LegalType = domain.LegalPeticion
	}
	for _, kind := range []string{domain.AreaBilling, domain.AreaMaintenance, domain.AreaLegal} {
		score := 0
		for _, kw := range kindKeywords[kind] {
			score += strings.Count(lower, kw)
		}
		if score > 0 {
			a.Routing = append(a.Routing, RoutingHint{Area: kind, Weight: score})
		}
	}
	switch {
	case strings.Contains(lower, "filtra") || strings.Contains(lower, "gotera") || strings.Contains(lower, "humedad"):
		a.Componente = "IMPERMEABILIZACION"
	case strings.Contains(lower, "grieta") || strings.Contains(lower, "fisura"):
		a.Componente = "ESTRUCTURAL"
	case strings.Contains(lower, "tubería") || strings.Contains(lower, "tuberia") || strings.Contains(lower, "eléctric"):
		a.Componente = "INSTALACIONES"
	}
	subj := in.Subject
	if subj == "" {
		subj = "sin asunto"
	}
	a.Summary = fmt.Sprintf("%s clasificado automáticamente (%s). Asunto: %q. Áreas detectadas: %d.",
		a.LegalType, "motor determinístico local", subj, len(a.Routing))
	return a, nil
}

func (MockAnalyzer) DraftResponse(_ context.Context, in DraftInput) (string, error) {
	return TemplateDraft(in), nil
}

// TemplateDraft builds a formal Spanish response from trusted evidence only.
func TemplateDraft(in DraftInput) string {
	var b strings.Builder
	c := in.Case
	fmt.Fprintf(&b, "Bogotá D.C., %s\n\n", c.CreatedAt.In(sla.Bogota).Format("02/01/2006"))
	fmt.Fprintf(&b, "Señor(a) %s\nRef.: Radicado %s — %s\n\n", RemitterPlaceholder, c.RadicadoNumber, c.Subject)
	fmt.Fprintf(&b, "Respetado(a) %s:\n\n", RemitterPlaceholder)
	fmt.Fprintf(&b, "En atención a su %s, radicado bajo el número %s, %s se permite dar respuesta en los siguientes términos:\n\n",
		strings.ToLower(string(in.Analysis.LegalType)), c.RadicadoNumber, in.Company)
	n := 1
	for _, ev := range in.Evidence {
		if ev.Error != "" {
			continue
		}
		var m map[string]any
		_ = json.Unmarshal(ev.Output, &m)
		switch ev.Tool {
		case mcp.ToolEstadoCartera:
			if dups, _ := m["cobrosDuplicados"].([]any); len(dups) > 0 {
				d, _ := dups[0].(map[string]any)
				fmt.Fprintf(&b, "%d. Cartera: verificamos un cobro duplicado de la %s del periodo %v por %s (facturas %s).\n",
					n, strings.ToLower(fmt.Sprint(d["concepto"])), d["periodo"], formatCOP(toF(d["valorCOP"])), joinAny(d["facturas"]))
			} else {
				fmt.Fprintf(&b, "%d. Cartera: revisamos su estado de cuenta y no encontramos cobros duplicados. Saldo pendiente: %s.\n", n, formatCOP(toF(m["saldoPendienteCOP"])))
			}
			n++
		case mcp.ToolAjusteTarifa:
			fmt.Fprintf(&b, "%d. Ajuste: se emitirá una nota crédito por %s y se revertirán intereses de mora por %s (total %s), que se verán reflejados en su próxima factura.\n",
				n, formatCOP(toF(m["notaCreditoCOP"])), formatCOP(toF(m["interesesMoraRevertidosCOP"])), formatCOP(toF(m["totalAjusteCOP"])))
			n++
		case mcp.ToolGarantia:
			if cub, _ := m["cubierto"].(bool); cub {
				fmt.Fprintf(&b, "%d. Garantía: la %s se encuentra cubierta hasta el %v (%v). Programaremos una visita técnica dentro de %v.\n",
					n, componenteLabel(m["componente"]), m["garantiaHasta"], m["fundamento"], m["visitaTecnicaSLA"])
			} else {
				fmt.Fprintf(&b, "%d. Garantía: la %s tuvo garantía hasta el %v (%v); la reparación se gestionará como mantenimiento con cargo a la copropiedad.\n",
					n, componenteLabel(m["componente"]), m["garantiaHasta"], m["fundamento"])
			}
			n++
		}
	}
	if n == 1 {
		fmt.Fprintf(&b, "%d. Su solicitud fue asignada a: %s, que dará trámite de fondo.\n", n, strings.Join(in.AreaNames, ", "))
	}
	fmt.Fprintf(&b, "\nLa presente respuesta se emite dentro del término legal (vence el %s), de conformidad con la Ley 1755 de 2015.\n\n",
		in.Deadline.In(sla.Bogota).Format("02/01/2006"))
	fmt.Fprintf(&b, "Atentamente,\n\n%s\nÁrea de Atención PQR", in.Company)
	return b.String()
}

func toF(v any) float64 {
	f, _ := v.(float64)
	return f
}

func joinAny(v any) string {
	items, _ := v.([]any)
	parts := make([]string, 0, len(items))
	for _, it := range items {
		parts = append(parts, fmt.Sprint(it))
	}
	return strings.Join(parts, " y ")
}

func componenteLabel(v any) string {
	switch fmt.Sprint(v) {
	case "ESTRUCTURAL":
		return "estabilidad estructural de la obra"
	case "IMPERMEABILIZACION":
		return "impermeabilización de la cubierta"
	case "ACABADOS":
		return "garantía de acabados"
	case "INSTALACIONES":
		return "garantía de instalaciones"
	}
	return strings.ToLower(fmt.Sprint(v))
}
