package service

import "testing"

func TestNITCheckDigit(t *testing.T) {
	// Published NITs: Bancolombia 890903938-8, Ecopetrol 899999068-1, DIAN 800197268-4.
	for base, dv := range map[string]int{"890903938": 8, "899999068": 1, "800197268": 4} {
		if got := nitCheckDigit(base); got != dv {
			t.Errorf("DV(%s) = %d, want %d", base, got, dv)
		}
	}
	for _, in := range []string{"8909039388", "890903938"} {
		if canonicalNIT(in) != "890903938" {
			t.Errorf("canonicalNIT(%s) = %s", in, canonicalNIT(in))
		}
	}
	if canonicalNIT("8909039381") != "8909039381" { // wrong DV: a different 10-digit id, kept as is
		t.Error("wrong DV must not be stripped")
	}
}

func TestCanonicalEmail(t *testing.T) {
	cases := map[string]string{
		"Ana.Gomez+trial2@GMail.com": "anagomez@gmail.com",
		"a.b@googlemail.com":         "ab@gmail.com",
		"laura+x@empresa.co":         "laura@empresa.co",
		"laura.mendez@empresa.co":    "laura.mendez@empresa.co", // dots matter outside Gmail
	}
	for in, want := range cases {
		if got := canonicalEmail(in); got != want {
			t.Errorf("canonicalEmail(%q) = %q, want %q", in, got, want)
		}
	}
}
