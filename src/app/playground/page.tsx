"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import { AppShell, Card } from "@/components/AppShell";
import { Alert, Spinner } from "@/components/ui";
import { API_BASE, AUTH_MODE, api, authApi, errorText, putToInbox } from "@/lib/api";
import { download, mimeFor, sampleBlank, sampleDocx, sampleMeme, sampleTxt, sampleXlsx } from "@/lib/samples";
import type { StepState, UploadStatus } from "@/lib/types";
import { templates } from "@/lib/templates";
import { cx } from "@/lib/format";

export default function PlaygroundPage() {
  return (
    <AppShell adminOnly>
      <TestConsole />
    </AppShell>
  );
}

function TestConsole() {
  const [tab, setTab] = useState<"webhook" | "documents">("webhook");
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-semibold text-slate-900">Test Console</h1>
          <p className="text-sm text-slate-500">Exercise both intake channels exactly as your systems will use them. Each accepted PQR uses one credit.</p>
        </div>
        <div className="inline-flex rounded-lg bg-slate-100 p-1 text-sm font-medium" role="tablist">
          {([["webhook", "Webhook Simulator"], ["documents", "Document Upload"]] as const).map(([k, l]) => (
            <button key={k} role="tab" aria-selected={tab === k} onClick={() => setTab(k)}
              className={cx("rounded-md px-3 py-1.5", tab === k ? "bg-white text-slate-900 shadow-sm" : "text-slate-500 hover:text-slate-700")}>{l}</button>
          ))}
        </div>
      </div>
      {tab === "webhook" ? <Playground /> : <DocumentUpload />}
    </div>
  );
}

interface Shot {
  at: string;
  template: string;
  status: number;
  latencyMs: number;
  body: unknown;
}

