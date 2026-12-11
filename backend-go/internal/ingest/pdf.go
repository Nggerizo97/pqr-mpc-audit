package ingest

import (
	"bytes"
	"compress/zlib"
	"context"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/ai"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/security"
)

// DocumentReader extracts PQR fields from a scanned (image-only) PDF using a
// multimodal model (Amazon Nova Lite through Bedrock in AWS).
type DocumentReader interface {
	ReadScannedPDF(ctx context.Context, pdf []byte) (domain.IngestRequest, error)
}

// ErrOCRUnavailable is returned by readers that cannot do OCR (local mocks).
var ErrOCRUnavailable = errors.New("OCR is not available in this environment")

// MinTextRunes below which a PDF with images is treated as scanned.
const MinTextRunes = 30

// PDFStrategy rejects active content, extracts text from content streams
// (uncompressed or FlateDecode) and falls back to OCR for scanned PDFs.
type PDFStrategy struct{ OCR DocumentReader }

func (*PDFStrategy) Format() Format { return FormatPDF }

func (p *PDFStrategy) Extract(ctx context.Context, data []byte) (Extracted, error) {
	if names := security.ScanPDF(data); len(names) > 0 {
		return Extracted{}, reject(ReasonPdfActive, "PDF contains active content: /%s", strings.Join(names, ", /"))
	}
	if pages := countPDFPages(data); pages > MaxPDFPages {
		return Extracted{}, reject(ReasonTooManyPages, "PDF exceeds the %d-page limit (%d pages)", MaxPDFPages, pages)
	}
	text, hasImages, err := pdfText(data)
	if err != nil {
		return Extracted{}, err
	}
	letters := 0
	for _, r := range text {
		if unicode.IsLetter(r) {
			letters++
		}
	}
	if letters >= MinTextRunes {
		var t textBuilder
		t.WriteString(text)
		return t.result(FormatPDF), nil
	}
	// No usable text: either a scanned PDF (images) or text drawn with custom
	// font encodings this parser does not decode (common in Word exports).
	// Both are handed to the multimodal reader when it is available.
	if p.OCR == nil {
		if !hasImages {
			return Extracted{}, reject(ReasonNoText, "the PDF has no readable text")
		}
		return Extracted{}, reject(ReasonOCRUnavailable, "scanned PDF: OCR is not configured")
	}
	fields, err := p.OCR.ReadScannedPDF(ctx, data)
	if errors.Is(err, ErrOCRUnavailable) {
		return Extracted{}, reject(ReasonOCRUnavailable, "scanned PDF: OCR requires Amazon Bedrock (not available in local mode)")
	}
	if errors.Is(err, ai.ErrGuardrailBlocked) {
		return Extracted{}, reject(ReasonSecurityBlocked, "scanned PDF blocked by prompt-attack security filter")
	}
	if err != nil {
		return Extracted{}, err // transient: let the event be retried
	}
	return Extracted{Format: FormatPDF, Fields: &fields, Text: fields.Body, Flags: []string{FlagOCRUsed}}, nil
}

var (
	pdfLeafPageRe  = regexp.MustCompile(`/Type\s*/Page(?:[^A-Za-z0-9]|$)`)
	pdfPagesNodeRe = regexp.MustCompile(`/Type\s*/Pages(?:[^A-Za-z0-9]|$)`)
	pdfCountValRe  = regexp.MustCompile(`/Count\s+(\d+)`)
)

func countPDFPages(buf []byte) int {
	leaves := len(pdfLeafPageRe.FindAllIndex(buf, -1))
	maxDeclared := 0
	for _, loc := range pdfPagesNodeRe.FindAllIndex(buf, -1) {
		from := max(0, loc[0]-256)
		to := min(len(buf), loc[1]+512)
		window := buf[from:to]
		if k := bytes.LastIndex(window[:loc[0]-from], []byte("<<")); k >= 0 {
			window = window[k:]
		}
		if end := bytes.Index(window, []byte("endobj")); end >= 0 {
			window = window[:end]
		}
		for _, m := range pdfCountValRe.FindAllSubmatch(window, -1) {
			if n, err := strconv.Atoi(string(m[1])); err == nil && n > maxDeclared && n <= 1_000_000 {
				maxDeclared = n
			}
		}
	}
	if maxDeclared > leaves {
		return maxDeclared
	}
	return leaves
}

