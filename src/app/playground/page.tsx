"use client";

import { useState } from "react";
import Link from "next/link";
import { AppShell, Card } from "@/components/AppShell";
import { API_BASE, ingestWebhook, session } from "@/lib/api";
import { templates } from "@/lib/templates";
import { cx } from "@/lib/format";

export default function PlaygroundPage() {
  return (
    <AppShell>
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
  // AppShell renders children only after mount, so browser storage is available here.
  const [apiKey, setApiKey] = useState(() => session.playgroundKey());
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
      setErr("Payload is not valid JSON.");
      return;
    }
    setBusy(true);
    try {
      const r = await ingestWebhook(apiKey.trim(), body);
      setHistory((h) => [{ at: new Date().toLocaleTimeString(), template: tpl, ...r }, ...h].slice(0, 20));
      window.dispatchEvent(new Event("pqr-credits"));
    } catch (e) {
      setErr(`Network error: ${e instanceof Error ? e.message : e}`);
    } finally {
      setBusy(false);
    }
  }

  const masked = apiKey ? `${apiKey.slice(0, 12)}…${apiKey.slice(-4)}` : "<your sk_test_ key>";
  const curl = `curl -X POST ${API_BASE}/v1/pqr/ingest \\\n  -H "Content-Type: application/json" \\\n  -H "X-API-Key: ${masked}" \\\n  --data @pqr.json`;

  return (
    <div className="grid gap-4 lg:grid-cols-[1fr_1fr]">
      <div className="space-y-4">
        <Card title="1 · Authenticate like a client system">
          <label className="block text-sm">
            <span className="mb-1 block font-medium text-slate-700">X-API-Key</span>
            <input value={apiKey} onChange={(e) => setApiKey(e.target.value)} placeholder="sk_test_…" spellCheck={false}
              className="w-full rounded-md border border-slate-300 px-3 py-2 font-mono text-xs outline-none focus:border-indigo-500" />
          </label>
          <p className="mt-2 text-xs text-slate-500">
            Keys are stored only as SHA-256 hashes; the raw key is shown once. Create or rotate keys in <Link href="/settings" className="text-indigo-600 underline">Settings</Link>.
          </p>
        </Card>

        <Card title="2 · Pick a realistic PQR">
          <div className="grid gap-2 sm:grid-cols-2">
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
      </div>

      <div className="space-y-4">
        <Card title="3 · Fire POST /v1/pqr/ingest" actions={
          <button onClick={fire} disabled={busy || !apiKey} className="rounded-md bg-indigo-600 px-4 py-1.5 text-sm font-semibold text-white hover:bg-indigo-700 disabled:opacity-50">
            {busy ? "Sending…" : "Send webhook ▶"}
          </button>
        }>
          <pre className="mb-3 overflow-x-auto rounded-lg bg-slate-950 p-3 text-[11px] text-slate-300">{curl}</pre>
          <textarea value={payload} onChange={(e) => setPayload(e.target.value)} spellCheck={false}
            className="h-72 w-full rounded-lg border border-slate-300 p-3 font-mono text-[11px] leading-relaxed outline-none focus:border-indigo-500" />
          {err && <p className="mt-2 text-sm text-rose-700">{err}</p>}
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
                    {h.status === 402 && <Link href="/billing" className="ml-auto font-medium text-amber-700 hover:underline">Top up credits →</Link>}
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