function Playground() {
  const [tpl, setTpl] = useState(templates[0].id);
  const [payload, setPayload] = useState(() => JSON.stringify(templates[0].build(), null, 2));
  // In AWS the ingest webhook has its own Function URL (not the console API's), so ask the backend.
  const [ingestUrl, setIngestUrl] = useState<string | null>(null);
  useEffect(() => {
    let live = true;
    authApi.config().then((c) => { if (live && c.ingestUrl) setIngestUrl(c.ingestUrl); }).catch(() => {});
    return () => { live = false; };
  }, []);
  const endpoint = ingestUrl ?? (AUTH_MODE === "cognito" ? null : `${API_BASE}/v1/pqr/ingest`);
  const [busy, setBusy] = useState(false);
  const [history, setHistory] = useState<Shot[]>([]);
  const [err, setErr] = useState<string | null>(null);

  function pick(id: string) {
    setTpl(id);
    setPayload(JSON.stringify(templates.find((x) => x.id === id)!.build(), null, 2));
  }

  async function fire() {
    setErr(null);
    let body: unknown;
    try {
      body = JSON.parse(payload);
    } catch {
      setErr("The payload is not valid JSON.");
      return;
    }
    setBusy(true);
    try {
      const r = await api.simulate(body);
      setHistory((h) => [{ at: new Date().toLocaleTimeString(), template: tpl, ...r }, ...h].slice(0, 20));
      window.dispatchEvent(new Event("pqr-credits"));
    } catch (e) {
      setErr(errorText(e));
    } finally {
      setBusy(false);
    }
  }

  const curl = `curl -X POST ${endpoint ?? "<loading endpoint…>"} \\
  -H "Content-Type: application/json" \\
  -H "X-API-Key: $PQR_API_KEY" \\
  --data @pqr.json`;

  return (
    <div className="grid gap-4 lg:grid-cols-[1fr_1fr]">
      <div className="space-y-4">
        <Card title="Webhook Simulator">
          <p className="text-sm text-slate-600">
            Send realistic PQRs through the exact production webhook pipeline, authenticated with your admin session.
          </p>
          <div className="mt-3 grid gap-2 sm:grid-cols-2">
            {templates.map((t) => (
              <button key={t.id} onClick={() => pick(t.id)}
                className={cx("rounded-lg border p-3 text-left text-sm transition",
                  tpl === t.id ? "border-indigo-500 bg-indigo-50 ring-2 ring-indigo-100" : "border-slate-200 hover:border-slate-300",
                  t.tone === "attack" && tpl !== t.id && "border-rose-200 bg-rose-50/40")}>
                <p className="font-medium text-slate-900">{t.title}</p>
                <p className="mt-1 text-xs text-slate-500">{t.hint}</p>
              </button>
            ))}
          </div>
        </Card>

        <Card title="Connect your own system">
          <ol className="list-decimal space-y-1 pl-5 text-sm text-slate-600">
            <li>Create an API key in <Link href="/settings" className="text-indigo-600 underline">Settings → API keys</Link> and store it in your secrets manager.</li>
            <li>Forward every incoming PQR as JSON to the ingest endpoint:</li>
          </ol>
          <dl className="mt-3 space-y-1 text-xs text-slate-600">
            <div><dt className="inline font-semibold">Endpoint (POST): </dt>
              <dd className="inline break-all font-mono text-slate-900">{endpoint ?? "loading…"}</dd></div>
            <div><dt className="inline font-semibold">Headers: </dt>
              <dd className="inline font-mono">Content-Type: application/json · X-API-Key: &lt;your key&gt;</dd></div>
            <div><dt className="inline font-semibold">Body: </dt>
              <dd className="inline">the JSON in the Request panel is a valid example.</dd></div>
          </dl>
          <pre className="mt-3 overflow-x-auto rounded-lg bg-slate-950 p-3 text-[11px] leading-relaxed text-slate-200">{curl}</pre>
          <p className="mt-2 text-xs text-slate-500">
            Only <code>subject</code> and <code>body</code> are required. Send <code>&quot;isAnonymous&quot;: true</code> (or no <code>remitterEmail</code>) for an
            anonymous PQR: the response includes a <code>lookupPin</code> to show the petitioner, who follows the case at <code>/consulta</code>.
          </p>
          <p className="mt-2 text-xs text-slate-500">
            Responses: <b>202</b> accepted · <b>401</b> invalid key · <b>402</b> no credits · <b>413</b> over 5 MB · <b>422</b> unsafe attachment.
            Keys are shown only once and are never displayed again.
          </p>
        </Card>
      </div>

      <div className="space-y-4">
        <Card title="Request" actions={
          <button onClick={fire} disabled={busy} className="inline-flex items-center gap-2 rounded-md bg-indigo-600 px-4 py-1.5 text-sm font-semibold text-white hover:bg-indigo-700 disabled:opacity-60">
            {busy ? <><Spinner /> Sending…</> : "Send test PQR ▶"}
          </button>
        }>
          <textarea value={payload} onChange={(e) => setPayload(e.target.value)} spellCheck={false} aria-label="Request payload"
            className="h-80 w-full rounded-lg border border-slate-300 p-3 font-mono text-[11px] leading-relaxed outline-none focus:border-indigo-500" />
          {err && <div className="mt-2"><Alert>{err}</Alert></div>}
        </Card>

        <Card title="Responses">
          {history.length === 0 && <p className="text-sm text-slate-500">No requests yet.</p>}
          <ul className="space-y-2">
            {history.map((h, i) => {
              const b = h.body as { caseId?: string; radicadoNumber?: string; lookupPin?: string; lookupUrl?: string; result?: { caseId?: string } };
              const caseId = b?.caseId ?? b?.result?.caseId;
              return (
                <li key={i} className="rounded-lg border border-slate-200 p-3">
                  <div className="mb-2 flex items-center gap-2 text-xs">
                    <span className={cx("rounded px-1.5 py-0.5 font-mono font-semibold",
                      h.status < 300 ? "bg-emerald-100 text-emerald-800" : h.status === 402 ? "bg-amber-100 text-amber-800" : "bg-rose-100 text-rose-800")}>
                      HTTP {h.status}
                    </span>
                    <span className="text-slate-500">{h.at} · {h.latencyMs} ms · {h.template}</span>
                    {caseId && <Link href="/dashboard" className="ml-auto text-indigo-600 hover:underline">Open in inbox →</Link>}
                    {h.status === 402 && <Link href="/billing" className="ml-auto font-medium text-amber-700 hover:underline">Buy credits →</Link>}
                  </div>
                  {b?.lookupPin && (
                    <p className="mb-2 rounded-md bg-violet-50 px-2 py-1.5 text-xs text-violet-900">
                      Anonymous PQR: the petitioner follows it with <span className="font-mono">{b.radicadoNumber}</span> + PIN{" "}
                      <span className="font-mono font-semibold tracking-widest">{b.lookupPin}</span> on{" "}
                      <Link href={`/consulta?radicado=${encodeURIComponent(b.radicadoNumber ?? "")}`} className="underline">the lookup page</Link>.
                      Show both to the petitioner in your intake channel.
                    </p>
                  )}
                  <pre className="max-h-48 overflow-auto rounded bg-slate-50 p-2 text-[11px]">{JSON.stringify(h.body, null, 2)}</pre>
                </li>
              );
            })}
          </ul>
        </Card>
      </div>
    </div>
  );
}