// pdfText walks "stream ... endstream" objects, inflating FlateDecode streams
// (bounded), and collects strings shown by text operators (Tj, TJ, ', ").
func pdfText(data []byte) (string, bool, error) {
	var out textBuilder
	hasImages := bytes.Contains(data, []byte("/Image"))
	pos := 0
	streams := 0
	totalInflated := 0
	inflatedPages := 0
	for {
		i := bytes.Index(data[pos:], []byte("stream"))
		if i < 0 {
			break
		}
		start := pos + i
		// skip "endstream" occurrences
		if start >= 3 && string(data[start-3:start]) == "end" {
			pos = start + 6
			continue
		}
		streams++
		if streams > MaxPDFStreams {
			return "", false, reject(ReasonZipBomb, "PDF exceeds maximum stream count (%d)", MaxPDFStreams)
		}
		bodyStart := start + len("stream")
		if bodyStart < len(data) && data[bodyStart] == '\r' {
			bodyStart++
		}
		if bodyStart < len(data) && data[bodyStart] == '\n' {
			bodyStart++
		}
		end := bytes.Index(data[bodyStart:], []byte("endstream"))
		if end < 0 {
			break
		}
		body := data[bodyStart : bodyStart+end]
		dictFrom := max(0, start-2048)
		dict := data[dictFrom:start]
		if k := bytes.LastIndex(dict, []byte("obj")); k >= 0 {
			dict = dict[k:]
		}
		pos = bodyStart + end + len("endstream")

		if bytes.Contains(dict, []byte("/Image")) || bytes.Contains(dict, []byte("/DCTDecode")) {
			hasImages = true
			continue
		}
		content := body
		if bytes.Contains(dict, []byte("/FlateDecode")) {
			zr, err := zlib.NewReader(bytes.NewReader(body))
			if err != nil {
				continue
			}
			remLimit := min(MaxEntryBytes, MaxTotalDecompressedBytes-totalInflated)
			b, err := io.ReadAll(io.LimitReader(zr, int64(remLimit)+1))
			zr.Close()
			if len(b) > remLimit {
				return "", false, reject(ReasonZipBomb, "PDF streams exceed the decompression limit")
			}
			totalInflated += len(b)
			if err != nil && len(b) == 0 {
				continue
			}
			// Object streams can hide /JavaScript or excessive page counts from the raw-byte scan.
			if names := security.ScanPDF(b); len(names) > 0 {
				return "", false, reject(ReasonPdfActive, "compressed PDF stream contains active content: /%s", strings.Join(names, ", /"))
			}
			if p := countPDFPages(b); p > 0 {
				inflatedPages += p
				if inflatedPages > MaxPDFPages {
					return "", false, reject(ReasonTooManyPages, "PDF exceeds the %d-page limit", MaxPDFPages)
				}
			}
			content = b
		} else if bytes.Contains(dict, []byte("/Filter")) {
			continue // other filters (LZW, ASCII85, ...) are not decoded
		}
		extractTextOps(content, &out)
		if out.truncated {
			break
		}
	}
	return strings.TrimSpace(out.b.String()), hasImages, nil
}

// extractTextOps is a small tokenizer for PDF content streams. It understands
// literal strings (with escapes and nesting) and the text-showing operators.
func extractTextOps(c []byte, out *textBuilder) {
	var pending []string
	inText := false
	for i := 0; i < len(c); {
		ch := c[i]
		switch {
		case ch == '(':
			s, n := readLiteral(c[i:])
			pending = append(pending, s)
			i += n
		case ch == '%': // comment
			for i < len(c) && c[i] != '\n' && c[i] != '\r' {
				i++
			}
		case ch == '[' || ch == ']':
			i++
		case ch == '-' || (ch >= '0' && ch <= '9') || ch == '.':
			j := i
			for j < len(c) && (c[j] == '-' || c[j] == '.' || (c[j] >= '0' && c[j] <= '9')) {
				j++
			}
			// large negative kerning inside TJ arrays separates words
			if num := string(c[i:j]); strings.HasPrefix(num, "-") && len(num) >= 4 && len(pending) > 0 {
				pending = append(pending, " ")
			}
			i = j
		case (ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z') || ch == '\'' || ch == '"' || ch == '*':
			j := i
			for j < len(c) && ((c[j] >= 'A' && c[j] <= 'Z') || (c[j] >= 'a' && c[j] <= 'z') || c[j] == '\'' || c[j] == '"' || c[j] == '*') {
				j++
			}
			op := string(c[i:j])
			switch op {
			case "BT":
				inText = true
			case "ET":
				inText = false
				out.WriteString("\n")
			case "Tj", "TJ":
				if inText {
					out.WriteString(strings.Join(pending, ""))
				}
			case "'", "\"":
				if inText {
					out.WriteString("\n" + strings.Join(pending, ""))
				}
			case "Td", "TD", "T*", "Tm":
				if inText {
					out.WriteString("\n")
				}
			}
			pending = pending[:0]
			i = j
		default:
			i++
		}
	}
}

// readLiteral parses a PDF literal string starting at '(' and returns it plus
// the number of bytes consumed. Bytes are decoded as PDFDocEncoding/Latin-1.
func readLiteral(c []byte) (string, int) {
	var b strings.Builder
	depth := 0
	i := 0
	for i < len(c) {
		ch := c[i]
		switch {
		case ch == '(':
			if depth > 0 {
				b.WriteByte('(')
			}
			depth++
			i++
		case ch == ')':
			depth--
			i++
			if depth == 0 {
				return b.String(), i
			}
			b.WriteByte(')')
		case ch == '\\' && i+1 < len(c):
			n := c[i+1]
			i += 2
			switch n {
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case 'b', 'f':
			case '\r', '\n': // line continuation
			default:
				if n >= '0' && n <= '7' {
					v := int(n - '0')
					for k := 0; k < 2 && i < len(c) && c[i] >= '0' && c[i] <= '7'; k++ {
						v = v*8 + int(c[i]-'0')
						i++
					}
					b.WriteRune(rune(v & 0xff))
				} else {
					b.WriteByte(n)
				}
			}
		default:
			if ch < 0x80 {
				b.WriteByte(ch)
			} else {
				b.WriteRune(rune(ch)) // Latin-1 → UTF-8
			}
			i++
		}
	}
	return b.String(), i
}
