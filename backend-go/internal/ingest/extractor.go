// Package ingest implements pqr-doc-extractor: documents uploaded to the
// tenant S3 inbox (.pdf, .docx, .xlsx, .txt/.csv) are identified by magic
// bytes, sanitized, converted to text with a per-format Strategy, normalized
// into a PQR JSON payload and forwarded to the pqr-ingest-webhook pipeline,
// so credits, PII encryption and MCP dispatch stay in one place.
//
// Only the Go standard library is used for parsing (no CGO).
package ingest

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/security"
)

// Limits (defense against oversized uploads and decompression bombs).
const (
	MaxFileBytes              = 5 << 20  // raw upload
	MaxEntryBytes             = 10 << 20 // one decompressed XML part or PDF stream
	MaxTotalDecompressedBytes = 24 << 20 // cumulative decompressed bytes across all archive parts / PDF streams
	MaxTextBytes              = 250 << 10
	MaxZipEntries             = 1000
	MaxCompressionRatio       = 200
	MaxSheets                 = 20
	MaxPDFPages               = 50
	MaxPDFStreams             = 250
)

// Format is a detected document type.
type Format string

const (
	FormatPDF     Format = "pdf"
	FormatDOCX    Format = "docx"
	FormatXLSX    Format = "xlsx"
	FormatText    Format = "txt"
	FormatUnknown Format = ""
)

// Rejection reasons (stored as S3 object tags and shown in the Test Console).
const (
	ReasonTooLarge        = "FILE_TOO_LARGE"
	ReasonEmpty           = "EMPTY_FILE"
	ReasonUnsupported     = "UNSUPPORTED_FORMAT"
	ReasonExecutable      = "EXECUTABLE_CONTENT"
	ReasonPdfActive       = "PDF_ACTIVE_CONTENT"
	ReasonMacros          = "OFFICE_MACROS"
	ReasonZipBomb         = "ZIP_BOMB_SUSPECTED"
	ReasonXMLEntities     = "XML_ENTITY_DECLARATION"
	ReasonMalformed       = "MALFORMED_DOCUMENT"
	ReasonInvalidUTF8     = "TEXT_NOT_UTF8"
	ReasonNoText          = "NO_EXTRACTABLE_TEXT"
	ReasonTooShort        = "TEXT_TOO_SHORT"
	ReasonOCRUnavailable  = "SCANNED_PDF_OCR_UNAVAILABLE"
	ReasonMissingFields   = "MISSING_REQUIRED_FIELDS"
	ReasonNoCredits       = "NO_CREDITS"
	ReasonIngestRejected  = "INGEST_REJECTED"
	ReasonTooManyPages    = "PDF_TOO_MANY_PAGES"
	ReasonSecurityBlocked = "SECURITY_BLOCKED"
	FlagTextTruncated     = "TEXT_TRUNCATED"
	FlagOCRUsed           = "OCR_BEDROCK_MULTIMODAL"
	FlagAttachmentOmitted = "ORIGINAL_ATTACHMENT_OMITTED"
)

// RejectError is a permanent, explainable extraction failure.
type RejectError struct {
	Reason string
	Detail string
}

func (e *RejectError) Error() string { return e.Reason + ": " + e.Detail }

func reject(reason, format string, a ...any) error {
	return &RejectError{Reason: reason, Detail: fmt.Sprintf(format, a...)}
}

// Extracted is the output of a strategy.
type Extracted struct {
	Format Format
	Text   string
	// Fields is set when a strategy returns structured data directly (OCR).
	Fields *domain.IngestRequest
	Flags  []string
}

// Strategy converts one document format to text.
type Strategy interface {
	Format() Format
	Extract(ctx context.Context, data []byte) (Extracted, error)
}

