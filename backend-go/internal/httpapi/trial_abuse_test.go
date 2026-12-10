package httpapi

import "testing"

func credits(t *testing.T, e *env, tok string) int {
	t.Helper()
	var me struct{ Tenant struct{ CreditsBalance int } }
	e.call("GET", "/v1/console/me", tok, "", nil, 200, &me)
	return me.Tenant.CreditsBalance
}

// Deleting an account and signing up again must not grant the free trial twice,
// whether the NIT is typed with or without its check digit or the email uses
// a "+tag" or Gmail dots.
func TestTrialNotRegrantedAfterAccountDeletion(t *testing.T) {
	e := newEnv(t)
	tok := e.signup("Conjunto Original", "890.903.938-8", "ana.gomez@gmail.com")
	if c := credits(t, e, tok); c != 5 {
		t.Fatalf("first sign-up should get the trial, got %d credits", c)
	}
	e.call("DELETE", "/v1/console/account", tok, "", map[string]string{"confirm": "DELETE"}, 200, nil)

	attempts := []struct{ nit, email string }{
		{"890.903.938-8", "ana.gomez@gmail.com"},  // identical
		{"890903938", "otra.persona@empresa.co"},  // same NIT without check digit, new email
		{"900.111.000-1", "AnaGomez+2@gmail.com"}, // new NIT, same Gmail mailbox
	}
	for i, a := range attempts {
		tok := e.signup("Conjunto Reintento", a.nit, a.email)
		if c := credits(t, e, tok); c != 0 {
			t.Fatalf("attempt %d (%s, %s) got %d free credits again", i, a.nit, a.email, c)
		}
		e.call("DELETE", "/v1/console/account", tok, "", map[string]string{"confirm": "DELETE"}, 200, nil)
	}

	// A genuinely new company and mailbox still gets its trial.
	if c := credits(t, e, e.signup("Otra Empresa", "901.222.333-0", "gerencia@otraempresa.co")); c != 5 {
		t.Fatalf("new company should get the trial, got %d", c)
	}
}
