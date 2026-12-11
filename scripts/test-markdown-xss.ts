// Verifies that src/components/Markdown.tsx neutralizes XSS vectors (javascript:,
// data:, vbscript:, file: links and raw HTML/script/img tags) while preserving
// safe http(s) links with rel="noopener noreferrer".
import assert from "node:assert/strict";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { Markdown, safeHref } from "../src/components/Markdown";

// 1. Unit tests for safeHref allowlist
assert.equal(safeHref("https://example.co/doc?a=1&b=2"), "https://example.co/doc?a=1&b=2");
assert.equal(safeHref("http://example.co/info"), "http://example.co/info");
for (const bad of [
  "javascript:alert(1)",
  "JAVASCRIPT:alert(1)",
  "data:text/html,<script>alert(1)</script>",
  "vbscript:msgbox(1)",
  "file:///etc/passwd",
  "javascript:\nalert(1)",
  "  ",
  "not-a-url",
]) {
  assert.equal(safeHref(bad), null, `safeHref must reject ${bad}`);
}

// 2. Rendered HTML assertions against stored XSS payloads
const payload = [
  "# Respuesta oficial",
  "",
  "Enlace seguro: [Portal](https://portal.example.co/consulta?radicado=PQR-1)",
  "Enlace JS: [Haga clic](javascript:alert(document.cookie))",
  "Enlace Data: [Ver](data:text/html,<script>alert(1)</script>)",
  "HTML crudo: <script>alert(1)</script><img src=x onerror=alert(2)>",
  "",
  "- Punto con `código` y **negrita**",
].join("\n");

const html = renderToStaticMarkup(React.createElement(Markdown, { text: payload }));

assert.ok(!html.includes("javascript:"), `rendered HTML leaked javascript: URL: ${html}`);
assert.ok(!html.includes("data:text/html"), `rendered HTML leaked data: URL: ${html}`);
assert.ok(!html.includes("<script>"), `rendered HTML allowed raw <script>: ${html}`);
assert.ok(!html.includes("<img"), `rendered HTML allowed raw <img>: ${html}`);
assert.ok(html.includes("&lt;script&gt;alert(1)&lt;/script&gt;"), "raw script tag should be HTML-escaped as text");
assert.ok(html.includes('href="https://portal.example.co/consulta?radicado=PQR-1"'), "safe https link missing");
assert.ok(html.includes('rel="noopener noreferrer"'), "safe link missing rel=noopener noreferrer");
assert.ok(html.includes("Haga clic"), "label of stripped unsafe link should remain readable plain text");
assert.ok(html.includes(">código</code>"), "inline code missing");
assert.ok(html.includes("<strong>negrita</strong>"), "bold formatting missing");

console.log("Markdown XSS sanitization tests passed.");
