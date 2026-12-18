"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import { AppShell, Card } from "@/components/AppShell";
import { Alert, inputCls, Spinner } from "@/components/ui";
import { API_BASE, AUTH_MODE, api, authApi, errorText, putToInbox } from "@/lib/api";
import { download, mimeFor, sampleBlank, sampleDocx, sampleMeme, sampleTxt, sampleXlsx } from "@/lib/samples";
import type { StepState, UploadStatus } from "@/lib/types";
import { templates } from "@/lib/templates";
import { cx, fmtTime } from "@/lib/format";
import { useI18n } from "@/components/LanguageProvider";
import { stepLabel } from "@/lib/i18n";

export default function PlaygroundPage() {
  return (
    <AppShell adminOnly>
      <TestConsole />
    </AppShell>
  );
}

const INTAKE_CONSENT_KEY = "pqr.intakeConsent.v1";

function TestConsole() {
  const { t } = useI18n();
  const P = t.playground;
  const [tab, setTab] = useState<"webhook" | "documents">("webhook");
  const [consent, setConsent] = useState(false);

  useEffect(() => {
    try {
      if (window.sessionStorage.getItem(INTAKE_CONSENT_KEY) === "1") {
        setConsent(true); // eslint-disable-line react-hooks/set-state-in-effect
      }
    } catch {
      // Ignore storage access errors.
    }
  }, []);

  function updateConsent(checked: boolean) {
    setConsent(checked);
    try {
      if (checked) window.sessionStorage.setItem(INTAKE_CONSENT_KEY, "1");
      else window.sessionStorage.removeItem(INTAKE_CONSENT_KEY);
    } catch {
      // Ignore storage access errors.
    }
  }

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-semibold text-slate-900">{P.title}</h1>
          <p className="text-sm text-slate-600">{P.sub}</p>
        </div>
        <div className="inline-flex rounded-lg bg-slate-100 p-1 text-sm font-medium" role="tablist">
          {([["webhook", P.tabWebhook], ["documents", P.tabDocs]] as const).map(([k, l]) => (
            <button key={k} type="button" role="tab" aria-selected={tab === k} onClick={() => setTab(k)}
              className={cx("rounded-md px-3 py-1.5", tab === k ? "bg-white text-slate-900 shadow-sm" : "text-slate-600 hover:text-slate-800")}>{l}</button>
          ))}
        </div>
      </div>
      {tab === "webhook"
        ? <Playground consent={consent} onConsent={updateConsent} />
        : <DocumentUpload consent={consent} onConsent={updateConsent} />}
    </div>
  );
}

function IntakeConsentBox({ checked, onChange }: { checked: boolean; onChange: (v: boolean) => void }) {
  const { t } = useI18n();
  const P = t.playground;
  return (
    <label className="flex items-start gap-2.5 rounded-lg border border-slate-200 bg-slate-50 px-3 py-2 text-xs leading-relaxed text-slate-600">
      <input
        type="checkbox"
        checked={checked}
        onChange={(e) => onChange(e.target.checked)}
        className="mt-0.5 h-4 w-4 shrink-0 accent-indigo-600"
      />
      <span>
        {P.consentA}
        <Link href="/legal/privacy" className="font-medium text-indigo-700 underline underline-offset-2 hover:text-indigo-800">
          {P.consentLink}
        </Link>
        {P.consentB}
      </span>
    </label>
  );
}

interface Shot {
  at: string;
  template: string;
  status: number;
  latencyMs: number;
  body: unknown;
}

