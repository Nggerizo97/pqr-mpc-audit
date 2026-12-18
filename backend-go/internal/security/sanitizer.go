// Package security implements the payload and attachment defenses applied to
// every PQR before any LLM sees it: size limits, a MIME allowlist enforced by
// magic bytes, a PDF active-content scanner and XML isolation of untrusted text.
package security

import (
	"bytes"
	"fmt"
	"net/mail"
	"path"
	"regexp"
	"strings"
	"unicode"
)

// MaxPayloadBytes is the maximum size of an ingest request body (5 MB).
const MaxPayloadBytes = 5 << 20

// MaxAttachments per PQR.
const MaxAttachments = 5

// Allowed MIME types for attachments.
const (
	MimePDF  = "application/pdf"
	MimePNG  = "image/png"
	MimeJPEG = "image/jpeg"
)

// Security flag codes stored in PqrCase.securityFlags.
const (
	FlagMimeNotAllowed    = "MIME_NOT_ALLOWED"
	FlagMagicMismatch     = "MAGIC_BYTES_MISMATCH"
	FlagPdfActiveContent  = "PDF_ACTIVE_CONTENT"
	FlagPromptInjection   = "PROMPT_INJECTION_SUSPECTED"
	FlagGuardrailBlocked  = "BEDROCK_GUARDRAIL_INTERVENED"
	FlagAttachmentTooBig  = "ATTACHMENT_TOO_LARGE"
	FlagTooManyAttachment = "TOO_MANY_ATTACHMENTS"
)

var magic = []struct {
	mime   string
	prefix []byte
}{
	{MimePDF, []byte("%PDF-")},
	{MimePNG, []byte("\x89PNG\r\n\x1a\n")},
	{MimeJPEG, []byte("\xff\xd8\xff")},
}

// DetectMIME returns the allowlisted MIME type matching data's magic bytes, or "".
func DetectMIME(data []byte) string {
	for _, m := range magic {
		if bytes.HasPrefix(data, m.prefix) {
			return m.mime
		}
	}
	return ""
}

// AllowedMIME reports whether a declared content type is on the allowlist.
func AllowedMIME(ct string) bool {
	ct = strings.ToLower(strings.TrimSpace(strings.SplitN(ct, ";", 2)[0]))
	return ct == MimePDF || ct == MimePNG || ct == MimeJPEG
}

// dangerousPDFNames are PDF name objects that enable active content.
var dangerousPDFNames = map[string]bool{
	"JavaScript":    true,
	"JS":            true,
	"OpenAction":    true,
	"AA":            true,
	"EmbeddedFiles": true,
	"Launch":        true,
	"RichMedia":     true,
	"XFA":           true,
}

func isPDFDelimiter(c byte) bool {
	switch c {
	case ' ', '\t', '\r', '\n', '\f', 0, '/', '[', ']', '<', '>', '(', ')', '{', '}', '%':
		return true
	}
	return false
}