const MAX_BYTES = 5 * 1024 * 1024;
const ACCEPT = ".pdf,.docx,.xlsx,.txt,.csv";

const stepLabels: Record<UploadStatus["steps"][number]["key"], string> = {
  uploaded: "Uploaded to S3 Inbox",
  extracted: "Extracted & Sanitized",
  ingested: "Ingested via Webhook",
  investigated: "MCP Investigation",
};

const reasonText: Record<string, string> = {
  EXECUTABLE_CONTENT: "The file is an executable disguised as a document.",
  OFFICE_MACROS: "Macro-enabled Office documents are not accepted.",
  PDF_ACTIVE_CONTENT: "The PDF contains active content (JavaScript or auto-run actions).",
  ZIP_BOMB_SUSPECTED: "The document expands to an unsafe size (possible decompression bomb).",
  XML_ENTITY_DECLARATION: "The document contains XML entity declarations (possible XXE attack).",
  UNSUPPORTED_FORMAT: "Unsupported format. Use PDF, Word (.docx), Excel (.xlsx) or UTF-8 text.",
  TEXT_NOT_UTF8: "Text files must be saved as UTF-8.",
  NO_EXTRACTABLE_TEXT: "No readable text was found. The file was deleted immediately and no credit was used.",
  TEXT_TOO_SHORT: "The file is blank or almost empty (fewer than 20 characters). It was deleted immediately and no credit was used.",
  EMPTY_FILE: "The file is empty. It was deleted immediately and no credit was used.",
  IRRELEVANT_DOCUMENT: "This is not a PQR (wrong file, meme, selfie or spam). It was kept out of the specialists' queues and quarantined; the credit was retained as anti-spam protection.",
  SECURITY_BLOCKED: "The content was blocked by the AI security guardrail.",
  SCANNED_PDF_OCR_UNAVAILABLE: "Scanned PDFs need OCR, which is only available in the AWS deployment.",
  MISSING_REQUIRED_FIELDS: "The document must include a subject and a description. (The sender's email is optional: without one the PQR is filed as anonymous with a lookup PIN.)",
  NO_CREDITS: "No credits left. Buy credits to keep processing documents.",
  FILE_TOO_LARGE: "Files are limited to 5 MB.",
  MALFORMED_DOCUMENT: "The document is damaged or not a valid Office file.",
};

interface UploadItem {
  id?: string;
  name: string;
  size: number;
  status?: UploadStatus;
  error?: string;
  phase: "signing" | "uploading" | "tracking" | "finished";
}