// DetectFormat identifies a document strictly from its bytes; file names and
// declared content types are never trusted.
func DetectFormat(data []byte) (Format, error) {
	switch {
	case len(data) == 0:
		return FormatUnknown, reject(ReasonEmpty, "the file is empty")
	case len(data) > MaxFileBytes:
		return FormatUnknown, reject(ReasonTooLarge, "files are limited to 5 MB")
	case bytes.HasPrefix(data, []byte("%PDF-")):
		return FormatPDF, nil
	case bytes.HasPrefix(data, []byte("MZ")), bytes.HasPrefix(data, []byte("\x7fELF")),
		bytes.HasPrefix(data, []byte("\xca\xfe\xba\xbe")), bytes.HasPrefix(data, []byte("\xcf\xfa\xed\xfe")),
		bytes.HasPrefix(data, []byte("#!")):
		return FormatUnknown, reject(ReasonExecutable, "executable content is not accepted")
	case bytes.HasPrefix(data, []byte("PK\x03\x04")):
		return detectOOXML(data)
	case bytes.HasPrefix(data, []byte("\xd0\xcf\x11\xe0")):
		return FormatUnknown, reject(ReasonUnsupported, "legacy .doc/.xls files are not supported; save as .docx or .xlsx")
	}
	if looksLikeText(data) {
		return FormatText, nil
	}
	return FormatUnknown, reject(ReasonUnsupported, "only PDF, DOCX, XLSX and UTF-8 text files are accepted")
}

func looksLikeText(data []byte) bool {
	head := data
	if len(head) > 8192 {
		head = head[:8192]
	}
	return !bytes.ContainsRune(head, 0)
}

func openZip(data []byte) (*zip.Reader, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, reject(ReasonMalformed, "invalid ZIP container")
	}
	if len(zr.File) > MaxZipEntries {
		return nil, reject(ReasonZipBomb, "too many entries in the archive (%d)", len(zr.File))
	}
	return zr, nil
}

func detectOOXML(data []byte) (Format, error) {
	zr, err := openZip(data)
	if err != nil {
		return FormatUnknown, err
	}
	names := map[string]bool{}
	for _, f := range zr.File {
		n := strings.ToLower(f.Name)
		names[n] = true
		if strings.HasSuffix(n, "vbaproject.bin") || strings.HasSuffix(n, ".bin") && strings.Contains(n, "activex") {
			return FormatUnknown, reject(ReasonMacros, "macro-enabled documents are not accepted")
		}
		if ext := path.Ext(n); ext == ".exe" || ext == ".dll" || ext == ".js" || ext == ".vbs" || ext == ".ps1" || ext == ".bat" {
			return FormatUnknown, reject(ReasonExecutable, "the archive contains executable files")
		}
	}
	switch {
	case names["word/document.xml"]:
		return FormatDOCX, nil
	case names["xl/workbook.xml"]:
		return FormatXLSX, nil
	}
	return FormatUnknown, reject(ReasonUnsupported, "ZIP files are only accepted as Word (.docx) or Excel (.xlsx) documents")
}

// readZipEntry returns a decompressed entry capped at MaxEntryBytes, refusing
// entries whose declared or real size or compression ratio looks like a bomb.
func readZipEntry(f *zip.File) ([]byte, error) {
	if f.UncompressedSize64 > MaxEntryBytes {
		return nil, reject(ReasonZipBomb, "%s expands to %d bytes", f.Name, f.UncompressedSize64)
	}
	if f.CompressedSize64 > 0 && f.UncompressedSize64 > 1<<20 && f.UncompressedSize64/f.CompressedSize64 > MaxCompressionRatio {
		return nil, reject(ReasonZipBomb, "%s has a suspicious compression ratio", f.Name)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, reject(ReasonMalformed, "cannot open %s", f.Name)
	}
	defer rc.Close()
	// The declared size can lie: read at most MaxEntryBytes+1 and fail beyond it.
	b, err := io.ReadAll(io.LimitReader(rc, MaxEntryBytes+1))
	if err != nil {
		return nil, reject(ReasonMalformed, "cannot read %s", f.Name)
	}
	if len(b) > MaxEntryBytes {
		return nil, reject(ReasonZipBomb, "%s exceeds the decompression limit", f.Name)
	}
	return b, nil
}

// newXMLDecoder returns a strict decoder. encoding/xml never resolves external
// entities; we additionally reject any DOCTYPE/ENTITY directive outright.
func newXMLDecoder(b []byte) *xml.Decoder {
	d := xml.NewDecoder(bytes.NewReader(b))
	d.Strict = true
	d.Entity = nil
	return d
}

func checkDirective(tok xml.Token) error {
	if dir, ok := tok.(xml.Directive); ok {
		up := strings.ToUpper(string(dir))
		if strings.Contains(up, "DOCTYPE") || strings.Contains(up, "ENTITY") {
			return reject(ReasonXMLEntities, "XML documents with DOCTYPE/ENTITY declarations are refused")
		}
	}
	return nil
}

// textBuilder caps accumulated text at MaxTextBytes.
type textBuilder struct {
	b         strings.Builder
	truncated bool
}

