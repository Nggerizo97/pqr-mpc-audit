// Package privacy minimizes personal data (Ley 1581 de 2012) in two places:
//
//   - SanitizePII replaces direct identifiers with neutral placeholders before any
//     text is sent to Amazon Bedrock, keeping the legal context the model needs
//     (dates, amounts, laws, tracking numbers) intact.
//   - RedactLog masks the same identifiers in CloudWatch log lines, as a safety
//     net under the rule that handlers log operational metadata only.
//
// All patterns are precompiled. Numbers are only treated as identifiers when
// their shape or a nearby keyword says so, so "Ley 1755 de 2015", "artículo 17",
// "PQR-2026-00001", "$430.000" and dates survive.
package privacy

import (
	"io"
	"log"
	"os"
	"regexp"
	"strings"
	"sync"
)

// Placeholders inserted by SanitizePII.
const (
	EmailPlaceholder   = "[EMAIL_REDACTED]"
	PhonePlaceholder   = "[PHONE_REDACTED]"
	IDPlaceholder      = "[ID_REDACTED]"
	AccountPlaceholder = "[ACCOUNT_REDACTED]"
)

var (
	emailRe = regexp.MustCompile(`(?i)[a-z0-9_.%+\-]+@[a-z0-9.\-]+\.[a-z]{2,}`)
	// PDF extraction can wrap long addresses across a newline right before or after '@'.
	wrappedEmailRe = regexp.MustCompile(`(?i)[a-z0-9_.%+\-]+(?:@\r?\n[ \t]*|\r?\n[ \t]*@)[a-z0-9.\-]+\.[a-z]{2,}`)

	// Keyword-anchored national IDs: C.C., cédula, NIT, T.I., C.E., NUIP, PEP, PPT,
	// RUT, DNI, registro civil, pasaporte, documento/identificación (No./número/#),
	// including Colombian apostrophe million separators (1'020.345.678).
	idKeywordRe = regexp.MustCompile(`(?i)\b(c\.?\s?c\.?|c[eé]dula(?:\s+de\s+(?:ciudadan[ií]a|extranjer[ií]a))?|n\.?\s?i\.?\s?t\.?|t\.?\s?i\.?|c\.?\s?e\.?|n\.?\s?u\.?\s?i\.?\s?p\.?|p\.?\s?e\.?\s?p\.?|p\.?\s?p\.?\s?t\.?|r\.?\s?u\.?\s?t\.?|d\.?\s?n\.?\s?i\.?|registro\s+civil|pasaporte|passport|documento(?:\s+de\s+identidad)?|identificaci[oó]n|doc\.?)` +
		// Up to three connectors between label and number: "No.", "número", "es", "son", "is", "#", ":", "-"
		// ("mi cédula es 1.020.345.678", "cédula número: 52 123 456").
		`(\s*(?:(?:n[o°º]\.?|n[uú]mero|nro\.?|es|son|is|#|:|-)\s*){0,3})` +
		`([A-Z]{0,2}\d[\d.'’\s-]{4,18}\d(?:\s*-\s*\d)?|[A-Z]{1,2}\d{6,9})\b`)
	// NIT with check digit (900.123.456-7 / 900 123 456 - 7 / 80.123.456-7) is unambiguous without a keyword.
	nitRe = regexp.MustCompile(`\b\d{2,3}[.\s]?\d{3}[.\s]?\d{3}\s*-\s*\d\b`)
	// Bank accounts: keyword-anchored (singular/plural ahorro(s), corriente, nómina, common Colombian banks, IBAN/CLABE).
	accountKeywordRe = regexp.MustCompile(`(?i)\b(cuenta(?:\s+bancaria)?(?:\s+(?:de\s+ahorros?|corriente|bancaria|de\s+n[oó]mina|n[oó]mina))?(?:\s+(?:bancolombia|davivienda|bbva|banco\s+de\s+bogot[aá]|banco\s+de\s+occidente|banco\s+popular|av\s*villas|caja\s+social|scotiabank|colpatria|ita[uú]|falabella|nu(?:bank)?|lulo|nequi|daviplata))?|cta\.?(?:\s+(?:de\s+ahorros?|corriente))?|nequi|daviplata|iban|clabe|account|tarjeta(?:\s+de\s+cr[eé]dito|\s+d[eé]bito)?)` +
		`(\s*(?:(?:n[o°º]\.?|n[uú]mero|nro\.?|es|is|#|:)\s*){0,3})` +
		`([A-Z]{0,2}\d[\d\s-]{5,26}\d)\b`)
	// Card numbers: 13-19 digits, optionally grouped, Luhn-valid.
	cardRe = regexp.MustCompile(`\b\d(?:[ -]?\d){12,18}\b`)
	// Colombian phones: mobile 3xx (3-4 or 3-2-2 grouping) and landline 60x, with optional (+57) / +57 / multi-space / hyphen separators.
	phoneRe = regexp.MustCompile(`(?:\(\+?\s?57\)\s*|\+\s?57(?:[\s.]+|\s*-\s*)?|57(?:[\s.]+|\s*-\s*))?(?:\((?:3\d{2}|60\d)\)|3\d{2}|60\d)(?:[\s.]+|\s*-\s*)?\d{3}(?:(?:[\s.]+|\s*-\s*)?\d{4}|(?:[\s.]+|\s*-\s*)\d{2}(?:[\s.]+|\s*-\s*)\d{2})\b`)
	// International E.164 phones with leading '+' (e.g. +573001234567, +14155550199).
	e164Re = regexp.MustCompile(`\+[1-9]\d{7,14}\b`)
	// (card, NIT and phone matches glued to a larger token are skipped: see replaceIsolated)
	// Labelled phones in older 7-digit or international format: "Tel: 345 6789", "Tel/3001234567", "celular 3001234567".
	phoneKeywordRe = regexp.MustCompile(`(?i)\b(tel[eé]fono|tel\.?|cel(?:ular)?\.?|m[oó]vil|whatsapp|phone)(\s*(?:(?:n[o°º]\.?|n[uú]mero|es|is|#|:|/)\s*){0,3})(\+?\(?\d[\d()\s.-]{5,20}\d)\b`)
)

