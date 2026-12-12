"use client";

import { Suspense, useCallback, useEffect, useState } from "react";
import { useSearchParams } from "next/navigation";
import Link from "next/link";
import { Markdown } from "@/components/Markdown";
import { Alert, Field, inputCls, Logo, Skeleton, Spinner } from "@/components/ui";
import { SiteFooter } from "@/components/Footer";
import { ApiError, errorText, publicApi } from "@/lib/api";
import { cx, fmtDate, fmtDateTime } from "@/lib/format";
import type { PublicCase } from "@/lib/types";
import { LanguageToggle, useI18n } from "@/components/LanguageProvider";

// Public lookup portal for petitioners (no sign-in). Anonymous petitioners use
// their tracking number (radicado) + PIN; the response email links carry a
// signed token instead. Opening a link never confirms or objects by itself:
// the petitioner must press a button (mail scanners prefetch links).

const statusTone: Record<PublicCase["status"], string> = {
  IN_REVIEW: "bg-indigo-50 text-indigo-800 ring-indigo-200",
  AWAITING_INFO: "bg-amber-50 text-amber-900 ring-amber-200",
  PROPOSED_RESOLUTION: "bg-sky-50 text-sky-900 ring-sky-200",
  OBJECTED: "bg-orange-50 text-orange-900 ring-orange-200",
  CLOSED_CONFIRMED: "bg-emerald-50 text-emerald-800 ring-emerald-200",
  CLOSED_EXPIRED: "bg-emerald-50 text-emerald-800 ring-emerald-200",
  CLOSED: "bg-emerald-50 text-emerald-800 ring-emerald-200",
  WITHDRAWN: "bg-zinc-100 text-zinc-700 ring-zinc-200",
  NOT_PROCESSED: "bg-zinc-100 text-zinc-700 ring-zinc-200",
};

function ConsultaSkeleton({ label }: { label: string }) {
  return (
    <div aria-busy="true" aria-label={label} className="space-y-4 rounded-xl border border-slate-200 bg-white p-5">
      <div className="flex items-start justify-between gap-3">
        <div className="space-y-2">
          <Skeleton className="h-4 w-32" />
          <Skeleton className="h-6 w-64" />
          <Skeleton className="h-4 w-48" />
        </div>
        <Skeleton className="h-6 w-28 rounded-full" />
      </div>
      <Skeleton className="h-28 rounded-lg" />
    </div>
  );
}

export default function ConsultaPage() {
  const { t } = useI18n();
  return (
    <div className="flex min-h-screen flex-col bg-slate-50">
      <header className="border-b border-slate-200 bg-white">
        <div className="mx-auto flex max-w-3xl items-center justify-between px-4 py-3">
          <Link href="/"><Logo /></Link>
          <span className="flex items-center gap-3">
            <span className="hidden text-xs text-slate-600 sm:inline">{t.consulta.headerTag}</span>
            <LanguageToggle />
          </span>
        </div>
      </header>
      <main className="mx-auto w-full max-w-3xl flex-1 px-4 py-8">
        <Suspense fallback={<ConsultaSkeleton label={t.common.loading} />}>
          <Consulta />
        </Suspense>
      </main>
      <SiteFooter compact />
    </div>
  );
}

