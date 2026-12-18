package security

import (
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"
)

// MaskEmail returns a deterministic, display-safe form of an email:
// jorge.restrepo@example.co -> j***o@e******.co, camila.torres@empresa.co -> c***s@e******.co.
func MaskEmail(email string) string {
	email = strings.TrimSpace(email)
	at := strings.LastIndex(email, "@")
	if at <= 0 || at == len(email)-1 {
		return "***"
	}
	local, domain := email[:at], email[at+1:]
	ml := firstRune(local) + "***"
	if utf8.RuneCountInString(local) > 1 {
		ml += lastRune(local)
	}
	label, rest := domain, ""
	if i := strings.Index(domain, "."); i > 0 {
		label, rest = domain[:i], domain[i:]
	}
	n := utf8.RuneCountInString(label)
	return ml + "@" + firstRune(label) + strings.Repeat("*", max(n-1, 1)) + rest
}

var twoDigitCC = map[string]bool{
	"20": true, "27": true, "30": true, "31": true, "32": true, "33": true, "34": true, "36": true, "39": true,
	"40": true, "41": true, "43": true, "44": true, "45": true, "46": true, "47": true, "48": true, "49": true,
	"51": true, "52": true, "53": true, "54": true, "55": true, "56": true, "57": true, "58": true,
	"60": true, "61": true, "62": true, "63": true, "64": true, "65": true, "66": true,
	"81": true, "82": true, "84": true, "86": true, "90": true, "91": true, "92": true, "93": true, "94": true, "95": true, "98": true,
}

// MaskPhone masks an E.164 phone number keeping country code, first subscriber digit and last two digits:
// "+573001234567" -> "+57 3** *** **67".
func MaskPhone(phone string) string {
	phone = strings.TrimSpace(phone)
	if !ValidE164Phone(phone) {
		return "***"
	}
	digits := phone[1:]
	ccLen := 3
	switch {
	case digits[0] == '1' || digits[0] == '7':
		ccLen = 1
	case len(digits) >= 2 && twoDigitCC[digits[:2]]:
		ccLen = 2
	}
	if len(digits)-ccLen < 4 {
		ccLen = max(1, len(digits)-4)
	}
	cc, sub := digits[:ccLen], digits[ccLen:]
	masked := sub[:1] + strings.Repeat("*", len(sub)-3) + sub[len(sub)-2:]
	var groups []string
	i := 0
	for len(masked)-i > 4 {
		groups = append(groups, masked[i:i+3])
		i += 3
	}
	groups = append(groups, masked[i:])
	return "+" + cc + " " + strings.Join(groups, " ")
}

// MaskName keeps the first letter of each word: "Ana María Gómez" -> "A** M**** G****".
func MaskName(name string) string {
	words := strings.Fields(name)
	for i, w := range words {
		n := utf8.RuneCountInString(w)
		words[i] = firstRune(w) + strings.Repeat("*", max(n-1, 1))
	}
	if len(words) == 0 {
		return "***"
	}
	return strings.Join(words, " ")
}

// MaskURL hides everything but the scheme, the first and last host labels:
// https://mcp.acme-backoffice.co/rpc/v2 -> https://mcp.••••••••.co/••••
func MaskURL(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "••••"
	}
	host := u.Hostname()
	labels := strings.Split(host, ".")
	masked := "••••••••"
	if len(labels) >= 3 {
		masked = labels[0] + ".••••••••." + labels[len(labels)-1]
	} else if len(labels) == 2 {
		masked = "••••••••." + labels[1]
	}
	out := u.Scheme + "://" + masked
	if u.Path != "" && u.Path != "/" {
		out += "/••••"
	}
	return out
}

// ShortUserID renders a non-identifying actor label such as usr_8f2a.
func ShortUserID(id string) string {
	id = strings.TrimPrefix(id, "usr_")
	clean := strings.ReplaceAll(id, "-", "")
	if len(clean) > 4 {
		clean = clean[:4]
	}
	return "usr_" + clean
}

func firstRune(s string) string {
	r, _ := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError {
		return "*"
	}
	return string(r)
}

func lastRune(s string) string {
	r, _ := utf8.DecodeLastRuneInString(s)
	if r == utf8.RuneError {
		return "*"
	}
	return string(r)
}

var emailInText = regexp.MustCompile(`[A-Za-z0-9_.%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)

// RedactEmails masks every email address inside free text, so identities
// written in the body of a PQR are not stored or displayed in clear text.
func RedactEmails(text string) string {
	return emailInText.ReplaceAllStringFunc(text, MaskEmail)
}