func luhn(digits string) bool {
	sum, double := 0, false
	for i := len(digits) - 1; i >= 0; i-- {
		d := int(digits[i] - '0')
		if double {
			if d *= 2; d > 9 {
				d -= 9
			}
		}
		sum += d
		double = !double
	}
	return sum%10 == 0
}

// isTokenChar reports characters that make a digit run part of a larger token
// (UUIDs, "PQR-2026-00001", "APT-1204", file names), which are never redacted.
func isTokenChar(b byte) bool {
	return b == '-' || b == '_' || b == '/' || (b >= '0' && b <= '9') || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// replaceIsolated replaces matches of re that stand on their own (not glued to
// a larger token) and for which keep returns false.
func replaceIsolated(re *regexp.Regexp, s, placeholder string, keep func(m string) bool) string {
	locs := re.FindAllStringIndex(s, -1)
	if len(locs) == 0 {
		return s
	}
	var b strings.Builder
	last := 0
	for _, l := range locs {
		start, end := l[0], l[1]
		for start < end && (s[start] == ' ' || s[start] == '\t') { // patterns may start with optional separators
			start++
		}
		glued := (start > 0 && isTokenChar(s[start-1]) && s[start] != '+' && s[start] != '(') || (end < len(s) && isTokenChar(s[end]))
		if glued || (keep != nil && keep(s[start:end])) {
			continue
		}
		b.WriteString(s[last:start])
		b.WriteString(placeholder)
		last = end
	}
	b.WriteString(s[last:])
	return b.String()
}

func onlyDigits(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
}

// SanitizePII returns text with emails, Colombian phone numbers, national IDs
// (cédula, NIT, passport) and bank account / card numbers replaced by neutral
// placeholders. It keeps the label ("cédula", "cuenta de ahorros") so the model
// still understands what kind of data the petitioner referred to.
func SanitizePII(text string) string {
	if text == "" {
		return text
	}
	text = wrappedEmailRe.ReplaceAllString(text, EmailPlaceholder)
	text = emailRe.ReplaceAllString(text, EmailPlaceholder)
	text = accountKeywordRe.ReplaceAllString(text, "${1}${2}"+AccountPlaceholder)
	text = idKeywordRe.ReplaceAllStringFunc(text, func(m string) string {
		p := idKeywordRe.FindStringSubmatch(m)
		if len(onlyDigits(p[3])) < 5 { // "C.C. 1234" is not an ID worth hiding (and avoids "doc. 17")
			return m
		}
		return p[1] + p[2] + IDPlaceholder
	})
	text = replaceIsolated(nitRe, text, IDPlaceholder, nil)
	text = replaceIsolated(cardRe, text, AccountPlaceholder, func(m string) bool {
		d := onlyDigits(m)
		return len(d) < 13 || !luhn(d) // only Luhn-valid card numbers
	})
	text = phoneKeywordRe.ReplaceAllString(text, "${1}${2}"+PhonePlaceholder)
	text = replaceIsolated(phoneRe, text, PhonePlaceholder, nil)
	text = replaceIsolated(e164Re, text, PhonePlaceholder, nil)
	return text
}

// CountPII returns how many identifiers SanitizePII masks in text (the
// pii_redaction_events KPI). Placeholders already present are not counted.
func CountPII(text string) int {
	count := func(s string) int {
		n := 0
		for _, ph := range []string{EmailPlaceholder, PhonePlaceholder, IDPlaceholder, AccountPlaceholder} {
			n += strings.Count(s, ph)
		}
		return n
	}
	return max(0, count(SanitizePII(text))-count(text))
}

// MaskEmail keeps the first and last character of the local part and the TLD:
// "carlos.mora97@empresa.co" -> "c***7@e******.co".
func MaskEmail(email string) string {
	local, domain, ok := strings.Cut(email, "@")
	if !ok || local == "" || domain == "" {
		return "***"
	}
	mask := func(s string) string {
		r := []rune(s)
		if len(r) <= 2 {
			return string(r[:1]) + "***"
		}
		return string(r[0]) + strings.Repeat("*", 3) + string(r[len(r)-1])
	}
	host, tld := domain, ""
	if i := strings.LastIndex(domain, "."); i > 0 {
		host, tld = domain[:i], domain[i:]
	}
	hr := []rune(host)
	return mask(local) + "@" + string(hr[0]) + strings.Repeat("*", max(len(hr)-1, 1)) + tld
}

// RedactLog masks personal data in a log line: emails stay recognisable for
// support (masked), the other identifiers become placeholders.
func RedactLog(s string) string {
	s = wrappedEmailRe.ReplaceAllStringFunc(s, func(m string) string {
		return MaskEmail(strings.Join(strings.Fields(m), ""))
	})
	s = emailRe.ReplaceAllStringFunc(s, MaskEmail)
	return SanitizePII(s)
}

// RedactingWriter applies RedactLog to every write. Install it as the
// destination of the standard logger in every Lambda (InstallLogRedaction), so
// a stray error string cannot put an address or an ID into CloudWatch Logs.
type RedactingWriter struct {
	mu  sync.Mutex
	out io.Writer
}

// NewRedactingWriter wraps out.
func NewRedactingWriter(out io.Writer) *RedactingWriter { return &RedactingWriter{out: out} }

func (w *RedactingWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, err := io.WriteString(w.out, RedactLog(string(p))); err != nil {
		return 0, err
	}
	return len(p), nil // callers expect the original length
}

// InstallLogRedaction routes the standard logger through RedactingWriter. Every
// Lambda main calls it first, before anything can be logged.
func InstallLogRedaction() {
	log.SetOutput(NewRedactingWriter(os.Stderr))
}
