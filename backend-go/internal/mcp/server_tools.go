package mcp

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/sla"
)

// Server is the reference MCP server ("pqr-mcp-server-demo"). It simulates the
// operational systems of a Colombian property-management company. Every tool
// is read-only or a pure computation; none of them can send email or close cases.
type Server struct {
	// SharedToken, if set, must be sent as "Authorization: Bearer <token>".
	SharedToken string
	Now         func() time.Time
	// SimulatedLatency, if > 0, adds a deterministic per-tool delay so local
	// demos show realistic back-office latencies and the effect of concurrency.
	SimulatedLatency time.Duration
}

func obj(props map[string]any, required ...string) map[string]any {
	return map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}
}

var str = map[string]any{"type": "string", "maxLength": 128}

// Tools is the tools/list catalogue.
func Tools() []ToolDef {
	ro := map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true}
	return []ToolDef{
		{ToolEstadoCartera, "Consulta el estado de cartera (facturas, saldo, cobros duplicados) de un cliente/unidad.",
			obj(map[string]any{"tenantId": str, "customerId": str}, "tenantId", "customerId"), ro},
		{ToolGarantia, "Verifica la garantía legal (Ley 1480/2011, Ley 1796/2016) de un componente del inmueble.",
			obj(map[string]any{"tenantId": str, "customerId": str, "componente": map[string]any{"type": "string", "enum": []string{"ESTRUCTURAL", "IMPERMEABILIZACION", "ACABADOS", "INSTALACIONES"}}}, "tenantId", "customerId", "componente"), ro},
		{ToolAjusteTarifa, "Calcula de forma determinística el ajuste/nota crédito por un cobro disputado. No aplica el ajuste.",
			obj(map[string]any{"tenantId": str, "customerId": str, "periodo": str, "montoCOP": map[string]any{"type": "integer", "minimum": 0, "maximum": 1000000000}, "motivo": map[string]any{"type": "string", "enum": []string{"COBRO_DUPLICADO", "ERROR_LECTURA", "OTRO"}}}, "tenantId", "customerId", "montoCOP", "motivo"), ro},
		{ToolDiasHabiles, "Calcula la fecha de vencimiento en días hábiles colombianos. Si se indica tipoPeticion, usa su término legal; de lo contrario usa diasHabiles.",
			obj(map[string]any{
				"tenantId":        str,
				"fechaRadicacion": map[string]any{"type": "string", "format": "date-time"},
				"diasHabiles":     map[string]any{"type": "integer", "minimum": 1, "maximum": 120},
				"tipoPeticion":    map[string]any{"type": "string", "enum": []string{"PETICION", "PETICION_DOCUMENTOS", "DOCUMENTOS", "CONSULTA", "QUEJA", "RECLAMO", "RECURSO"}},
			}, "tenantId", "fechaRadicacion"), ro},
	}
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func writeRPC(w http.ResponseWriter, resp rpcResponse) {
	resp.JSONRPC = "2.0"
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// ServeHTTP handles one JSON-RPC 2.0 request.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.SharedToken != "" {
		hdr := r.Header.Get("Authorization")
		if len(hdr) <= 7 || !strings.EqualFold(hdr[:7], "Bearer ") {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		gotHash := sha256.Sum256([]byte(strings.TrimSpace(hdr[7:])))
		wantHash := sha256.Sum256([]byte(s.SharedToken))
		if subtle.ConstantTimeCompare(gotHash[:], wantHash[:]) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	if err != nil {
		writeRPC(w, rpcResponse{ID: json.RawMessage("null"), Error: &rpcError{-32700, "parse error"}})
		return
	}
	var req rpcRequest
	if err := json.Unmarshal(body, &req); err != nil || req.JSONRPC != "2.0" {
		writeRPC(w, rpcResponse{ID: json.RawMessage("null"), Error: &rpcError{-32600, "invalid request"}})
		return
	}
	if len(req.ID) == 0 { // notification (e.g. notifications/initialized)
		w.WriteHeader(http.StatusAccepted)
		return
	}
	switch req.Method {
	case "initialize":
		writeRPC(w, rpcResponse{ID: req.ID, Result: map[string]any{
			"protocolVersion": ProtocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": "pqr-mcp-server-demo", "version": "1.0.0"},
		}})
	case "tools/list":
		writeRPC(w, rpcResponse{ID: req.ID, Result: map[string]any{"tools": Tools()}})
	case "tools/call":
		var p CallParams
		if err := json.Unmarshal(req.Params, &p); err != nil {
			writeRPC(w, rpcResponse{ID: req.ID, Error: &rpcError{-32602, "invalid params"}})
			return
		}
		// Tenant binding: the tenant in the arguments must be the tenant the
		// caller authenticated as (header injected by the trusted worker).
		if bound := r.Header.Get(TenantBindingHeader); bound == "" || fmt.Sprint(p.Arguments["tenantId"]) != bound {
			writeRPC(w, rpcResponse{ID: req.ID, Result: toolError("tenant binding mismatch")})
			return
		}
		if s.SimulatedLatency > 0 {
			factor := map[string]time.Duration{ToolEstadoCartera: 3, ToolGarantia: 4, ToolAjusteTarifa: 2, ToolDiasHabiles: 1}[p.Name]
			time.Sleep(s.SimulatedLatency * max(factor, 1) / 2)
		}
		out, err := s.call(p)
		if err != nil {
			writeRPC(w, rpcResponse{ID: req.ID, Result: toolError(err.Error())})
			return
		}
		b, _ := json.Marshal(out)
		writeRPC(w, rpcResponse{ID: req.ID, Result: CallResult{Content: []Content{{"text", string(b)}}, StructuredContent: b}})
	default:
		writeRPC(w, rpcResponse{ID: req.ID, Error: &rpcError{-32601, "method not found"}})
	}
}

func toolError(msg string) CallResult {
	return CallResult{Content: []Content{{"text", msg}}, IsError: true}
}

func argString(a map[string]any, k string) (string, error) {
	v, ok := a[k].(string)
	if !ok || v == "" || len(v) > 128 {
		return "", fmt.Errorf("argument %q must be a non-empty string", k)
	}
	return v, nil
}

func argInt(a map[string]any, k string, min, max int) (int, error) {
	f, ok := a[k].(float64)
	if !ok || f != float64(int(f)) || int(f) < min || int(f) > max {
		return 0, fmt.Errorf("argument %q must be an integer in [%d,%d]", k, min, max)
	}
	return int(f), nil
}

func (s *Server) call(p CallParams) (any, error) {
	a := p.Arguments
	if a == nil {
		return nil, fmt.Errorf("missing arguments")
	}
	if _, err := argString(a, "tenantId"); err != nil {
		return nil, err
	}
	switch p.Name {
	case ToolEstadoCartera:
		c, err := argString(a, "customerId")
		if err != nil {
			return nil, err
		}
		return estadoCartera(c), nil
	case ToolGarantia:
		c, err := argString(a, "customerId")
		if err != nil {
			return nil, err
		}
		comp, err := argString(a, "componente")
		if err != nil {
			return nil, err
		}
		return garantia(c, comp, s.now())
	case ToolAjusteTarifa:
		c, err := argString(a, "customerId")
		if err != nil {
			return nil, err
		}
		monto, err := argInt(a, "montoCOP", 0, 1_000_000_000)
		if err != nil {
			return nil, err
		}
		motivo, err := argString(a, "motivo")
		if err != nil {
			return nil, err
		}
		periodo, _ := a["periodo"].(string)
		return ajusteTarifa(c, periodo, monto, motivo)
	case ToolDiasHabiles:
		f, err := argString(a, "fechaRadicacion")
		if err != nil {
			return nil, err
		}
		t, err := time.Parse(time.RFC3339, f)
		if err != nil {
			return nil, fmt.Errorf("fechaRadicacion must be RFC3339")
		}
		var tipo domain.LegalType
		if rawTipo, ok := a["tipoPeticion"]; ok && rawTipo != nil && rawTipo != "" {
			ts, ok := rawTipo.(string)
			if ts == "DOCUMENTOS" {
				ts = string(domain.LegalPeticionDocumentos)
			}
			if !ok || !domain.ValidLegalType(domain.LegalType(ts)) {
				return nil, fmt.Errorf("argument \"tipoPeticion\" is not a valid legal type")
			}
			tipo = domain.LegalType(ts)
		}
		var n int
		if _, hasDays := a["diasHabiles"]; hasDays && a["diasHabiles"] != nil {
			n, err = argInt(a, "diasHabiles", 1, 120)
			if err != nil {
				return nil, err
			}
		}
		if tipo != "" {
			n = sla.LegalBusinessDays[tipo]
		} else if n == 0 {
			return nil, fmt.Errorf("either \"diasHabiles\" or \"tipoPeticion\" is required")
		}
		return diasHabiles(t, n, tipo), nil
	}
	return nil, fmt.Errorf("unknown tool %q", p.Name)
}

// seed derives deterministic pseudo-data from a customer id.
func seed(customerID string) uint64 {
	h := sha256.Sum256([]byte(customerID))
	return binary.BigEndian.Uint64(h[:8])
}

type factura struct {
	Numero   string `json:"numero"`
	Periodo  string `json:"periodo"`
	Concepto string `json:"concepto"`
	ValorCOP int    `json:"valorCOP"`
	Estado   string `json:"estado"`
}

func estadoCartera(customerID string) map[string]any {
	sd := seed(customerID)
	cuota := 380000 + int(sd%8)*10000
	facturas := []factura{
		{fmt.Sprintf("FE-%05d", 10000+sd%9000), "2026-09", "Cuota de administración", cuota, "PAGADA"},
		{fmt.Sprintf("FE-%05d", 11000+sd%9000), "2026-10", "Cuota de administración", cuota, "PAGADA"},
		{fmt.Sprintf("FE-%05d", 11001+sd%9000), "2026-10", "Cuota de administración", cuota, "PENDIENTE"},
		{fmt.Sprintf("FE-%05d", 12000+sd%9000), "2026-11", "Cuota de administración", cuota, "PENDIENTE"},
	}
	interes := cuota * 2 / 100
	duplicado := sd%5 != 0 || strings.HasPrefix(strings.ToUpper(customerID), "APT-") // demo customers always show the duplicate
	if !duplicado {
		facturas = append(facturas[:2], facturas[3])
	}
	saldo := 0
	for _, f := range facturas {
		if f.Estado == "PENDIENTE" {
			saldo += f.ValorCOP
		}
	}
	out := map[string]any{
		"customerId":        customerID,
		"unidad":            fmt.Sprintf("Torre %d - Apto %d", 1+sd%4, 100*(1+sd%12)+sd%4+1),
		"facturas":          facturas,
		"saldoPendienteCOP": saldo,
		"interesesMoraCOP":  0,
		"alDia":             saldo == 0,
		"cobrosDuplicados":  []any{},
	}
	if duplicado {
		out["interesesMoraCOP"] = interes
		out["saldoPendienteCOP"] = saldo + interes
		out["cobrosDuplicados"] = []map[string]any{{
			"periodo": "2026-10", "concepto": "Cuota de administración", "valorCOP": cuota,
			"facturas": []string{facturas[1].Numero, facturas[2].Numero},
		}}
	}
	return out
}

func garantia(customerID, componente string, now time.Time) (map[string]any, error) {
	years := map[string]int{"ESTRUCTURAL": 10, "IMPERMEABILIZACION": 3, "ACABADOS": 1, "INSTALACIONES": 1}
	basis := map[string]string{
		"ESTRUCTURAL":        "Ley 1796 de 2016 (estabilidad de la obra, 10 años)",
		"IMPERMEABILIZACION": "Garantía comercial del constructor (3 años) - Ley 1480 de 2011",
		"ACABADOS":           "Decreto 735 de 2013 (acabados, 1 año)",
		"INSTALACIONES":      "Decreto 735 de 2013 (instalaciones, 1 año)",
	}
	y, ok := years[componente]
	if !ok {
		return nil, fmt.Errorf("componente %q no soportado", componente)
	}
	sd := seed(customerID)
	entrega := time.Date(2024, time.Month(1+sd%12), int(1+sd%28), 0, 0, 0, 0, sla.Bogota)
	vence := entrega.AddDate(y, 0, 0)
	return map[string]any{
		"customerId":       customerID,
		"componente":       componente,
		"fechaEntrega":     entrega.Format("2006-01-02"),
		"garantiaHasta":    vence.Format("2006-01-02"),
		"cubierto":         now.Before(vence),
		"fundamento":       basis[componente],
		"constructora":     "Constructora (datos de demostración)",
		"visitaTecnicaSLA": "5 días hábiles",
	}, nil
}

func ajusteTarifa(customerID, periodo string, monto int, motivo string) (map[string]any, error) {
	var nota, intereses int
	switch motivo {
	case "COBRO_DUPLICADO":
		nota, intereses = monto, monto*2/100 // full credit note + reversal of late-payment interest
	case "ERROR_LECTURA":
		nota = monto * 35 / 100
	case "OTRO":
		nota = 0
	default:
		return nil, fmt.Errorf("motivo %q no soportado", motivo)
	}
	return map[string]any{
		"customerId":                 customerID,
		"periodo":                    periodo,
		"motivo":                     motivo,
		"notaCreditoCOP":             nota,
		"interesesMoraRevertidosCOP": intereses,
		"totalAjusteCOP":             nota + intereses,
		"requiereAprobacionHumana":   true,
		"aplicado":                   false,
	}, nil
}

func diasHabiles(filed time.Time, n int, tipo domain.LegalType) map[string]any {
	filedBogota := filed.In(sla.Bogota)
	due := sla.AddBusinessDays(filedBogota, n)
	firstDay := sla.FirstCountedBusinessDay(filedBogota)
	festivos := []string{}
	startDay := time.Date(filedBogota.Year(), filedBogota.Month(), filedBogota.Day(), 0, 0, 0, 0, sla.Bogota)
	for d := startDay; !d.After(due); d = d.AddDate(0, 0, 1) {
		if name := sla.HolidayName(d); name != "" && d.Weekday() != time.Saturday && d.Weekday() != time.Sunday {
			festivos = append(festivos, d.Format("2006-01-02")+" "+name)
		}
	}
	out := map[string]any{
		"fechaRadicacion":      filedBogota.Format(time.RFC3339),
		"radicadoEnDiaHabil":   sla.IsBusinessDay(filedBogota),
		"primerDiaHabilConteo": firstDay.Format("2006-01-02"),
		"diasHabiles":          n,
		"fechaVencimiento":     due.Format(time.RFC3339),
		"diasCalendario":       sla.CalendarDaysBetween(filedBogota, due),
		"festivosOmitidos":     festivos,
	}
	if tipo != "" {
		out["tipoPeticion"] = string(tipo)
	}
	return out
}
