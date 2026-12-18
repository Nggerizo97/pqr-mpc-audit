package privacy

import (
	"bytes"
	"log"
	"strings"
	"testing"
)

func TestSanitizePIIRedactsIdentifiers(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"email", "Escríbame a ana.gomez+pqr@example.co por favor.", "Escríbame a [EMAIL_REDACTED] por favor."},
		{"mobile", "Mi celular es 300 123 4567.", "Mi celular es [PHONE_REDACTED]."},
		{"mobile +57", "Llámeme al +57 315-555-0199 en la tarde.", "Llámeme al [PHONE_REDACTED] en la tarde."},
		{"e164 +57", "WhatsApp directo +573001234567 gracias.", "WhatsApp directo [PHONE_REDACTED] gracias."},
		{"e164 intl", "Contacto exterior +14155552671 o +34612345678.", "Contacto exterior [PHONE_REDACTED] o [PHONE_REDACTED]."},
		{"mobile compact", "WhatsApp 3155550199", "WhatsApp [PHONE_REDACTED]"},
		{"landline 60x", "fijo (601) 234 5678 o", "fijo [PHONE_REDACTED] o"},
		{"landline", "fijo 6012345678 en Bogotá", "fijo [PHONE_REDACTED] en Bogotá"},
		{"labelled 7-digit phone", "Tel: 345 6789", "Tel: [PHONE_REDACTED]"},
		{"cedula dotted", "Yo, Ana Gómez, identificada con C.C. 1.020.345.678 de Bogotá", "Yo, Ana Gómez, identificada con C.C. [ID_REDACTED] de Bogotá"},
		{"cedula word", "cédula de ciudadanía No. 52345678", "cédula de ciudadanía No. [ID_REDACTED]"},
		{"cc plain", "CC 80123456", "CC [ID_REDACTED]"},
		{"nit with keyword", "NIT: 900.555.123-4", "NIT: [ID_REDACTED]"},
		{"nit alone", "la empresa 900555123-4 facturó", "la empresa [ID_REDACTED] facturó"},
		{"passport", "pasaporte AB1234567", "pasaporte [ID_REDACTED]"},
		{"savings account", "consignar en la cuenta de ahorros No. 123-456789-01 de Bancolombia", "consignar en la cuenta de ahorros No. [ACCOUNT_REDACTED] de Bancolombia"},
		{"card", "pagué con la tarjeta 4111 1111 1111 1111 ayer", "pagué con la tarjeta [ACCOUNT_REDACTED] ayer"},
		{"bare luhn card", "número 4539 1488 0343 6467 cobrado", "número [ACCOUNT_REDACTED] cobrado"},
	}
	for _, c := range cases {
		if got := SanitizePII(c.in); got != c.want {
			t.Errorf("%s:\n got  %q\n want %q", c.name, got, c.want)
		}
	}
	if got := SanitizePII("Teléfono: (601) 234 5678"); strings.Contains(got, "234 5678") {
		t.Errorf("labelled landline kept: %q", got)
	}
}

// Legal context, tracking numbers, amounts and dates must survive untouched.
func TestSanitizePIIKeepsLegalContext(t *testing.T) {
	keep := []string{
		"De acuerdo con la Ley 1755 de 2015, artículo 14, y el Decreto 1166 de 2016.",
		"Radicado PQR-2026-00001 del 10/12/2026; ver también PQR-2030-31234.",
		"La Ley 1581 de 2012 y la Ley 142 de 1994 (artículo 152).",
		"Me cobraron $430.000 y luego $1.250.000 en octubre de 2026.",
		"Valor 3.450.000 COP, factura FE-2026-000123, unidad APT-1204, torre 3.",
		"Caso 6c25eae8-5fc6-48c0-a9ad-d0d783811246 y 12345678-1234-4123-8123-123456789012.",
		"Fecha 2026-12-10T15:31:00Z, 15 días hábiles, 5 de diciembre.",
		"Número de cuenta de cobro 2026-11 y documento del 12 de marzo.",
		"Tarjeta de propiedad 4111 1111 1111 1112 no es Luhn.",
	}
	for _, s := range keep {
		if got := SanitizePII(s); got != s {
			t.Errorf("corrupted:\n in  %q\n got %q", s, got)
		}
	}
}

