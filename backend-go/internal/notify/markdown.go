package notify

import (
	"fmt"
	"html"
	"regexp"
	"strings"
)

// The approved responses are written (by people and by the drafting model) in a
// small Markdown subset. Emails get a clean HTML part rendered from it and a
// plain-text part with the markup removed, so no raw "**" reaches the petitioner.
// Everything is HTML-escaped before any tag is added: the text cannot inject markup.

var (
	reBold       = regexp.MustCompile(`\*\*(\S(?:.*?\S)?)\*\*|__(\S(?:.*?\S)?)__`)
	reItalic     = regexp.MustCompile(`(^|[^\w*])\*(\S(?:[^*]*?\S)?)\*([^\w*]|$)`)
	reCode       = regexp.MustCompile("`([^`]+)`")
	reLink       = regexp.MustCompile(`\[([^\]]+)\]\((https?://[^\s)]+)\)`)
	reHeading    = regexp.MustCompile(`^(#{1,6})\s+(.*)$`)
	reBullet     = regexp.MustCompile(`^\s*[-*+]\s+(.*)$`)
	reNumbered   = regexp.MustCompile(`^\s*(\d{1,3})[.)]\s+(.*)$`)
	reRule       = regexp.MustCompile(`^\s*(?:-{3,}|\*{3,}|_{3,})\s*$`)
	reLeftovers  = regexp.MustCompile(`\*\*|__`)
	reBlankLines = regexp.MustCompile(`\n{3,}`)
	reHexColor   = regexp.MustCompile(`^#[0-9a-fA-F]{3,8}$`)
)

func safeHTTPURL(raw string) bool {
	u := strings.ToLower(strings.TrimSpace(raw))
	return (strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://")) && !strings.ContainsAny(raw, "\r\n\t \"'<>")
}

func inlineHTML(s string) string {
	s = html.EscapeString(s)
	s = reCode.ReplaceAllString(s, `<code>$1</code>`)
	s = reLink.ReplaceAllStringFunc(s, func(m string) string {
		p := reLink.FindStringSubmatch(m)
		return fmt.Sprintf(`<a href="%s" rel="noopener noreferrer" style="color:#4338ca">%s</a>`, p[2], p[1])
	})
	s = reBold.ReplaceAllStringFunc(s, func(m string) string {
		p := reBold.FindStringSubmatch(m)
		return "<strong>" + p[1] + p[2] + "</strong>"
	})
	s = reItalic.ReplaceAllString(s, `$1<em>$2</em>$3`)
	return reLeftovers.ReplaceAllString(s, "")
}

func inlineText(s string) string {
	s = reLink.ReplaceAllString(s, "$1 ($2)")
	s = reBold.ReplaceAllString(s, "$1$2")
	s = reItalic.ReplaceAllString(s, "$1$2$3")
	s = reCode.ReplaceAllString(s, "$1")
	return reLeftovers.ReplaceAllString(s, "")
}

// MarkdownToHTML renders the Markdown subset (headings, bold, italic, code,
// http(s) links, bullet and numbered lists, rules, paragraphs) as an HTML fragment.
func MarkdownToHTML(md string) string {
	var b strings.Builder
	var para []string
	list := ""
	flushPara := func() {
		if len(para) > 0 {
			b.WriteString(`<p style="margin:0 0 14px">` + strings.Join(para, "<br>") + "</p>\n")
			para = nil
		}
	}
	closeList := func() {
		if list != "" {
			b.WriteString("</" + list + ">\n")
			list = ""
		}
	}
	openList := func(tag string) {
		if list != tag {
			closeList()
			b.WriteString("<" + tag + ` style="margin:0 0 14px;padding-left:22px">` + "\n")
			list = tag
		}
	}
	for _, line := range strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case trimmed == "":
			flushPara()
			closeList()
		case reRule.MatchString(line):
			flushPara()
			closeList()
			b.WriteString(`<hr style="border:0;border-top:1px solid #e2e8f0;margin:18px 0">` + "\n")
		case reHeading.MatchString(trimmed):
			flushPara()
			closeList()
			m := reHeading.FindStringSubmatch(trimmed)
			size := map[int]string{1: "20px", 2: "18px", 3: "16px"}[len(m[1])]
			if size == "" {
				size = "15px"
			}
			fmt.Fprintf(&b, `<p style="margin:18px 0 10px;font-size:%s;font-weight:700">%s</p>`+"\n", size, inlineHTML(m[2]))
		case reBullet.MatchString(line):
			flushPara()
			openList("ul")
			b.WriteString(`<li style="margin:0 0 6px">` + inlineHTML(reBullet.FindStringSubmatch(line)[1]) + "</li>\n")
		case reNumbered.MatchString(line):
			flushPara()
			openList("ol")
			b.WriteString(`<li style="margin:0 0 6px">` + inlineHTML(reNumbered.FindStringSubmatch(line)[2]) + "</li>\n")
		default:
			closeList()
			para = append(para, inlineHTML(trimmed))
		}
	}
	flushPara()
	closeList()
	return b.String()
}