function Playground({ consent, onConsent }: { consent: boolean; onConsent: (v: boolean) => void }) {
  const { t } = useI18n();
  const P = t.playground;
  const [tpl, setTpl] = useState(templates[0].id);
  const [payload, setPayload] = useState(() => JSON.stringify(templates[0].build(), null, 2));
  // En AWS el webhook de radicación tiene su propia Function URL (distinta a console-api).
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

  const parsedState = (() => {
    try {
      const parsed = JSON.parse(payload) as { isAnonymous?: boolean; remitterEmail?: string; remitterPhone?: unknown };
      const strictAnon = parsed.isAnonymous === true;
      return {
        ok: true,
        strictAnon,
        isAnonymous: strictAnon || !parsed.remitterEmail,
        remitterPhone: !strictAnon && typeof parsed.remitterPhone === "string" ? parsed.remitterPhone : "",
      };
    } catch {
      return { ok: false, strictAnon: false, isAnonymous: false, remitterPhone: "" };
    }
  })();

  function toggleAnonymous(checked: boolean) {
    setErr(null);
    try {
      const obj = JSON.parse(payload) as Record<string, unknown>;
      if (checked) {
        obj.isAnonymous = true;
        delete obj.remitterName;
        delete obj.remitterEmail;
        delete obj.remitterPhone;
      } else {
        delete obj.isAnonymous;
        if (!obj.remitterName) obj.remitterName = "Ana María Gómez";
        if (!obj.remitterEmail) obj.remitterEmail = "ana.gomez@example.co";
      }
      setPayload(JSON.stringify(obj, null, 2));
    } catch {
      setErr(P.fixJson);
    }
  }

  function updatePhone(value: string) {
    setErr(null);
    try {
      const obj = JSON.parse(payload) as Record<string, unknown>;
      if (value.trim() === "") {
        delete obj.remitterPhone;
      } else {
        obj.remitterPhone = value;
      }
      setPayload(JSON.stringify(obj, null, 2));
    } catch {
      setErr(P.fixJsonPhone);
    }
  }

  function pick(id: string) {
    setTpl(id);
    setPayload(JSON.stringify(templates.find((x) => x.id === id)!.build(), null, 2));
  }

  async function fire() {
    setErr(null);
    if (!consent) {
      setErr(P.errConsent);
      return;
    }
    let body: unknown;
    try {
      body = JSON.parse(payload);
    } catch {
      setErr(P.invalidJson);
      return;
    }
    setBusy(true);
    try {
      const r = await api.simulate(body);
      setHistory((h) => [{ at: fmtTime(new Date()), template: tpl, ...r }, ...h].slice(0, 20));
      window.dispatchEvent(new Event("pqr-credits"));
    } catch (e) {
      setErr(errorText(e));
    } finally {
      setBusy(false);
    }
  }

  const curl = `curl -X POST ${endpoint ?? P.loadingEndpoint} \\
  -H "Content-Type: application/json" \\
  -H "X-API-Key: $PQR_API_KEY" \\
  --data @pqr.json`;

  return (
    <div className="grid gap-4 lg:grid-cols-[1fr_1fr]">
      <div className="space-y-4">
        <Card title={P.tabWebhook}>
          <p className="text-sm text-slate-600">{P.simIntro}</p>
          <div className="mt-3 grid gap-2 sm:grid-cols-2">
            {templates.map((x) => (
              <button key={x.id} type="button" onClick={() => pick(x.id)}
                className={cx("rounded-lg border p-3 text-left text-sm transition",
                  tpl === x.id ? "border-indigo-500 bg-indigo-50 ring-2 ring-indigo-100" : "border-slate-200 hover:border-slate-300",
                  x.tone === "attack" && tpl !== x.id && "border-rose-200 bg-rose-50/40")}>
                <p className="font-medium text-slate-900">{P.templates[x.id]?.title ?? x.title}</p>
                <p className="mt-1 text-xs text-slate-600">{P.templates[x.id]?.hint ?? x.hint}</p>
              </button>
            ))}
          </div>
        </Card>

        <Card title={P.connectTitle}>
          <ol className="list-decimal space-y-1 pl-5 text-sm text-slate-600">
            <li>{P.connect1A}<Link href="/settings" className="text-indigo-600 underline">{P.connect1Link}</Link>{P.connect1B}</li>
            <li>{P.connect2}</li>
          </ol>
          <dl className="mt-3 space-y-1 text-xs text-slate-600">
            <div><dt className="inline font-semibold">Endpoint (POST): </dt>
              <dd className="inline break-all font-mono text-slate-900">{endpoint ?? P.loading}</dd></div>
            <div><dt className="inline font-semibold">{P.headers}</dt>
              <dd className="inline font-mono">Content-Type: application/json · X-API-Key: {P.yourKey}</dd></div>
            <div><dt className="inline font-semibold">{P.body}</dt>
              <dd className="inline">{P.bodyNote}</dd></div>
          </dl>
          <pre className="mt-3 overflow-x-auto rounded-lg bg-slate-950 p-3 text-[11px] leading-relaxed text-slate-200">{curl}</pre>
          <p className="mt-2 text-xs text-slate-500">{P.requiredNote}</p>
          <p className="mt-2 text-xs text-slate-500">{P.responsesNote}</p>
        </Card>
      </div>

      <div className="space-y-4">
        <Card title={P.requestTitle} actions={
          <button type="button" onClick={fire} disabled={busy} className="inline-flex items-center gap-2 rounded-md bg-indigo-600 px-4 py-1.5 text-sm font-semibold text-white hover:bg-indigo-700 disabled:opacity-60">
            {busy ? <><Spinner /> {t.common.sending}</> : P.fire}
          </button>
        }>
          <label className="mb-3 flex items-center justify-between gap-3 rounded-lg border border-violet-200 bg-violet-50/70 px-3 py-2 text-sm text-violet-950">
            <span>
              <span className="font-semibold">{P.anonToggle}</span>
              <span className="block text-xs text-violet-800">{P.anonToggleHint}</span>
            </span>
            <input type="checkbox" checked={parsedState.isAnonymous} onChange={(e) => toggleAnonymous(e.target.checked)}
              className="h-4 w-4 shrink-0 accent-violet-600" />
          </label>
          <div className="mb-3">
            <label className="block text-xs font-medium text-slate-700">
              {P.phoneLabel}
              <input
                type="tel"
                inputMode="tel"
                value={parsedState.remitterPhone}
                disabled={parsedState.strictAnon || !parsedState.ok}
                placeholder={P.phonePh}
                onChange={(e) => updatePhone(e.target.value)}
                className={cx(inputCls, "mt-1 font-mono text-xs disabled:bg-slate-100 disabled:text-slate-400")}
              />
            </label>
            <p className="mt-1 text-[11px] text-slate-500">{P.phoneHint}</p>
          </div>
          <textarea value={payload} onChange={(e) => setPayload(e.target.value)} spellCheck={false} aria-label={P.payloadLabel}
            className="h-80 w-full rounded-lg border border-slate-300 p-3 font-mono text-[11px] leading-relaxed outline-none focus:border-indigo-500 focus:ring-2 focus:ring-indigo-100" />
          <div className="mt-3">
            <IntakeConsentBox checked={consent} onChange={(v) => { onConsent(v); if (v) setErr(null); }} />
          </div>
          {err && <div className="mt-2"><Alert>{err}</Alert></div>}
        </Card>

        <Card title={P.responsesTitle}>
          {history.length === 0 && <p className="text-sm text-slate-500">{P.noResponses}</p>}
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
                    <span className="text-slate-500">{h.at} · {h.latencyMs} ms · {P.templates[h.template]?.title ?? h.template}</span>
                    {caseId && <Link href="/dashboard" className="ml-auto text-indigo-600 hover:underline">{t.common.openInInbox}</Link>}
                    {h.status === 402 && <Link href="/billing" className="ml-auto font-medium text-amber-700 hover:underline">{P.buyCredits}</Link>}
                  </div>
                  {b?.lookupPin && (
                    <div className="mb-2 rounded-md border border-violet-200 bg-violet-50 px-3 py-2 text-xs text-violet-950">
                      <p className="font-semibold">{P.pinTitle}</p>
                      <p className="mt-0.5">
                        {P.pinA}<span className="font-mono font-semibold">{b.radicadoNumber}</span>{P.pinB}
                        <span className="font-mono font-bold tracking-widest">{b.lookupPin}</span> ·{" "}
                        <Link href={`/consulta?radicado=${encodeURIComponent(b.radicadoNumber ?? "")}`} className="font-medium underline">{P.openPortal}</Link>{P.pinNote}
                      </p>
                    </div>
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

interface UploadItem {
  id?: string;
  name: string;
  size: number;
  status?: UploadStatus;
  error?: string;
  phase: "signing" | "uploading" | "tracking" | "finished";
}

function DocumentUpload({ consent, onConsent }: { consent: boolean; onConsent: (v: boolean) => void }) {
  const { t } = useI18n();
  const P = t.playground;
  const [items, setItems] = useState<UploadItem[]>([]);
  const [drag, setDrag] = useState(false);
  const [busy, setBusy] = useState<string | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const update = (name: string, patch: Partial<UploadItem>) =>
    setItems((xs) => xs.map((x) => (x.name === name && x.phase !== "finished" ? { ...x, ...patch } : x)));

  async function send(file: File) {
    if (!consent) {
      setErr(P.errConsent);
      return;
    }
    setErr(null);
    const name = `${file.name} · ${fmtTime(new Date())}`;
    setItems((xs) => [{ name, size: file.size, phase: "signing" as const }, ...xs].slice(0, 10));
    if (file.size === 0 || file.size > MAX_BYTES) {
      update(name, { phase: "finished", error: P.fileSize });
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
    { id: "docx", label: P.samples.docx, ext: ".docx", make: sampleDocx },
    { id: "xlsx", label: P.samples.xlsx, ext: ".xlsx", make: sampleXlsx },
    { id: "txt", label: P.samples.txt, ext: ".txt", make: async () => sampleTxt() },
    { id: "meme", label: P.samples.meme, ext: ".txt", make: async () => sampleMeme() },
    { id: "blank", label: P.samples.blank, ext: ".txt", make: async () => sampleBlank() },
  ];

  return (
    <div className="grid gap-4 lg:grid-cols-[1fr_1fr]">
      <div className="space-y-4">
        <Card title={P.uploadTitle}>
          <label
            onDragOver={(e) => { e.preventDefault(); setDrag(true); }}
            onDragLeave={() => setDrag(false)}
            onDrop={(e) => { e.preventDefault(); setDrag(false); onFiles(e.dataTransfer.files); }}
            className={cx("flex cursor-pointer flex-col items-center justify-center rounded-xl border-2 border-dashed px-6 py-10 text-center transition",
              drag ? "border-indigo-500 bg-indigo-50" : "border-slate-300 bg-slate-50 hover:border-slate-400")}>
            <input type="file" accept={ACCEPT} multiple className="sr-only" onChange={(e) => { onFiles(e.target.files); e.target.value = ""; }} />
            <svg aria-hidden="true" viewBox="0 0 24 24" className="h-8 w-8 text-slate-500" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
              <path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z" />
              <polyline points="14 2 14 8 20 8" />
              <line x1="12" y1="18" x2="12" y2="12" />
              <polyline points="9 15 12 12 15 15" />
            </svg>
            <span className="mt-2 font-medium text-slate-800">{P.drop}</span>
            <span className="mt-1 text-xs text-slate-600">{P.dropHint}</span>
          </label>
          <div className="mt-3">
            <IntakeConsentBox checked={consent} onChange={(v) => { onConsent(v); if (v) setErr(null); }} />
          </div>
          {err && <div className="mt-2"><Alert>{err}</Alert></div>}
          <p className="mt-3 text-xs text-slate-500">{P.uploadNote}</p>
        </Card>

        <Card title={P.samplesTitle}>
          <ul className="divide-y divide-slate-100">
            {samples.map((s) => (
              <li key={s.id} className="flex items-center justify-between gap-3 py-2.5">
                <div>
                  <p className="text-sm font-medium text-slate-900">{s.label} <span className="font-mono text-xs text-slate-500">{s.ext}</span></p>
                  <p className="text-xs text-slate-600">{s.id === "meme" ? P.sampleMemeHint : s.id === "blank" ? P.sampleBlankHint : P.sampleHint}</p>
                </div>
                <div className="flex shrink-0 gap-2">
                  <button type="button" onClick={async () => download(await s.make())} className="rounded-md border border-slate-300 px-2.5 py-1 text-xs hover:bg-slate-50">{t.common.download}</button>
                  <button type="button" disabled={!!busy} onClick={async () => { setBusy(s.id); try { await send(await s.make()); } finally { setBusy(null); } }}
                    className="inline-flex items-center gap-1.5 rounded-md bg-indigo-600 px-2.5 py-1 text-xs font-semibold text-white disabled:opacity-60">
                    {busy === s.id && <Spinner className="h-3 w-3" />} {t.common.send}
                  </button>
                </div>
              </li>
            ))}
          </ul>
        </Card>
      </div>

      <Card title={P.statusTitle}>
        {items.length === 0 && <p className="text-sm text-slate-500">{P.noUploads}</p>}
        <ul className="space-y-3">
          {items.map((it) => <UploadRow key={it.name} item={it} />)}
        </ul>
      </Card>
    </div>
  );
}

function UploadRow({ item }: { item: UploadItem }) {
  const { t } = useI18n();
  const P = t.playground;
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
      <ol className="mt-3 grid grid-cols-2 gap-2 sm:grid-cols-4" aria-label={P.flowStatus}>
        {steps.map((s) => (
          <li key={s.key} className={cx("flex items-center gap-1.5 rounded-md px-2 py-1.5 text-[11px] font-medium",
            s.state === "done" ? "bg-emerald-50 text-emerald-800" : s.state === "active" ? "bg-indigo-50 text-indigo-700"
              : s.state === "failed" ? "bg-rose-50 text-rose-700" : "bg-slate-100 text-slate-600")}>
            <span aria-hidden="true">{s.state === "done" ? "✓" : s.state === "failed" ? "✕" : s.state === "active" ? "…" : "○"}</span>
            {stepLabel(t, s.key)}
          </li>
        ))}
      </ol>
      {item.error && <div className="mt-2"><Alert>{item.error}</Alert></div>}
      {st?.stage === "REJECTED" && (
        <div className="mt-2"><Alert title={P.rejected}>{P.reasons[st.reason ?? ""] ?? st.reason}</Alert></div>
      )}
      {st?.caseId && (
        <p className="mt-2 text-xs text-slate-600">
          {P.caseLine(st.radicadoNumber ?? "")}{st.caseStatus === "REJECTED_SECURITY" ? P.caseSecurity : st.caseStatus === "REJECTED_IRRELEVANT" ? P.caseIrrelevant : st.stage === "INVESTIGATED" ? P.caseReady : P.caseInvestigating} ·{" "}
          <Link href="/dashboard" className="font-medium text-indigo-600 hover:underline">{t.common.openInInbox}</Link>
        </p>
      )}
    </li>
  );
}