func (t *textBuilder) WriteString(s string) {
	if t.truncated {
		return
	}
	if t.b.Len()+len(s) > MaxTextBytes {
		s = s[:max(0, MaxTextBytes-t.b.Len())]
		for len(s) > 0 && !utf8.ValidString(s) {
			s = s[:len(s)-1]
		}
		t.truncated = true
	}
	t.b.WriteString(s)
}

func (t *textBuilder) result(f Format) Extracted {
	e := Extracted{Format: f, Text: strings.TrimSpace(t.b.String())}
	if t.truncated {
		e.Flags = append(e.Flags, FlagTextTruncated)
	}
	return e
}

// ---- .txt / .csv ---------------------------------------------------------------

// TextStrategy accepts UTF-8 text only (a BOM is stripped).
type TextStrategy struct{}

func (TextStrategy) Format() Format { return FormatText }

func (TextStrategy) Extract(_ context.Context, data []byte) (Extracted, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if !utf8.Valid(data) {
		return Extracted{}, reject(ReasonInvalidUTF8, "text files must be UTF-8 encoded")
	}
	var t textBuilder
	t.WriteString(string(data))
	return t.result(FormatText), nil
}

// ---- .docx -----------------------------------------------------------------------

// DocxStrategy reads word/document.xml paragraphs.
type DocxStrategy struct{}

func (DocxStrategy) Format() Format { return FormatDOCX }

func (DocxStrategy) Extract(_ context.Context, data []byte) (Extracted, error) {
	zr, err := openZip(data)
	if err != nil {
		return Extracted{}, err
	}
	var doc *zip.File
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			doc = f
		}
	}
	if doc == nil {
		return Extracted{}, reject(ReasonMalformed, "word/document.xml not found")
	}
	b, err := readZipEntry(doc)
	if err != nil {
		return Extracted{}, err
	}
	var t textBuilder
	d := newXMLDecoder(b)
	inText := false
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return Extracted{}, reject(ReasonMalformed, "invalid document XML")
		}
		if err := checkDirective(tok); err != nil {
			return Extracted{}, err
		}
		switch v := tok.(type) {
		case xml.StartElement:
			switch v.Name.Local {
			case "t":
				inText = true
			case "tab":
				t.WriteString("\t")
			case "br", "cr":
				t.WriteString("\n")
			}
		case xml.EndElement:
			switch v.Name.Local {
			case "t":
				inText = false
			case "p":
				t.WriteString("\n")
			}
		case xml.CharData:
			if inText {
				t.WriteString(string(v))
			}
		}
	}
	return t.result(FormatDOCX), nil
}

// ---- .xlsx -----------------------------------------------------------------------

// XlsxStrategy reads shared strings and worksheet cells (row by row, tab separated).
type XlsxStrategy struct{}

func (XlsxStrategy) Format() Format { return FormatXLSX }

func (XlsxStrategy) Extract(_ context.Context, data []byte) (Extracted, error) {
	zr, err := openZip(data)
	if err != nil {
		return Extracted{}, err
	}
	var shared []string
	var sheets []*zip.File
	totalInflated := 0
	for _, f := range zr.File {
		switch {
		case f.Name == "xl/sharedStrings.xml":
			b, err := readZipEntry(f)
			if err != nil {
				return Extracted{}, err
			}
			totalInflated += len(b)
			if totalInflated > MaxTotalDecompressedBytes {
				return Extracted{}, reject(ReasonZipBomb, "workbook exceeds total decompression limit")
			}
			if shared, err = parseSharedStrings(b); err != nil {
				return Extracted{}, err
			}
		case strings.HasPrefix(f.Name, "xl/worksheets/") && strings.HasSuffix(f.Name, ".xml") && !strings.Contains(f.Name, "_rels"):
			sheets = append(sheets, f)
		}
	}
	if len(sheets) == 0 {
		return Extracted{}, reject(ReasonMalformed, "no worksheets found")
	}
	if len(sheets) > MaxSheets {
		sheets = sheets[:MaxSheets]
	}
	sort.Slice(sheets, func(i, j int) bool { return naturalLess(sheets[i].Name, sheets[j].Name) })
	var t textBuilder
	for _, sh := range sheets {
		b, err := readZipEntry(sh)
		if err != nil {
			return Extracted{}, err
		}
		totalInflated += len(b)
		if totalInflated > MaxTotalDecompressedBytes {
			return Extracted{}, reject(ReasonZipBomb, "workbook exceeds total decompression limit")
		}
		if err := parseSheet(b, shared, &t); err != nil {
			return Extracted{}, err
		}
		t.WriteString("\n")
	}
	return t.result(FormatXLSX), nil
}