function DocumentUpload() {
  const [items, setItems] = useState<UploadItem[]>([]);
  const [drag, setDrag] = useState(false);
  const [busy, setBusy] = useState<string | null>(null);
  const update = (name: string, patch: Partial<UploadItem>) =>
    setItems((xs) => xs.map((x) => (x.name === name && x.phase !== "finished" ? { ...x, ...patch } : x)));

  async function send(file: File) {
    const name = `${file.name} · ${new Date().toLocaleTimeString()}`;
    setItems((xs) => [{ name, size: file.size, phase: "signing" as const }, ...xs].slice(0, 10));
    if (file.size === 0 || file.size > MAX_BYTES) {
      update(name, { phase: "finished", error: "Files must be between 1 byte and 5 MB." });
      return;
    }
    try {
      const grant = await api.uploadUrl(file.name, mimeFor(file.name, file.type), file.size);
      update(name, { id: grant.uploadId, phase: "uploading" });
      await putToInbox(grant.upload.url, grant.upload.headers, file);
      update(name, { phase: "tracking" });
      for (let i = 0; i < 90; i++) {
        const st = await api.uploadStatus(grant.uploadId).catch(() => null);
        if (st) update(name, { status: st });
        if (st && (st.stage === "INVESTIGATED" || st.stage === "REJECTED")) break;
        await new Promise((r) => setTimeout(r, 1000));
      }
      update(name, { phase: "finished" });
      window.dispatchEvent(new Event("pqr-credits"));
    } catch (e) {
      update(name, { phase: "finished", error: errorText(e) });
    }
  }

  function onFiles(list: FileList | null) {
    Array.from(list ?? []).slice(0, 5).forEach((f) => void send(f));
  }

  const samples = [
    { id: "docx", label: "Word complaint", ext: ".docx", make: sampleDocx },
    { id: "xlsx", label: "Excel billing dispute", ext: ".xlsx", make: sampleXlsx },
    { id: "txt", label: "Plain-text PQR", ext: ".txt", make: async () => sampleTxt() },
    { id: "meme", label: "Wrong file: forwarded meme", ext: ".txt", make: async () => sampleMeme() },
    { id: "blank", label: "Blank / near-empty file", ext: ".txt", make: async () => sampleBlank() },
  ];

  return (
    <div className="grid gap-4 lg:grid-cols-[1fr_1fr]">
      <div className="space-y-4">
        <Card title="Upload documents">
          <label
            onDragOver={(e) => { e.preventDefault(); setDrag(true); }}
            onDragLeave={() => setDrag(false)}
            onDrop={(e) => { e.preventDefault(); setDrag(false); onFiles(e.dataTransfer.files); }}
            className={cx("flex cursor-pointer flex-col items-center justify-center rounded-xl border-2 border-dashed px-6 py-10 text-center transition",
              drag ? "border-indigo-500 bg-indigo-50" : "border-slate-300 bg-slate-50 hover:border-slate-400")}>
            <input type="file" accept={ACCEPT} multiple className="sr-only" onChange={(e) => { onFiles(e.target.files); e.target.value = ""; }} />
            <span className="text-3xl" aria-hidden>📄</span>
            <span className="mt-2 font-medium text-slate-800">Drop a PQR document here or click to browse</span>
            <span className="mt-1 text-xs text-slate-500">PDF, Word (.docx), Excel (.xlsx) or text · up to 5 MB</span>
          </label>
          <p className="mt-3 text-xs text-slate-500">
            Files go straight to a private, encrypted inbox through a one-time upload link that expires in 60 seconds.
            The format is verified from the file contents, never from its name. Raw files are deleted after processing and
            anything left in the inbox expires within a day.
          </p>
        </Card>

        <Card title="1-click sample files">
          <ul className="divide-y divide-slate-100">
            {samples.map((s) => (
              <li key={s.id} className="flex items-center justify-between gap-3 py-2.5">
                <div>
                  <p className="text-sm font-medium text-slate-900">{s.label} <span className="font-mono text-xs text-slate-400">{s.ext}</span></p>
                  <p className="text-xs text-slate-500">{s.id === "meme" ? "Tests triage: has a sender but no request, so it is auto-rejected." : s.id === "blank" ? "Tests triage: deleted on arrival, no credit used." : "Generated in your browser with realistic Colombian PQR content."}</p>
                </div>
                <div className="flex shrink-0 gap-2">
                  <button onClick={async () => download(await s.make())} className="rounded-md border border-slate-300 px-2.5 py-1 text-xs hover:bg-slate-50">Download</button>
                  <button disabled={!!busy} onClick={async () => { setBusy(s.id); try { await send(await s.make()); } finally { setBusy(null); } }}
                    className="inline-flex items-center gap-1.5 rounded-md bg-indigo-600 px-2.5 py-1 text-xs font-semibold text-white disabled:opacity-60">
                    {busy === s.id && <Spinner className="h-3 w-3" />} Send
                  </button>
                </div>
              </li>
            ))}
          </ul>
        </Card>
      </div>

      <Card title="Pipeline">
        {items.length === 0 && <p className="text-sm text-slate-500">Uploaded documents and their progress appear here.</p>}
        <ul className="space-y-3">
          {items.map((it) => <UploadRow key={it.name} item={it} />)}
        </ul>
      </Card>
    </div>
  );
}