function Consulta() {
  const params = useSearchParams();
  const { t } = useI18n();
  const C = t.consulta;
  const [initialToken] = useState(() => params.get("token") ?? "");
  const [initialRadicado] = useState(() => params.get("radicado") ?? "");
  const [initialMode] = useState<"confirm" | "object" | null>(() => {
    const a = params.get("action");
    return a === "object" ? "object" : a === "confirm" ? "confirm" : null;
  });
  const [radicado, setRadicado] = useState(initialRadicado);
  const [pin, setPin] = useState("");
  const [data, setData] = useState<PublicCase | null>(null);
  const [token, setToken] = useState(initialToken);
  const [busy, setBusy] = useState<string | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [done, setDone] = useState<string | null>(null);

  const lookup = useCallback(async (cred: { pin?: string; token?: string }, rad: string) => {
    setBusy("lookup");
    setErr(null);
    try {
      const r = await publicApi.lookup(rad, cred);
      setData(r.case);
      if (r.case.feedbackToken) setToken(r.case.feedbackToken);
    } catch (e) {
      setData(null);
      setErr(e instanceof ApiError && e.status === 404 ? "notFound" : e instanceof ApiError && e.status === 401 ? "badLink" : errorText(e));
    } finally {
      setBusy(null);
    }
  }, []);

  // Scrub bearer token and action from the address bar / browser history immediately on mount.
  useEffect(() => {
    if (typeof window !== "undefined" && (window.location.search.includes("token=") || window.location.search.includes("action="))) {
      const clean = new URL(window.location.href);
      clean.searchParams.delete("token");
      clean.searchParams.delete("action");
      window.history.replaceState(null, "", `${clean.pathname}${clean.search}${clean.hash}`);
    }
  }, []);

  useEffect(() => {
    if (initialToken && initialRadicado) void lookup({ token: initialToken }, initialRadicado); // eslint-disable-line react-hooks/set-state-in-effect
  }, [initialRadicado, initialToken, lookup]);

  async function feedback(action: "CONFIRM" | "OBJECT", reason?: string) {
    if (!data) return;
    setBusy(action);
    setErr(null);
    try {
      const r = await publicApi.feedback(data.radicadoNumber, token, action, reason);
      setData(r.case);
      setDone(action === "CONFIRM" ? "confirmed" : "objected");
    } catch (e) {
      const body = e instanceof ApiError ? (e.body as { case?: PublicCase } | undefined) : undefined;
      if (body?.case) setData(body.case);
      setErr(errorText(e));
    } finally {
      setBusy(null);
    }
  }

  return (
    <div className="space-y-5">
      <div>
        <h1 className="text-2xl font-semibold text-slate-900">{C.title}</h1>
        <p className="mt-1 text-sm text-slate-600">{C.intro}</p>
      </div>

      {(!initialToken || (!!err && !data)) && (
        <form onSubmit={(e) => { e.preventDefault(); void lookup({ pin }, radicado); }}
          className="grid gap-3 rounded-xl border border-slate-200 bg-white p-4 sm:grid-cols-[1fr_180px_auto] sm:items-end">
          <Field label={C.radicado}>
            <input required className={inputCls} placeholder="PQR-2026-00012" value={radicado} autoComplete="off"
              onChange={(e) => setRadicado(e.target.value)} />
          </Field>
          <Field label={C.pin}>
            <input required className={cx(inputCls, "font-mono uppercase tracking-widest")} placeholder="AB3K9Z" maxLength={8}
              autoComplete="off" value={pin} onChange={(e) => setPin(e.target.value)} />
          </Field>
          <button type="submit" disabled={!!busy}
            className="flex items-center justify-center gap-2 rounded-lg bg-indigo-600 px-4 py-2 text-sm font-semibold text-white hover:bg-indigo-700 disabled:opacity-60">
            {busy === "lookup" && <Spinner />} {C.lookup}
          </button>
        </form>
      )}

      {busy === "lookup" && !data && <ConsultaSkeleton label={C.looking} />}
      {/* Known outcomes are stored as keys so they follow a language switch. */}
      {err && <Alert>{err === "notFound" ? C.notFound : err === "badLink" ? C.badLink : err}</Alert>}
      {done && <Alert tone="success">{done === "confirmed" ? C.confirmed : C.objected}</Alert>}

      {data && <CaseCard c={data} initialMode={initialMode}
        busy={busy} canAct={!!token} onFeedback={feedback} />}

      <p className="text-xs text-slate-500">{C.warning}</p>
    </div>
  );
}