func TestMaskEmail(t *testing.T) {
	for in, want := range map[string]string{
		"carlos.mora97@empresa.co": "c***7@e******.co",
		"ana.gomez@example.co":   "a***z@e******.co",
		"a@b.co":                 "a***@b*.co",
		"not-an-email":           "***",
	} {
		if got := MaskEmail(in); got != want {
			t.Errorf("MaskEmail(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRedactingLogger(t *testing.T) {
	var buf bytes.Buffer
	l := log.New(NewRedactingWriter(&buf), "", 0)
	l.Printf("close-notifier: case=6c25eae8-5fc6-48c0-a9ad-d0d783811246 radicado=PQR-2026-00001 status=FAILED err=MessageRejected: Email address is not verified: carlos.mora97@empresa.co, cel +573001234567, C.C. 52345678")
	out := buf.String()
	for _, leak := range []string{"carlos.mora97@empresa.co", "3001234567", "+573001234567", "52345678"} {
		if strings.Contains(out, leak) {
			t.Fatalf("log leaked %q: %s", leak, out)
		}
	}
	for _, keep := range []string{"c***7@e******.co", "case=6c25eae8-5fc6-48c0-a9ad-d0d783811246", "radicado=PQR-2026-00001", "status=FAILED"} {
		if !strings.Contains(out, keep) {
			t.Fatalf("log lost %q: %s", keep, out)
		}
	}
}

func TestSanitizePIIAuditEdgeCases(t *testing.T) {
	cases := []struct {
		name, in, leak, wantToken string
	}{
		{"wrapped pdf email", "Contacto: ana.gomez@\nexample.co urgente", "ana.gomez", "[EMAIL_REDACTED]"},
		{"singular savings account", "Consignar en cuenta de ahorro 01234567890", "01234567890", "[ACCOUNT_REDACTED]"},
		{"bancolombia account", "Cuenta Bancolombia # 456-789012-34", "456-789012-34", "[ACCOUNT_REDACTED]"},
		{"nequi wallet", "Transferir a Nequi 3109876543", "3109876543", "[ACCOUNT_REDACTED]"},
		{"apostrophe cedula", "Identificada con C.C. 1'020.345.678 de Medellín", "1'020.345.678", "[ID_REDACTED]"},
		{"ppt id", "Documento PPT 76543210", "76543210", "[ID_REDACTED]"},
		{"spaced nit", "NIT 900 123 456 - 7", "900 123 456", "[ID_REDACTED]"},
		{"+57 parenthesized mobile", "Llamar al +57 (300) 123 - 4567", "300", "[PHONE_REDACTED]"},
		{"pair grouped mobile", "Celular 310 234 56 78 hoy", "234 56 78", "[PHONE_REDACTED]"},
		{"slash phone label", "Tel/3001234567", "3001234567", "[PHONE_REDACTED]"},
	}
	for _, tc := range cases {
		got := SanitizePII(tc.in)
		if strings.Contains(got, tc.leak) {
			t.Errorf("%s leaked %q in %q", tc.name, tc.leak, got)
		}
		if !strings.Contains(got, tc.wantToken) {
			t.Errorf("%s missing %q in %q", tc.name, tc.wantToken, got)
		}
	}
}

// Petitioners usually write "mi cédula es …": a connector word between the label
// and the number must not let the identifier through to the AI.
func TestSanitizePIIConnectorWords(t *testing.T) {
	for _, in := range []string{
		"Mi cédula es 1.020.345.678, gracias.",
		"mi número de cédula es 1020345678",
		"cédula número: 52 123 456",
		"mi cuenta de ahorros es 0012 3456 7890",
		"mi teléfono es 345 6789",
		"my passport is AB1234567",
	} {
		out := SanitizePII(in)
		if strings.ContainsAny(strings.Map(func(r rune) rune {
			if r == '[' || r == ']' {
				return -1
			}
			return r
		}, strings.NewReplacer(IDPlaceholder, "", AccountPlaceholder, "", PhonePlaceholder, "").Replace(out)), "0123456789") {
			t.Errorf("%q -> %q: digits of an identifier survived", in, out)
		}
		if CountPII(in) != 1 {
			t.Errorf("CountPII(%q) = %d, want 1", in, CountPII(in))
		}
	}
	if got := SanitizePII("El paquete PQR-2026-00001 llegó el 12 de diciembre de 2026, es 3 veces el pedido."); strings.Contains(got, "REDACTED") {
		t.Errorf("ordinary text was redacted: %q", got)
	}
}

// Underscores are valid in the local part ("maria_del_c@…"); the whole address must go.
func TestEmailsWithUnderscoresAreFullyRedacted(t *testing.T) {
	in := "Escribir a maria_del_c.97@example.co o j_p@empresa.co"
	if out := SanitizePII(in); strings.Contains(out, "maria_") || strings.Contains(out, "j_p") || strings.Count(out, EmailPlaceholder) != 2 {
		t.Errorf("SanitizePII(%q) = %q", in, out)
	}
	if out := RedactLog(in); strings.Contains(out, "maria_del") || strings.Contains(out, "del_c") {
		t.Errorf("RedactLog(%q) = %q", in, out)
	}
}
