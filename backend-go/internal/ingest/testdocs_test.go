package ingest

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"fmt"
	"strings"
	"testing"
)

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, body := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.Write([]byte(body))
	}
	_ = w.Close()
	return buf.Bytes()
}

const ctTypes = `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"/>`

func docx(t *testing.T, paragraphs ...string) []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>`)
	for _, p := range paragraphs {
		b.WriteString(`<w:p><w:r><w:t xml:space="preserve">` + xmlEscape(p) + `</w:t></w:r></w:p>`)
	}
	b.WriteString(`</w:body></w:document>`)
	return zipOf(t, map[string]string{"[Content_Types].xml": ctTypes, "word/document.xml": b.String()})
}

func xmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

func xlsx(t *testing.T, rows [][]string) []byte {
	var shared []string
	idx := map[string]int{}
	var sheet strings.Builder
	sheet.WriteString(`<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	for r, row := range rows {
		sheet.WriteString(fmt.Sprintf(`<row r="%d">`, r+1))
		for c, v := range row {
			ref := fmt.Sprintf("%c%d", 'A'+c, r+1)
			if _, err := fmt.Sscanf(v, "%d", new(int)); err == nil && !strings.ContainsAny(v, " -") {
				sheet.WriteString(fmt.Sprintf(`<c r="%s"><v>%s</v></c>`, ref, v))
				continue
			}
			i, ok := idx[v]
			if !ok {
				i = len(shared)
				idx[v] = i
				shared = append(shared, v)
			}
			sheet.WriteString(fmt.Sprintf(`<c r="%s" t="s"><v>%d</v></c>`, ref, i))
		}
		sheet.WriteString(`</row>`)
	}
	sheet.WriteString(`</sheetData></worksheet>`)
	var ss strings.Builder
	ss.WriteString(`<?xml version="1.0" encoding="UTF-8"?><sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)
	for _, s := range shared {
		ss.WriteString(`<si><t>` + xmlEscape(s) + `</t></si>`)
	}
	ss.WriteString(`</sst>`)
	return zipOf(t, map[string]string{
		"[Content_Types].xml": ctTypes, "xl/workbook.xml": `<workbook/>`,
		"xl/sharedStrings.xml": ss.String(), "xl/worksheets/sheet1.xml": sheet.String(),
	})
}

// pdfWithStream builds a minimal PDF whose page content is text.
func pdfWithStream(content string, flate bool) []byte {
	body := []byte(content)
	filter := ""
	if flate {
		var buf bytes.Buffer
		zw := zlib.NewWriter(&buf)
		_, _ = zw.Write(body)
		_ = zw.Close()
		body, filter = buf.Bytes(), " /Filter /FlateDecode"
	}
	return []byte(fmt.Sprintf("%%PDF-1.4\n1 0 obj << /Type /Catalog /Pages 2 0 R >> endobj\n4 0 obj << /Length %d%s >>\nstream\n%s\nendstream\nendobj\ntrailer << /Root 1 0 R >>\n%%%%EOF", len(body), filter, body))
}

func textPDF(lines ...string) string {
	var b strings.Builder
	b.WriteString("BT /F1 12 Tf 72 720 Td ")
	for i, l := range lines {
		if i > 0 {
			b.WriteString("0 -14 Td ")
		}
		b.WriteString("(" + strings.NewReplacer(`\`, `\\`, "(", `\(`, ")", `\)`).Replace(l) + ") Tj ")
	}
	b.WriteString("ET")
	return b.String()
}

var complaint = []string{
	"Asunto: Doble cobro de administración y filtración en el techo",
	"Nombre: Ana María Gómez",
	"Correo: ana.gomez@example.co",
	"Unidad: APT-1204",
	"Detalle: Me cobraron dos veces la cuota de administración de octubre y hay una filtración en el techo.",
}