function UploadRow({ item }: { item: UploadItem }) {
  const st = item.status;
  const fallback: StepState[] = item.error ? ["failed", "pending", "pending", "pending"]
    : item.phase === "signing" || item.phase === "uploading" ? ["active", "pending", "pending", "pending"] : ["done", "active", "pending", "pending"];
  const steps = st?.steps ?? (["uploaded", "extracted", "ingested", "investigated"] as const).map((key, i) => ({ key, state: fallback[i] }));
  return (
    <li className="rounded-lg border border-slate-200 p-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="truncate text-sm font-medium text-slate-900">{item.name}</p>
        <span className="text-xs text-slate-500">{(item.size / 1024).toFixed(1)} KB{st?.format ? ` · ${st.format.toUpperCase()}` : ""}</span>
      </div>
      <ol className="mt-3 grid grid-cols-2 gap-2 sm:grid-cols-4" aria-label="Pipeline status">
        {steps.map((s) => (
          <li key={s.key} className={cx("flex items-center gap-1.5 rounded-md px-2 py-1.5 text-[11px] font-medium",
            s.state === "done" ? "bg-emerald-50 text-emerald-800" : s.state === "active" ? "bg-indigo-50 text-indigo-700"
              : s.state === "failed" ? "bg-rose-50 text-rose-700" : "bg-slate-50 text-slate-400")}>
            <span aria-hidden>{s.state === "done" ? "✓" : s.state === "failed" ? "✕" : s.state === "active" ? "…" : "○"}</span>
            {stepLabels[s.key]}
          </li>
        ))}
      </ol>
      {item.error && <div className="mt-2"><Alert>{item.error}</Alert></div>}
      {st?.stage === "REJECTED" && (
        <div className="mt-2"><Alert title="Document rejected">{reasonText[st.reason ?? ""] ?? st.reason}</Alert></div>
      )}
      {st?.caseId && (
        <p className="mt-2 text-xs text-slate-600">
          Case {st.radicadoNumber ?? ""} · {st.caseStatus === "REJECTED_SECURITY" ? "blocked by security checks" : st.caseStatus === "REJECTED_IRRELEVANT" ? "auto-rejected as not a PQR" : st.stage === "INVESTIGATED" ? "ready for review" : "being investigated"} ·{" "}
          <Link href="/dashboard" className="font-medium text-indigo-600 hover:underline">Open in inbox →</Link>
        </p>
      )}
    </li>
  );
}