// MarkdownToText strips the markup for the plain-text part.
func MarkdownToText(md string) string {
	var out []string
	for _, line := range strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case reRule.MatchString(line):
			out = append(out, "────────────")
		case reHeading.MatchString(trimmed):
			out = append(out, strings.ToUpper(inlineText(reHeading.FindStringSubmatch(trimmed)[2])))
		case reBullet.MatchString(line):
			out = append(out, "• "+inlineText(reBullet.FindStringSubmatch(line)[1]))
		case reNumbered.MatchString(line):
			m := reNumbered.FindStringSubmatch(line)
			out = append(out, m[1]+". "+inlineText(m[2]))
		default:
			out = append(out, inlineText(strings.TrimRight(line, " \t")))
		}
	}
	return strings.TrimSpace(reBlankLines.ReplaceAllString(strings.Join(out, "\n"), "\n\n"))
}

// Action is a button in the email footer.
type Action struct {
	Label string
	URL   string
	Color string // CSS color of the button; empty for the default
}

// Layout wraps a rendered body in a minimal, email-client-safe document.
// footerText is plain text (escaped here); actions become buttons with the
// URL also printed below them for clients that hide buttons.
func Layout(title, bodyHTML string, actions []Action, footerText string) string {
	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><html lang="es"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>`)
	b.WriteString(html.EscapeString(title))
	b.WriteString(`</title></head><body style="margin:0;padding:0;background:#f1f5f9">`)
	b.WriteString(`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="background:#f1f5f9"><tr><td align="center" style="padding:24px 12px">`)
	b.WriteString(`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="max-width:640px;background:#ffffff;border:1px solid #e2e8f0;border-radius:8px">`)
	b.WriteString(`<tr><td style="padding:28px 32px;font-family:Arial,Helvetica,sans-serif;font-size:15px;line-height:1.55;color:#0f172a">`)
	b.WriteString(bodyHTML)
	var safeActions []Action
	for _, a := range actions {
		if safeHTTPURL(a.URL) {
			safeActions = append(safeActions, a)
		}
	}
	if len(safeActions) > 0 {
		b.WriteString(`<table role="presentation" cellpadding="0" cellspacing="0" style="margin:22px 0 8px"><tr>`)
		for _, a := range safeActions {
			color := a.Color
			if !reHexColor.MatchString(color) {
				color = "#4f46e5"
			}
			fmt.Fprintf(&b, `<td style="padding:0 10px 10px 0"><a href="%s" rel="noopener noreferrer" style="display:inline-block;background:%s;color:#ffffff;text-decoration:none;font-weight:700;padding:11px 18px;border-radius:6px">%s</a></td>`,
				html.EscapeString(a.URL), color, html.EscapeString(a.Label))
		}
		b.WriteString(`</tr></table>`)
		for _, a := range safeActions {
			fmt.Fprintf(&b, `<p style="margin:0 0 4px;font-size:12px;color:#64748b">%s: <a href="%s" rel="noopener noreferrer" style="color:#4338ca;word-break:break-all">%s</a></p>`,
				html.EscapeString(a.Label), html.EscapeString(a.URL), html.EscapeString(a.URL))
		}
	}
	if footerText != "" {
		b.WriteString(`<hr style="border:0;border-top:1px solid #e2e8f0;margin:22px 0 14px"><p style="margin:0;font-size:12px;color:#64748b">`)
		b.WriteString(strings.ReplaceAll(html.EscapeString(footerText), "\n", "<br>"))
		b.WriteString(`</p>`)
	}
	b.WriteString(`</td></tr></table></td></tr></table></body></html>`)
	return b.String()
}
