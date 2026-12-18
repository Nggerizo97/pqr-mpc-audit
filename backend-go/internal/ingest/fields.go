package ingest

import (
	"regexp"
	"strings"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/security"
)

var (
	emailRe = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
	// "Label: value" or "Label<TAB>value" (Excel rows), Spanish and English labels.
	labelRe = regexp.MustCompile(`(?im)^\s*(nombre(?: completo)?(?: del remitente)?|remitente|solicitante|propietario|name|correo(?: electr[oó]nico)?|e-?mail|email|cliente|c[oó]digo(?: de cliente)?|unidad|apartamento|apto|inmueble|referencia|customer ?ref|ref|asunto|subject|motivo|descripci[oó]n|detalle|mensaje|body)\s*[:\t]\s*(.+?)\s*$`)
	refRe   = regexp.MustCompile(`(?i)\b(APT|APTO|CASA|LOCAL|TORRE)[- ]?\d{1,5}\b`)
	// Explicit anonymity (Ley 1755/2015 art. 16 núm. 2, C-951/2014): "petición anónima", "de forma
	// anónima", "reservo mi identidad", or a name field that just says "Anónimo".
	anonPhraseRe = regexp.MustCompile(`(?i)\b(?:(?:petici[oó]n|queja|reclamo|denuncia|solicitud|pqrs?)\s+an[oó]nim[oa]s?|(?:de\s+(?:forma|manera)|en\s+forma)\s+an[oó]nima|reservo\s+mi\s+identidad|reserva\s+de\s+(?:mi\s+)?identidad)\b`)
	anonNameRe   = regexp.MustCompile(`(?i)^\s*(?:an[oó]nim[oa]|n/?a|no\s+aplica|reservado|sin\s+nombre)\s*\.?\s*$`)
)

const maxBodyRunes = 20000

// ParseFields turns extracted text into a PQR payload. Labelled lines win;
// otherwise the first email address, the first line (subject) and the whole
// text (body) are used. It returns the names of required fields it could not find.
func ParseFields(text string) (domain.IngestRequest, []string) {
	var req domain.IngestRequest
	var bodyParts []string
	identityLines := map[string]bool{} // removed from the body: they live in encrypted fields
	for _, m := range labelRe.FindAllStringSubmatch(text, -1) {
		label, val := strings.ToLower(m[1]), strings.TrimSpace(m[2])
		switch {
		case strings.HasPrefix(label, "nombre"), label == "remitente", label == "solicitante", label == "propietario", label == "name":
			if req.RemitterName == "" {
				req.RemitterName = val
			}
			identityLines[strings.TrimSpace(m[0])] = true
		case strings.HasPrefix(label, "correo"), strings.Contains(label, "mail"):
			if req.RemitterEmail == "" {
				req.RemitterEmail = emailRe.FindString(val)
			}
			identityLines[strings.TrimSpace(m[0])] = true
		case label == "cliente", strings.HasPrefix(label, "c"), label == "unidad", label == "apartamento", label == "apto",
			label == "inmueble", label == "referencia", label == "ref", strings.HasPrefix(label, "customer"):
			if req.CustomerRef == "" {
				req.CustomerRef = strings.ToUpper(strings.ReplaceAll(strings.Fields(val + " ")[0], " ", ""))
			}
		case label == "asunto", label == "subject", label == "motivo":
			if req.Subject == "" {
				req.Subject = val
			}
		default: // descripción / detalle / mensaje / body
			bodyParts = append(bodyParts, val)
		}
	}
	if req.RemitterEmail == "" {
		req.RemitterEmail = emailRe.FindString(text)
	}
	if req.CustomerRef == "" {
		req.CustomerRef = strings.ToUpper(strings.ReplaceAll(refRe.FindString(text), " ", "-"))
	}
	if req.Subject == "" {
		for _, line := range strings.Split(text, "\n") {
			if l := strings.TrimSpace(line); len(l) >= 8 && !emailRe.MatchString(l) {
				req.Subject = l
				break
			}
		}
	}
	// The body is the full document: specialists and the classifier need the
	// complete context, not only the labelled "detalle" cell.
	var kept []string
	for _, line := range strings.Split(text, "\n") {
		if !identityLines[strings.TrimSpace(line)] {
			kept = append(kept, line)
		}
	}
	req.Body = strings.TrimSpace(strings.Join(kept, "\n"))
	if len(bodyParts) > 0 && len(req.Body) < 10 {
		req.Body = strings.Join(bodyParts, "\n")
	}
	if anonPhraseRe.MatchString(text) || (req.RemitterName != "" && anonNameRe.MatchString(req.RemitterName)) {
		req.IsAnonymous = true
	}
	return Normalize(req)
}

// Normalize cleans every field and reports missing required ones. Only the
// subject and the body are required: a document without an email address is
// filed as an anonymous PQR (followed with radicado + PIN on the public portal).
func Normalize(req domain.IngestRequest) (domain.IngestRequest, []string) {
	req.RemitterName = security.CleanSingleLine(req.RemitterName, 120)
	req.RemitterEmail = strings.ToLower(strings.TrimSpace(req.RemitterEmail))
	req.RemitterPhone = strings.TrimSpace(req.RemitterPhone)
	req.CustomerRef = security.CleanSingleLine(req.CustomerRef, 64)
	if strings.ContainsAny(req.CustomerRef, " \t\n/\\") {
		req.CustomerRef = ""
	}
	req.Subject = security.RedactEmails(security.CleanSingleLine(req.Subject, 200))
	req.Body = security.CleanText(req.Body, maxBodyRunes)
	if anonNameRe.MatchString(req.RemitterName) {
		req.RemitterName, req.IsAnonymous = "", true
	}
	if !security.ValidEmail(req.RemitterEmail) {
		req.RemitterEmail = "" // never forward a malformed address (it would be rejected or bounce)
	}
	if !security.ValidE164Phone(req.RemitterPhone) {
		req.RemitterPhone = ""
	}
	if req.IsAnonymous {
		req.RemitterName, req.RemitterEmail, req.RemitterPhone = "", "", ""
	}
	if req.RemitterName == "" && req.RemitterEmail != "" {
		req.RemitterName = "Remitente " + strings.SplitN(req.RemitterEmail, "@", 2)[0]
	}
	var missing []string
	if req.Subject == "" {
		missing = append(missing, "subject")
	}
	if len(req.Body) < 10 {
		missing = append(missing, "body")
	}
	return req, missing
}
