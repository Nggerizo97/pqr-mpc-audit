package notify

import (
	"context"
	"strings"
	"testing"
)

func TestMarkdownToHTMLAndText(t *testing.T) {
	md := "# Respuesta\n\n**Decisión:** se reconoce el *doble cobro*.\nSegunda línea del párrafo.\n\n- Uno\n- Dos con `código`\n\n1. Primero\n2. [Soporte](https://example.co/a?b=1&c=2)\n\n---\n<script>alert(1)</script> __fin__"
	h := MarkdownToHTML(md)
	for _, want := range []string{"<strong>Decisión:</strong>", "<em>doble cobro</em>", "<br>Segunda línea", "<ul", "<li style=\"margin:0 0 6px\">Uno</li>",
		"<code>código</code>", "<ol", `href="https://example.co/a?b=1&amp;c=2"`, "<hr", "&lt;script&gt;", "<strong>fin</strong>"} {
		if !strings.Contains(h, want) {
			t.Errorf("html missing %q:\n%s", want, h)
		}
	}
	if strings.Contains(h, "<script>") || strings.Contains(h, "**") {
		t.Fatalf("unsafe or raw markup in html:\n%s", h)
	}
	txt := MarkdownToText(md)
	for _, want := range []string{"RESPUESTA", "Decisión: se reconoce el doble cobro.", "• Uno", "• Dos con código", "1. Primero", "2. Soporte (https://example.co/a?b=1&c=2)", "fin"} {
		if !strings.Contains(txt, want) {
			t.Errorf("text missing %q:\n%s", want, txt)
		}
	}
	if strings.Contains(txt, "**") || strings.Contains(txt, "__") || strings.Contains(txt, "`") {
		t.Fatalf("raw markup left in text:\n%s", txt)
	}
}

func TestLayoutEscapesActions(t *testing.T) {
	h := Layout(`Asunto "x"`, "<p>ok</p>", []Action{{Label: "Confirmar <b>", URL: "https://s.co/c?a=1&t=x"}}, "Pie\nlínea 2")
	if !strings.Contains(h, `href="https://s.co/c?a=1&amp;t=x"`) || !strings.Contains(h, "Confirmar &lt;b&gt;") || !strings.Contains(h, "Pie<br>línea 2") {
		t.Fatalf("layout:\n%s", h)
	}
}

func TestLayoutRejectsUnsafeActionURLsAndColors(t *testing.T) {
	h := Layout("Asunto", "<p>ok</p>", []Action{
		{Label: "EvilJS", URL: "javascript:alert(1)", Color: "#059669"},
		{Label: "EvilData", URL: "data:text/html,<script>alert(1)</script>", Color: "#059669"},
		{Label: "Good", URL: "https://portal.example.co/consulta?radicado=PQR-1", Color: "red;background:url(https://evil.test)"},
	}, "Pie")
	if strings.Contains(h, "javascript:") || strings.Contains(h, "data:text/html") || strings.Contains(h, "EvilJS") {
		t.Fatalf("unsafe action URL rendered:\n%s", h)
	}
	if strings.Contains(h, "background:url") {
		t.Fatalf("unsafe CSS color rendered:\n%s", h)
	}
	if !strings.Contains(h, `href="https://portal.example.co/consulta?radicado=PQR-1"`) || !strings.Contains(h, "background:#4f46e5") {
		t.Fatalf("valid action missing or color not defaulted:\n%s", h)
	}
	mdHTML := MarkdownToHTML("[Sitio](https://example.co/a)")
	if !strings.Contains(mdHTML, `rel="noopener noreferrer"`) {
		t.Fatalf("markdown link missing rel=noopener noreferrer:\n%s", mdHTML)
	}
}

func TestOutboxMailerStripsHeaderNewlinesAndInvalidRecipients(t *testing.T) {
	m := &OutboxMailer{}
	sent, err := m.Send(context.Background(), Email{
		Kind:    "TEST",
		To:      []string{"ana@example.co"},
		Subject: "Asunto\r\nBcc: evil@attacker.test",
		Text:    "hola",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.ContainsAny(sent.Subject, "\r\n") {
		t.Fatalf("subject kept newline: %q", sent.Subject)
	}
	if len(sent.ToMasked) != 1 {
		t.Fatalf("expected 1 masked recipient, got %v", sent.ToMasked)
	}
	// Fail closed if any recipient carries CRLF header injection or invalid syntax.
	if _, err := m.Send(context.Background(), Email{Kind: "TEST", To: []string{"ana@example.co", "bad\r\nBcc: evil@attacker.test"}, Subject: "ok", Text: "ok"}); err == nil {
		t.Fatal("expected error when any recipient is invalid")
	}
	if _, err := m.Send(context.Background(), Email{Kind: "TEST", To: []string{"invalid\r\nemail"}, Subject: "ok", Text: "ok"}); err == nil {
		t.Fatal("expected error when no valid recipients remain")
	}
}
