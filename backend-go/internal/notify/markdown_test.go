package notify

import (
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
