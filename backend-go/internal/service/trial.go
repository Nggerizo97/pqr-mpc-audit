package service

import "strings"

// nitCheckDigit computes the DIAN verification digit (dígito de verificación).
func nitCheckDigit(base string) int {
	weights := []int{3, 7, 13, 17, 19, 23, 29, 37, 41, 43, 47, 53, 59, 67, 71}
	sum := 0
	for i := 0; i < len(base) && i < len(weights); i++ {
		sum += int(base[len(base)-1-i]-'0') * weights[i]
	}
	if r := sum % 11; r > 1 {
		return 11 - r
	} else {
		return r
	}
}

// canonicalNIT drops a trailing DIAN verification digit, so "900.555.123-4",
// "9005551234" and "900555123" are the same company for the free trial.
func canonicalNIT(digits string) string {
	if len(digits) == 10 && nitCheckDigit(digits[:9]) == int(digits[9]-'0') {
		return digits[:9]
	}
	return digits
}

// canonicalEmail folds the aliases one mailbox can use: "+tags" everywhere and
// dots in Gmail addresses.
func canonicalEmail(email string) string {
	email = strings.ToLower(strings.TrimSpace(email))
	at := strings.LastIndexByte(email, '@')
	if at <= 0 {
		return email
	}
	local, domain := email[:at], email[at+1:]
	if i := strings.IndexByte(local, '+'); i > 0 {
		local = local[:i]
	}
	if domain == "gmail.com" || domain == "googlemail.com" {
		local, domain = strings.ReplaceAll(local, ".", ""), "gmail.com"
	}
	return local + "@" + domain
}

// trialKeys are keyed HMACs (server pepper) of the company NIT and the admin
// mailbox. Neither value can be recovered from them.
func (d *Deps) trialKeys(nitKey, email string) []string {
	return []string{
		d.Hasher.EmailIndex("trial-nit:" + canonicalNIT(nitKey)),
		d.Hasher.EmailIndex("trial-email:" + canonicalEmail(email)),
	}
}