function CaseCard({ c, initialMode, busy, canAct, onFeedback }: {
  c: PublicCase; initialMode: "confirm" | "object" | null; busy: string | null; canAct: boolean;
  onFeedback: (a: "CONFIRM" | "OBJECT", reason?: string) => void;
}) {
  const [mode, setMode] = useState<"confirm" | "object" | null>(initialMode);
  const [reason, setReason] = useState("");
  const { t } = useI18n();
  const C = t.consulta;
  const tone = statusTone[c.status] ?? statusTone.IN_REVIEW;
  const label = C.statuses[c.status] ?? c.status;
  return (
    <article className="space-y-4 rounded-xl border border-slate-200 bg-white p-5">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <p className="font-mono text-sm text-slate-500">{c.radicadoNumber}</p>
          {c.subject && <h2 className="mt-0.5 text-lg font-semibold text-slate-900">{c.subject}</h2>}
          <p className="text-sm text-slate-500">
            {c.company}{c.legalType ? ` · ${C.legalNouns[c.legalType] ?? c.legalType}` : ""} · {C.filedOn(fmtDate(c.filedAt))}
          </p>
        </div>
        <span className={cx("rounded-full px-2.5 py-1 text-xs font-semibold ring-1 ring-inset", tone)}>{label}</span>
      </div>

      {c.status === "IN_REVIEW" && c.slaDeadline && (
        <p className="text-sm text-slate-700">
          {C.dueA}<b>{fmtDate(c.slaDeadline)}</b>
          {typeof c.businessDaysRemaining === "number" && c.businessDaysRemaining >= 0 && C.dueDays(c.businessDaysRemaining)}.
        </p>
      )}
      {c.status === "NOT_PROCESSED" && (
        <p className="text-sm text-slate-700">{C.notProcessed}</p>
      )}
      {c.clarificationRequest && (
        <div className="rounded-lg border border-amber-200 bg-amber-50 p-3 text-sm text-amber-950">
          <p className="font-semibold">{C.completeTitle}</p>
          <p className="mt-1 whitespace-pre-wrap">{c.clarificationRequest.message}</p>
          <p className="mt-2 text-xs">
            {C.completeA}<b>{fmtDate(c.clarificationRequest.respondBy)}</b>{C.completeB}
          </p>
        </div>
      )}

      {c.response && (
        <section>
          <h3 className="text-sm font-semibold text-slate-900">
            {c.closureReason === "SECOND_REVIEW" ? C.supplemental : C.official}
            {c.responseIssuedAt && <span className="ml-2 font-normal text-slate-500">· {fmtDateTime(c.responseIssuedAt)}</span>}
          </h3>
          <Markdown text={c.response} className="mt-2 rounded-lg border border-slate-200 bg-slate-50 p-4 text-sm leading-relaxed text-slate-800" />
          {c.previousResponse && (
            <details className="mt-2">
              <summary className="cursor-pointer text-xs font-medium text-slate-500">{C.previous}</summary>
              <Markdown text={c.previousResponse} className="mt-2 rounded-lg border border-dashed border-slate-300 p-4 text-sm text-slate-600" />
            </details>
          )}
        </section>
      )}

      {c.status === "OBJECTED" && (
        <p className="text-sm text-orange-900">
          {C.objectedA}{c.objectedAt ? ` (${fmtDateTime(c.objectedAt)})` : ""}{C.objectedB}
        </p>
      )}
      {c.closureReason && <p className="text-sm font-medium text-emerald-800">{C.closure[c.closureReason]}</p>}

      {c.canGiveFeedback && (
        <section className="rounded-lg border border-sky-200 bg-sky-50 p-4">
          <p className="text-sm text-sky-950">
            {C.feedbackA}<b>{c.conformityDeadline ? fmtDateTime(c.conformityDeadline) : "—"}</b>{C.feedbackB}
          </p>
          {!canAct ? (
            <p className="mt-2 text-xs text-sky-900">{C.usePin}</p>
          ) : mode === null ? (
            <div className="mt-3 flex flex-wrap gap-2">
              <button type="button" onClick={() => setMode("confirm")} className="rounded-md bg-emerald-600 px-4 py-2 text-sm font-semibold text-white hover:bg-emerald-700">
                {C.confirmBtn}
              </button>
              <button type="button" onClick={() => setMode("object")} className="rounded-md border border-amber-400 bg-white px-4 py-2 text-sm font-semibold text-amber-800 hover:bg-amber-50">
                {C.objectBtn}
              </button>
            </div>
          ) : mode === "confirm" ? (
            <div className="mt-3 rounded-md bg-white p-3">
              <p className="text-sm text-slate-700">{C.confirmQ}</p>
              <div className="mt-2 flex gap-2">
                <button type="button" onClick={() => onFeedback("CONFIRM")} disabled={!!busy}
                  className="flex items-center gap-2 rounded-md bg-emerald-600 px-4 py-2 text-sm font-semibold text-white disabled:opacity-60">
                  {busy === "CONFIRM" && <Spinner />} {C.yes}
                </button>
                <button type="button" onClick={() => setMode(null)} className="rounded-md border border-slate-300 px-3 py-2 text-sm">{t.common.back}</button>
              </div>
            </div>
          ) : (
            <div className="mt-3 rounded-md bg-white p-3">
              <Field label={C.objectLabel} hint={C.objectHint}>
                <textarea value={reason} onChange={(e) => setReason(e.target.value)} rows={5} maxLength={4000} className={inputCls} />
              </Field>
              <div className="mt-2 flex gap-2">
                <button type="button" onClick={() => onFeedback("OBJECT", reason)} disabled={!!busy || reason.trim().length < 15}
                  className="flex items-center gap-2 rounded-md bg-amber-600 px-4 py-2 text-sm font-semibold text-white disabled:opacity-60">
                  {busy === "OBJECT" && <Spinner />} {C.sendObjection}
                </button>
                <button type="button" onClick={() => setMode(null)} className="rounded-md border border-slate-300 px-3 py-2 text-sm">{t.common.back}</button>
              </div>
            </div>
          )}
        </section>
      )}
    </article>
  );
}
