"use client";

import { useState } from "react";
import Link from "next/link";
import { AppShell, Card } from "@/components/AppShell";
import { Alert, Spinner } from "@/components/ui";
import { API_BASE, api, errorText } from "@/lib/api";
import { templates } from "@/lib/templates";
import { cx } from "@/lib/format";

export default function PlaygroundPage() {
  return (
    <AppShell adminOnly>
      <Playground />
    </AppShell>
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

  const curl = `curl -X POST ${API_BASE}/v1/pqr/ingest \\
  -H "Content-Type: application/json" \\
  -H "X-API-Key: $PQR_API_KEY" \\
  --data @pqr.json`;

  return (
    <div className="grid gap-4 lg:grid-cols-[1fr_1fr]">
      <div className="space-y-4">
        <Card title="Test Console">
          <p className="text-sm text-slate-600">
            Send realistic PQRs through the exact production pipeline, authenticated with your admin session. Each test uses one credit.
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
          <pre className="mt-3 overflow-x-auto rounded-lg bg-slate-950 p-3 text-[11px] leading-relaxed text-slate-200">{curl}</pre>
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
              const b = h.body as { caseId?: string; result?: { caseId?: string } };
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
