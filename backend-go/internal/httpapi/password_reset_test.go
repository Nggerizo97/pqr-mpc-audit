package httpapi

import (
	"regexp"
	"strings"
	"testing"
)

func lastResetCode(t *testing.T, e *env, to string) string {
	t.Helper()
	e.mail.mu.Lock()
	defer e.mail.mu.Unlock()
	for i := len(e.mail.sent) - 1; i >= 0; i-- {
		m := e.mail.sent[i]
		if m.Kind == "PASSWORD_RESET" && len(m.To) == 1 && m.To[0] == to {
			if c := regexp.MustCompile(`\b\d{6}\b`).FindString(m.Text); c != "" {
				return c
			}
		}
	}
	t.Fatalf("no reset email for %s", to)
	return ""
}

func TestPasswordResetLocal(t *testing.T) {
	e := newEnv(t)
	e.signup("Conjunto Reset", "900.777.888-1", "admin@reset.co")

	// Unknown emails get the same 202 and no email: no account discovery.
	e.call("POST", "/v1/auth/password/forgot", "", "", map[string]string{"email": "nobody@reset.co"}, 202, nil)
	e.call("POST", "/v1/auth/password/forgot", "", "", map[string]string{"email": "admin@reset.co"}, 202, nil)
	code := lastResetCode(t, e, "admin@reset.co")
	for _, m := range e.mail.sent {
		if m.To[0] == "nobody@reset.co" {
			t.Fatal("reset email sent to an unknown address")
		}
	}

	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	r := e.call("POST", "/v1/auth/password/reset", "", "", map[string]string{"email": "admin@reset.co", "code": wrong, "newPassword": "N3w-Strong-Pass"}, 400, nil)
	if !strings.Contains(r["error"].(map[string]any)["code"].(string), "invalid_code") {
		t.Fatalf("wrong code: %v", r)
	}
	e.call("POST", "/v1/auth/password/reset", "", "", map[string]string{"email": "admin@reset.co", "code": code, "newPassword": "weak"}, 400, nil)
	e.call("POST", "/v1/auth/password/reset", "", "", map[string]string{"email": "admin@reset.co", "code": code, "newPassword": "N3w-Strong-Pass"}, 200, nil)

	// Code is single use; old password stops working, new one works.
	e.call("POST", "/v1/auth/password/reset", "", "", map[string]string{"email": "admin@reset.co", "code": code, "newPassword": "An0ther-Strong-Pass"}, 400, nil)
	e.call("POST", "/v1/auth/login", "", "", map[string]string{"email": "admin@reset.co", "password": "Str0ng-Passw0rd"}, 401, nil)
	tok := e.call("POST", "/v1/auth/login", "", "", map[string]string{"email": "admin@reset.co", "password": "N3w-Strong-Pass"}, 200, nil)["token"].(string)

	var audit struct{ Items []struct{ Action string } }
	e.call("GET", "/v1/console/audit", tok, "", nil, 200, &audit)
	found := false
	for _, a := range audit.Items {
		found = found || a.Action == "PASSWORD_RESET"
	}
	if !found {
		t.Fatalf("PASSWORD_RESET not audited: %+v", audit.Items)
	}
}

func TestPasswordResetCodeBurnsAfterTooManyTries(t *testing.T) {
	e := newEnv(t)
	e.signup("Conjunto Burn", "900.777.999-2", "admin@burn.co")
	e.call("POST", "/v1/auth/password/forgot", "", "", map[string]string{"email": "admin@burn.co"}, 202, nil)
	code := lastResetCode(t, e, "admin@burn.co")
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	for i := 0; i < 5; i++ {
		e.call("POST", "/v1/auth/password/reset", "", "", map[string]string{"email": "admin@burn.co", "code": wrong, "newPassword": "N3w-Strong-Pass"}, 400, nil)
	}
	// Five failures burn the code (the per-IP limiter would also block now).
	e.call("POST", "/v1/auth/password/reset", "", "", map[string]string{"email": "admin@burn.co", "code": code, "newPassword": "N3w-Strong-Pass"}, 400, nil)
}