func naturalLess(a, b string) bool {
	if len(a) != len(b) {
		return len(a) < len(b)
	}
	return a < b
}

func parseSharedStrings(b []byte) ([]string, error) {
	d := newXMLDecoder(b)
	var out []string
	var cur strings.Builder
	inSI, inT, inRPh := false, false, false
	total := 0
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, reject(ReasonMalformed, "invalid sharedStrings.xml")
		}
		if err := checkDirective(tok); err != nil {
			return nil, err
		}
		switch v := tok.(type) {
		case xml.StartElement:
			switch v.Name.Local {
			case "si":
				inSI = true
				cur.Reset()
			case "t":
				inT = true
			case "rPh": // phonetic hints are not cell text
				inRPh = true
			}
		case xml.EndElement:
			switch v.Name.Local {
			case "si":
				inSI = false
				out = append(out, cur.String())
			case "t":
				inT = false
			case "rPh":
				inRPh = false
			}
		case xml.CharData:
			if inSI && inT && !inRPh {
				total += len(v)
				if total > MaxEntryBytes {
					return nil, reject(ReasonZipBomb, "shared strings too large")
				}
				cur.Write(v)
			}
		}
	}
}

func parseSheet(b []byte, shared []string, t *textBuilder) error {
	d := newXMLDecoder(b)
	var row []string
	var cellType string
	var val strings.Builder
	inV, inIS := false, false
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return reject(ReasonMalformed, "invalid worksheet XML")
		}
		if err := checkDirective(tok); err != nil {
			return err
		}
		switch v := tok.(type) {
		case xml.StartElement:
			switch v.Name.Local {
			case "row":
				row = row[:0]
			case "c":
				cellType = ""
				for _, a := range v.Attr {
					if a.Name.Local == "t" {
						cellType = a.Value
					}
				}
				val.Reset()
			case "v":
				inV = true
			case "is":
				inIS = true
			}
		case xml.EndElement:
			switch v.Name.Local {
			case "v":
				inV = false
			case "is":
				inIS = false
			case "c":
				s := strings.TrimSpace(val.String())
				if cellType == "s" {
					idx := -1
					if _, err := fmt.Sscanf(s, "%d", &idx); err == nil && idx >= 0 && idx < len(shared) {
						s = shared[idx]
					} else {
						s = ""
					}
				}
				if s != "" {
					row = append(row, s)
				}
			case "row":
				if len(row) > 0 {
					t.WriteString(strings.Join(row, "\t") + "\n")
				}
			}
		case xml.CharData:
			if inV || inIS {
				val.Write(v)
			}
		}
	}
}

// ---- registry --------------------------------------------------------------------

// Extractor runs the strategy that matches the detected format.
type Extractor struct {
	strategies map[Format]Strategy
}

// NewExtractor registers the built-in strategies; pdf needs an OCR reader
// (nil disables OCR for scanned PDFs).
func NewExtractor(ocr DocumentReader) *Extractor {
	e := &Extractor{strategies: map[Format]Strategy{}}
	for _, s := range []Strategy{TextStrategy{}, DocxStrategy{}, XlsxStrategy{}, &PDFStrategy{OCR: ocr}} {
		e.strategies[s.Format()] = s
	}
	return e
}

// Extract detects the format by magic bytes and runs the matching strategy.
// The resulting text has control characters stripped.
func (e *Extractor) Extract(ctx context.Context, data []byte) (Extracted, error) {
	f, err := DetectFormat(data)
	if err != nil {
		return Extracted{Format: f}, err
	}
	s, ok := e.strategies[f]
	if !ok {
		return Extracted{Format: f}, reject(ReasonUnsupported, "no extractor for %s", f)
	}
	out, err := s.Extract(ctx, data)
	out.Format = f
	if err != nil {
		return out, err
	}
	out.Text = security.CleanText(out.Text, MaxTextBytes)
	if out.Fields == nil && len(strings.TrimSpace(out.Text)) == 0 {
		return out, reject(ReasonNoText, "no readable text found in the document")
	}
	return out, nil
}

// IsReject reports whether err is a permanent extraction rejection.
func IsReject(err error) (*RejectError, bool) {
	var r *RejectError
	ok := errors.As(err, &r)
	return r, ok
}
