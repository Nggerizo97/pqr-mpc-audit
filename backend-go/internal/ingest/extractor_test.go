package ingest

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/ai"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
)

func mustReject(t *testing.T, err error, reason string) {
	t.Helper()
	r, ok := IsReject(err)
	if !ok || r.Reason != reason {
		t.Fatalf("want rejection %s, got %v", reason, err)
	}
}

func TestDetectFormatByMagicBytes(t *testing.T) {
	cases := []struct {
		name   string
		data   []byte
		format Format
		reason string
	}{
		{"pdf", []byte("%PDF-1.4 ..."), FormatPDF, ""},
		{"docx", docx(t, "hola"), FormatDOCX, ""},
		{"xlsx", xlsx(t, [][]string{{"a"}}), FormatXLSX, ""},
		{"txt", []byte("Asunto: hola"), FormatText, ""},
		{"exe renamed .docx", []byte("MZ\x90\x00\x03\x00\x00\x00 This program cannot be run in DOS mode"), FormatUnknown, ReasonExecutable},
		{"elf", []byte("\x7fELF\x02\x01\x01"), FormatUnknown, ReasonExecutable},
		{"shell script", []byte("#!/bin/sh\nrm -rf /"), FormatUnknown, ReasonExecutable},
		{"plain zip", zipOf(t, map[string]string{"notes.txt": "x"}), FormatUnknown, ReasonUnsupported},
		{"macro docm", zipOf(t, map[string]string{"word/document.xml": "<w:document/>", "word/vbaProject.bin": "x"}), FormatUnknown, ReasonMacros},
		{"zip with exe", zipOf(t, map[string]string{"word/document.xml": "<w:document/>", "payload.exe": "MZ"}), FormatUnknown, ReasonExecutable},
		{"legacy doc", []byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1"), FormatUnknown, ReasonUnsupported},
		{"binary", []byte{0x01, 0x00, 0x02, 0x00}, FormatUnknown, ReasonUnsupported},
		{"empty", nil, FormatUnknown, ReasonEmpty},
		{"too big", append([]byte("%PDF-"), make([]byte, MaxFileBytes)...), FormatUnknown, ReasonTooLarge},
	}
	for _, c := range cases {
		f, err := DetectFormat(c.data)
		if c.reason == "" {
			if err != nil || f != c.format {
				t.Errorf("%s: got %q %v", c.name, f, err)
			}
			continue
		}
		if r, ok := IsReject(err); !ok || r.Reason != c.reason {
			t.Errorf("%s: want %s, got %v", c.name, c.reason, err)
		}
	}
}

func TestDocxAndXlsx(t *testing.T) {
	ctx := context.Background()
	e := NewExtractor(nil)
	out, err := e.Extract(ctx, docx(t, complaint...))
	if err != nil || out.Format != FormatDOCX || !strings.Contains(out.Text, "Correo: ana.gomez@example.co\n") {
		t.Fatalf("docx: %q %v", out.Text, err)
	}
	out, err = e.Extract(ctx, xlsx(t, [][]string{
		{"Campo", "Valor"}, {"Nombre", "Carlos Rojas"}, {"Correo", "carlos.rojas@example.co"}, {"Unidad", "APT-0803"},
		{"Asunto", "Cobro de intereses de mora injustificado"}, {"Periodo", "Valor COP"}, {"2026-10", "430000"},
	}))
	if err != nil || out.Format != FormatXLSX || !strings.Contains(out.Text, "Correo\tcarlos.rojas@example.co") || !strings.Contains(out.Text, "2026-10\t430000") {
		t.Fatalf("xlsx: %q %v", out.Text, err)
	}
	req, missing := ParseFields(out.Text)
	if len(missing) > 0 || req.RemitterEmail != "carlos.rojas@example.co" || req.CustomerRef != "APT-0803" || req.RemitterName != "Carlos Rojas" {
		t.Fatalf("fields: %+v missing=%v", req, missing)
	}
}

func TestTextStrategy(t *testing.T) {
	e := NewExtractor(nil)
	out, err := e.Extract(context.Background(), []byte("\xef\xbb\xbf"+strings.Join(complaint, "\n")+"\x07"))
	if err != nil || strings.HasPrefix(out.Text, string(rune(0xfeff))) || strings.Contains(out.Text, "\x07") {
		t.Fatalf("%q %v", out.Text, err)
	}
	req, missing := ParseFields(out.Text)
	if len(missing) > 0 || req.Subject != "Doble cobro de administración y filtración en el techo" || req.RemitterName != "Ana María Gómez" {
		t.Fatalf("%+v %v", req, missing)
	}
	_, err = e.Extract(context.Background(), []byte("Se\xf1or administrador: cobro duplicado")) // Latin-1 "ñ"
	mustReject(t, err, ReasonInvalidUTF8)
	// No email is no longer a rejection: the PQR is filed without one (anonymous, PIN lookup).
	req, missing = ParseFields("Una queja sin correo electrónico del remitente.\nNombre: Pedro Ruiz")
	if len(missing) > 0 || req.RemitterEmail != "" || req.IsAnonymous || req.RemitterName != "Pedro Ruiz" {
		t.Fatalf("no-email document: %+v %v", req, missing)
	}
	_, missing = ParseFields("hola\nqueja\ncobro\ndoble")
	if len(missing) == 0 || missing[0] != "subject" {
		t.Fatalf("missing subject not reported: %v", missing)
	}
}

func TestAnonymousDocuments(t *testing.T) {
	for _, doc := range []string{
		"Queja anónima sobre el manejo de los parqueaderos del conjunto.\nCorreo: vecino@example.co\nNombre: Luis Mora",
		"Asunto: Ruido en el salón comunal\nNombre: Anónimo\nDescripción: fiestas hasta la madrugada todos los sábados.",
		"Presento esta petición de forma anónima: solicito copia del presupuesto anual del conjunto.",
		"Reservo mi identidad. Denuncio cobros irregulares en la cuota extraordinaria de noviembre.",
	} {
		req, missing := ParseFields(doc)
		if len(missing) > 0 || !req.IsAnonymous || req.RemitterEmail != "" || req.RemitterName != "" {
			t.Errorf("not filed anonymously: %q -> %+v %v", doc, req, missing)
		}
	}
	// Mentioning an anonymous third party does not make the petitioner anonymous.
	req, _ := ParseFields("Recibí una llamada anónima amenazante en la portería.\nNombre: Sara Gil\nCorreo: sara@example.co")
	if req.IsAnonymous || req.RemitterEmail != "sara@example.co" {
		t.Fatalf("false positive: %+v", req)
	}
}

func TestXXEIsRejected(t *testing.T) {
	evil := `<?xml version="1.0"?><!DOCTYPE d [<!ENTITY xxe SYSTEM "file:///etc/passwd">]><w:document xmlns:w="w"><w:body><w:p><w:r><w:t>&xxe;</w:t></w:r></w:p></w:body></w:document>`
	_, err := NewExtractor(nil).Extract(context.Background(), zipOf(t, map[string]string{"word/document.xml": evil}))
	mustReject(t, err, ReasonXMLEntities)
	lol := `<?xml version="1.0"?><!DOCTYPE lolz [<!ENTITY lol "lol"><!ENTITY lol2 "&lol;&lol;&lol;">]><sst><si><t>&lol2;</t></si></sst>`
	_, err = NewExtractor(nil).Extract(context.Background(), zipOf(t, map[string]string{"xl/workbook.xml": "<w/>", "xl/sharedStrings.xml": lol,
		"xl/worksheets/sheet1.xml": `<worksheet><sheetData/></worksheet>`}))
	mustReject(t, err, ReasonXMLEntities)
}

func TestZipBombIsRejected(t *testing.T) {
	big := `<w:document xmlns:w="w"><w:body><w:p><w:r><w:t>` + strings.Repeat("A", MaxEntryBytes+10) + `</w:t></w:r></w:p></w:body></w:document>`
	bomb := zipOf(t, map[string]string{"word/document.xml": big})
	if len(bomb) > MaxFileBytes {
		t.Fatalf("test bomb should compress below the upload limit (%d)", len(bomb))
	}
	_, err := NewExtractor(nil).Extract(context.Background(), bomb)
	mustReject(t, err, ReasonZipBomb)

	// A header that lies about the uncompressed size is still caught by the LimitReader.
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	fw, _ := w.CreateHeader(&zip.FileHeader{Name: "word/document.xml", Method: zip.Deflate})
	_, _ = fw.Write([]byte(big))
	_ = w.Close()
	raw := buf.Bytes()
	zr, _ := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	zr.File[0].UncompressedSize64 = 100 // lie
	if _, err := readZipEntry(zr.File[0]); err == nil {
		t.Fatal("lying header must not bypass the decompression limit")
	}
}

func TestTextIsCapped(t *testing.T) {
	paras := make([]string, 0, 400)
	for i := 0; i < 400; i++ {
		paras = append(paras, strings.Repeat("palabra ", 100))
	}
	out, err := NewExtractor(nil).Extract(context.Background(), docx(t, paras...))
	if err != nil || len(out.Text) > MaxTextBytes || len(out.Flags) == 0 || out.Flags[0] != FlagTextTruncated {
		t.Fatalf("len=%d flags=%v err=%v", len(out.Text), out.Flags, err)
	}
}

type fakeOCR struct {
	called bool
	fields domain.IngestRequest
	err    error
}

func (f *fakeOCR) ReadScannedPDF(context.Context, []byte) (domain.IngestRequest, error) {
	f.called = true
	return f.fields, f.err
}

func TestPDFStrategy(t *testing.T) {
	ctx := context.Background()
	for _, flate := range []bool{false, true} {
		out, err := NewExtractor(nil).Extract(ctx, pdfWithStream(textPDF(complaint...), flate))
		if err != nil || !strings.Contains(out.Text, "Correo: ana.gomez@example.co") || !strings.Contains(out.Text, "Asunto: Doble cobro") {
			t.Fatalf("flate=%v: %q %v", flate, out.Text, err)
		}
	}
	_, err := NewExtractor(nil).Extract(ctx, []byte("%PDF-1.7\n1 0 obj << /OpenAction << /S /JavaScript /JS (app.alert(1)) >> >> endobj"))
	mustReject(t, err, ReasonPdfActive)
	// Active content hidden inside a compressed object stream.
	_, err = NewExtractor(nil).Extract(ctx, pdfWithStream("<< /S /JavaScript /JS (app.alert(1)) >>", true))
	mustReject(t, err, ReasonPdfActive)

	scanned := []byte("%PDF-1.4\n5 0 obj << /Type /XObject /Subtype /Image /Filter /DCTDecode /Length 4 >>\nstream\n\xff\xd8\xff\xe0\nendstream\nendobj\n%%EOF")
	_, err = NewExtractor(nil).Extract(ctx, scanned)
	mustReject(t, err, ReasonOCRUnavailable)
	ocr := &fakeOCR{err: ErrOCRUnavailable}
	_, err = NewExtractor(ocr).Extract(ctx, scanned)
	mustReject(t, err, ReasonOCRUnavailable)
	ocr = &fakeOCR{fields: domain.IngestRequest{RemitterName: "Luisa Patiño", RemitterEmail: "luisa@example.co", Subject: "Queja vigilancia", Body: "Texto leído por OCR del documento escaneado."}}
	out, err := NewExtractor(ocr).Extract(ctx, scanned)
	if err != nil || !ocr.called || out.Fields == nil || out.Flags[0] != FlagOCRUsed {
		t.Fatalf("ocr path: %+v %v", out, err)
	}
	_, err = NewExtractor(nil).Extract(ctx, []byte("%PDF-1.4\n%%EOF"))
	mustReject(t, err, ReasonNoText)
	// Text the parser cannot decode (hex strings / custom encodings) falls back to OCR when available.
	hexOnly := pdfWithStream("BT /F1 12 Tf <0041004E0041> Tj ET", true)
	ocr = &fakeOCR{fields: ocr.fields}
	if _, err := NewExtractor(ocr).Extract(ctx, hexOnly); err != nil || !ocr.called {
		t.Fatalf("undecodable-text PDF should use OCR: %v called=%v", err, ocr.called)
	}
}

func TestPDFPageLimitCumulativeBombAndGuardrail(t *testing.T) {
	ctx := context.Background()

	// 1. Declared /Count > MaxPDFPages is rejected before OCR or heavy stream parsing.
	manyPagesDeclared := []byte("%PDF-1.4\n1 0 obj << /Type /Pages /Count 500 /Kids [] >> endobj\n%%EOF")
	_, err := NewExtractor(&fakeOCR{}).Extract(ctx, manyPagesDeclared)
	mustReject(t, err, ReasonTooManyPages)

	// 2. Explicit > MaxPDFPages leaf /Type /Page dictionaries are rejected.
	var leaves strings.Builder
	leaves.WriteString("%PDF-1.4\n")
	for i := 0; i < MaxPDFPages+2; i++ {
		fmt.Fprintf(&leaves, "%d 0 obj << /Type /Page /Parent 1 0 R >> endobj\n", i+2)
	}
	leaves.WriteString("%%EOF")
	_, err = NewExtractor(&fakeOCR{}).Extract(ctx, []byte(leaves.String()))
	mustReject(t, err, ReasonTooManyPages)

	// 3. Cumulative FlateDecode decompression bomb across multiple streams (>24 MB total, each <10 MB).
	var chunk bytes.Buffer
	zw := zlib.NewWriter(&chunk)
	_, _ = zw.Write(bytes.Repeat([]byte("A"), 9<<20))
	_ = zw.Close()
	zbytes := chunk.Bytes()
	var bomb bytes.Buffer
	bomb.WriteString("%PDF-1.4\n")
	for i := 1; i <= 3; i++ {
		fmt.Fprintf(&bomb, "%d 0 obj << /Length %d /Filter /FlateDecode >>\nstream\n", i, len(zbytes))
		bomb.Write(zbytes)
		bomb.WriteString("\nendstream\nendobj\n")
	}
	bomb.WriteString("%%EOF")
	if bomb.Len() > MaxFileBytes {
		t.Fatalf("compressed PDF bomb exceeded upload limit: %d", bomb.Len())
	}
	_, err = NewExtractor(nil).Extract(ctx, bomb.Bytes())
	mustReject(t, err, ReasonZipBomb)

	// 4. OCR prompt-attack block maps to permanent SECURITY_BLOCKED rejection.
	scanned := []byte("%PDF-1.4\n5 0 obj << /Type /XObject /Subtype /Image /Filter /DCTDecode /Length 4 >>\nstream\n\xff\xd8\xff\xe0\nendstream\nendobj\n%%EOF")
	_, err = NewExtractor(&fakeOCR{err: ai.ErrGuardrailBlocked}).Extract(ctx, scanned)
	mustReject(t, err, ReasonSecurityBlocked)
}