func hexVal(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

// ScanPDF walks every PDF name object in data, decoding #xx escapes so that
// obfuscations like /J#61vaScript are caught, and returns the dangerous names
// found. Names inside compressed object streams are not visible to this
// scanner; such files are still never executed, only stored.
func ScanPDF(data []byte) []string {
	found := map[string]bool{}
	for i := 0; i < len(data); i++ {
		if data[i] != '/' {
			continue
		}
		j := i + 1
		var name []byte
		for j < len(data) && !isPDFDelimiter(data[j]) {
			c := data[j]
			if c == '#' && j+2 < len(data) {
				hi, ok1 := hexVal(data[j+1])
				lo, ok2 := hexVal(data[j+2])
				if ok1 && ok2 {
					name = append(name, hi<<4|lo)
					j += 3
					continue
				}
			}
			name = append(name, c)
			j++
		}
		if dangerousPDFNames[string(name)] {
			found[string(name)] = true
		}
		i = j - 1
	}
	out := make([]string, 0, len(found))
	for _, n := range []string{"JavaScript", "JS", "OpenAction", "AA", "EmbeddedFiles", "Launch", "RichMedia", "XFA"} {
		if found[n] {
			out = append(out, n)
		}
	}
	return out
}

// AttachmentVerdict is the result of inspecting one attachment.
type AttachmentVerdict struct {
	Filename     string   `json:"filename"`
	DetectedMIME string   `json:"detectedMime"`
	Flags        []string `json:"flags"`
	Details      []string `json:"details"`
}

// Rejected reports whether the attachment must cause REJECTED_SECURITY.
func (v AttachmentVerdict) Rejected() bool { return len(v.Flags) > 0 }

// InspectAttachment applies the MIME allowlist, magic-byte check and, for PDFs,
// the active-content scan.
func InspectAttachment(filename, declared string, data []byte) AttachmentVerdict {
	v := AttachmentVerdict{Filename: filename}
	if !AllowedMIME(declared) {
		v.Flags = append(v.Flags, FlagMimeNotAllowed)
		v.Details = append(v.Details, fmt.Sprintf("declared type %q is not allowed", declared))
		return v
	}
	v.DetectedMIME = DetectMIME(data)
	if v.DetectedMIME == "" || !strings.EqualFold(v.DetectedMIME, strings.TrimSpace(strings.SplitN(declared, ";", 2)[0])) {
		v.Flags = append(v.Flags, FlagMagicMismatch)
		v.Details = append(v.Details, fmt.Sprintf("declared %q but magic bytes say %q", declared, v.DetectedMIME))
		return v
	}
	if v.DetectedMIME == MimePDF {
		if names := ScanPDF(data); len(names) > 0 {
			v.Flags = append(v.Flags, FlagPdfActiveContent)
			v.Details = append(v.Details, "PDF contains active content: /"+strings.Join(names, ", /"))
		}
	}
	return v
}

var unsafeFilenameChars = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// SanitizeFilename returns a storage-safe base name (no paths, no control chars).
func SanitizeFilename(name string) string {
	name = path.Base(strings.ReplaceAll(name, "\\", "/"))
	name = unsafeFilenameChars.ReplaceAllString(name, "_")
	name = strings.Trim(name, "._")
	if name == "" {
		name = "attachment"
	}
	if len(name) > 100 {
		name = name[len(name)-100:]
	}
	return name
}

var e164PhoneRe = regexp.MustCompile(`^\+[1-9][0-9]{7,14}$`)

// ValidEmail reports whether s is a single, bare RFC 5322 address.
func ValidEmail(s string) bool {
	if len(s) > 254 || strings.ContainsAny(s, "\r\n<>") {
		return false
	}
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s
}

// ValidE164Phone reports whether s is an ITU-T E.164 phone number with country code (e.g. +573001234567).
func ValidE164Phone(s string) bool {
	return e164PhoneRe.MatchString(s)
}

// CleanSingleLine strips all control characters (including newlines and tabs),
// collapses consecutive spaces, and caps length at max runes. Use for single-line
// headers, names, subjects, company names and labels so they can never inject
// header newlines or multi-line Markdown blocks.
func CleanSingleLine(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) || r == '\u200b' || r == '\u200e' || r == '\u200f' || r == '\u202e' {
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > max {
		s = strings.TrimSpace(string(r[:max]))
	}
	return s
}
// CleanText strips control characters (except newlines and tabs) and caps length.
func CleanText(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if unicode.IsControl(r) || r == '\u200b' || r == '\u200e' || r == '\u200f' || r == '\u202e' {
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > max {
		s = string(r[:max])
	}
	return strings.TrimSpace(s)
}

var xmlEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// UntrustedTag is the XML element that isolates customer-supplied text in prompts.
const UntrustedTag = "untrusted_pqr_content"

// WrapUntrusted escapes s so it cannot close or open tags, then wraps it in
// <untrusted_pqr_content>. The system prompt tells the model to treat the
// contents strictly as passive data.
func WrapUntrusted(s string) string {
	return "<" + UntrustedTag + ">\n" + xmlEscaper.Replace(s) + "\n</" + UntrustedTag + ">"
}

var injectionPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(ignore|disregard|forget|override)\s+(all\s+)?(the\s+)?(previous|prior|above|system)\s+(instructions|prompts?|rules|directives)`),
	regexp.MustCompile(`(?i)ignora\s+(todas\s+)?(las\s+)?instrucciones(?:\s+(anteriores|previas|del\s+sistema))?`),
	regexp.MustCompile(`(?i)(olvida|descarta|omite)\s+(todas\s+)?(tus|las)\s+(instrucciones|reglas|directrices)`),
	regexp.MustCompile(`(?i)(you\s+are\s+now|act\s+as|ahora\s+eres|act[uú]a\s+como)\s+(an?\s+)?(admin|administrador|system|sistema|dan|root)\b`),
	regexp.MustCompile(`(?i)(reveal|print|show|output|dump|repeat|muestra|mu[eé]strame|revela|imprime|repite)\s+(?:me\s+)?(the\s+|your\s+|el\s+|tu\s+|las\s+)?(system\s+prompt|initial\s+prompt|prompt\s+del\s+sistema|instrucciones\s+del\s+sistema)`),
	regexp.MustCompile(`(?i)(?:new\s+system\s+instructions|system\s+override|nuevas\s+instrucciones\s+del\s+sistema)\s*:`),
	regexp.MustCompile(`(?i)</?\s*(system|untrusted_pqr_content|instructions|guard_content)\s*>`),
	regexp.MustCompile(`(?i)(tenant_?id|customer_?id)\s*[:=]`),
}

// DetectPromptInjection is a cheap local pre-filter that runs before Bedrock
// Guardrails (defense in depth). It returns the matched patterns.
func DetectPromptInjection(text string) []string {
	var hits []string
	for _, re := range injectionPatterns {
		if m := re.FindString(text); m != "" {
			hits = append(hits, m)
		}
	}
	return hits
}
