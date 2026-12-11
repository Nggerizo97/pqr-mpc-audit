"use client";

import { Suspense, useCallback, useEffect, useState } from "react";
import { useSearchParams } from "next/navigation";
import { Markdown } from "@/components/Markdown";
import { Alert, Field, inputCls, Logo, Spinner } from "@/components/ui";
import { ApiError, errorText, publicApi } from "@/lib/api";
import { cx, fmtDate, fmtDateTime } from "@/lib/format";
import type { PublicCase } from "@/lib/types";

// Public lookup portal for petitioners (no sign-in). Anonymous petitioners use
// their tracking number (radicado) + PIN; the response email links carry a
// signed token instead. Opening a link never confirms or objects by itself:
// the petitioner must press a button (mail scanners prefetch links).

const statusES: Record<PublicCase["status"], { label: string; tone: string }> = {
  IN_REVIEW: { label: "En trámite", tone: "bg-indigo-50 text-indigo-800 ring-indigo-200" },
  AWAITING_INFO: { label: "Pendiente de información suya", tone: "bg-amber-50 text-amber-900 ring-amber-200" },
  PROPOSED_RESOLUTION: { label: "Respondida · pendiente de su conformidad", tone: "bg-sky-50 text-sky-900 ring-sky-200" },
  OBJECTED: { label: "Objeción recibida · en segunda revisión", tone: "bg-orange-50 text-orange-900 ring-orange-200" },
  CLOSED_CONFIRMED: { label: "Cerrada", tone: "bg-emerald-50 text-emerald-800 ring-emerald-200" },
  CLOSED_EXPIRED: { label: "Cerrada", tone: "bg-emerald-50 text-emerald-800 ring-emerald-200" },
  CLOSED: { label: "Cerrada", tone: "bg-emerald-50 text-emerald-800 ring-emerald-200" },
  WITHDRAWN: { label: "Cerrada por desistimiento", tone: "bg-zinc-100 text-zinc-700 ring-zinc-200" },
  NOT_PROCESSED: { label: "No tramitada", tone: "bg-zinc-100 text-zinc-700 ring-zinc-200" },
};

const closureES: Record<string, string> = {
  CITIZEN_CONFIRMED: "Usted confirmó su conformidad con la respuesta.",
  WINDOW_EXPIRED: "El plazo para manifestar inconformidad terminó sin objeciones.",
  SECOND_REVIEW: "Se emitió una respuesta complementaria tras la segunda revisión de su objeción.",
};

export default function ConsultaPage() {
  return (
    <main className="min-h-screen bg-slate-50">
      <header className="border-b border-slate-200 bg-white">
        <div className="mx-auto flex max-w-3xl items-center justify-between px-4 py-3">
          <Logo />
          <span className="text-xs text-slate-500">Consulta pública de PQR</span>
        </div>
      </header>
      <div className="mx-auto max-w-3xl px-4 py-8">
        <Suspense fallback={<p className="text-sm text-slate-500">Cargando…</p>}>
          <Consulta />
        </Suspense>
      </div>
    </main>
  );
}

function Consulta() {
  const params = useSearchParams();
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
      setErr(e instanceof ApiError && e.status === 404
        ? "No encontramos una solicitud con ese número de radicado y PIN. Revise ambos datos."
        : e instanceof ApiError && e.status === 401 ? "El enlace no es válido o expiró para ese número de radicado. Puede consultar con su PIN." : errorText(e));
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
      setDone(action === "CONFIRM"
        ? "Gracias. Registramos su conformidad y el caso quedó cerrado."
        : "Recibimos su objeción. Un segundo nivel de revisión analizará los puntos que plantea y le enviaremos una respuesta complementaria.");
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
        <h1 className="text-2xl font-semibold text-slate-900">Consulte su PQR</h1>
        <p className="mt-1 text-sm text-slate-600">
          Vea el estado de su petición, queja o reclamo y la respuesta oficial. Si la presentó de forma anónima o sin correo
          electrónico, use el número de radicado y el PIN que recibió al radicarla.
        </p>
      </div>

      {(!initialToken || (!!err && !data)) && (
        <form onSubmit={(e) => { e.preventDefault(); void lookup({ pin }, radicado); }}
          className="grid gap-3 rounded-xl border border-slate-200 bg-white p-4 sm:grid-cols-[1fr_180px_auto] sm:items-end">
          <Field label="Número de radicado">
            <input required className={inputCls} placeholder="PQR-2026-00012" value={radicado} autoComplete="off"
              onChange={(e) => setRadicado(e.target.value)} />
          </Field>
          <Field label="PIN">
            <input required className={cx(inputCls, "font-mono uppercase tracking-widest")} placeholder="AB3K9Z" maxLength={8}
              autoComplete="off" value={pin} onChange={(e) => setPin(e.target.value)} />
          </Field>
          <button type="submit" disabled={!!busy}
            className="flex items-center justify-center gap-2 rounded-lg bg-indigo-600 px-4 py-2 text-sm font-semibold text-white hover:bg-indigo-700 disabled:opacity-60">
            {busy === "lookup" && <Spinner />} Consultar
          </button>
        </form>
      )}

      {busy === "lookup" && initialToken && <p className="flex items-center gap-2 text-sm text-slate-500"><Spinner /> Consultando su caso…</p>}
      {err && <Alert>{err}</Alert>}
      {done && <Alert tone="success">{done}</Alert>}

      {data && <CaseCard c={data} initialMode={initialMode}
        busy={busy} canAct={!!token} onFeedback={feedback} />}

      <p className="text-xs text-slate-500">
        No comparta su PIN ni los enlaces de su correo: permiten consultar su caso y responder por usted.
      </p>
    </div>
  );
}

function CaseCard({ c, initialMode, busy, canAct, onFeedback }: {
  c: PublicCase; initialMode: "confirm" | "object" | null; busy: string | null; canAct: boolean;
  onFeedback: (a: "CONFIRM" | "OBJECT", reason?: string) => void;
}) {
  const [mode, setMode] = useState<"confirm" | "object" | null>(initialMode);
  const [reason, setReason] = useState("");
  const st = statusES[c.status] ?? statusES.IN_REVIEW;
  return (
    <article className="space-y-4 rounded-xl border border-slate-200 bg-white p-5">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <p className="font-mono text-sm text-slate-500">{c.radicadoNumber}</p>
          {c.subject && <h2 className="mt-0.5 text-lg font-semibold text-slate-900">{c.subject}</h2>}
          <p className="text-sm text-slate-500">
            {c.company}{c.legalType ? ` · ${c.legalType}` : ""} · radicada el {fmtDate(c.filedAt)}
          </p>
        </div>
        <span className={cx("rounded-full px-2.5 py-1 text-xs font-semibold ring-1 ring-inset", st.tone)}>{st.label}</span>
      </div>

      {c.status === "IN_REVIEW" && c.slaDeadline && (
        <p className="text-sm text-slate-700">
          Fecha máxima de respuesta: <b>{fmtDate(c.slaDeadline)}</b>
          {typeof c.businessDaysRemaining === "number" && c.businessDaysRemaining >= 0 && ` (${c.businessDaysRemaining} días hábiles)`}.
        </p>
      )}
      {c.status === "NOT_PROCESSED" && (
        <p className="text-sm text-slate-700">El documento recibido no contenía una solicitud que se pudiera tramitar. Puede presentarla nuevamente.</p>
      )}
      {c.clarificationRequest && (
        <div className="rounded-lg border border-amber-200 bg-amber-50 p-3 text-sm text-amber-950">
          <p className="font-semibold">Necesitamos que complete su solicitud</p>
          <p className="mt-1 whitespace-pre-wrap">{c.clarificationRequest.message}</p>
          <p className="mt-2 text-xs">
            Envíe la información por el mismo canal en que radicó, indicando el número de radicado, a más tardar el{" "}
            <b>{fmtDate(c.clarificationRequest.respondBy)}</b>. Mientras tanto el plazo de respuesta está suspendido (Ley 1755 de 2015, art. 17).
          </p>
        </div>
      )}

      {c.response && (
        <section>
          <h3 className="text-sm font-semibold text-slate-900">
            {c.closureReason === "SECOND_REVIEW" ? "Respuesta complementaria (segunda revisión)" : "Respuesta oficial"}
            {c.responseIssuedAt && <span className="ml-2 font-normal text-slate-500">· {fmtDateTime(c.responseIssuedAt)}</span>}
          </h3>
          <Markdown text={c.response} className="mt-2 rounded-lg border border-slate-200 bg-slate-50 p-4 text-sm leading-relaxed text-slate-800" />
          {c.previousResponse && (
            <details className="mt-2">
              <summary className="cursor-pointer text-xs font-medium text-slate-500">Ver la respuesta anterior</summary>
              <Markdown text={c.previousResponse} className="mt-2 rounded-lg border border-dashed border-slate-300 p-4 text-sm text-slate-600" />
            </details>
          )}
        </section>
      )}

      {c.status === "OBJECTED" && (
        <p className="text-sm text-orange-900">
          Recibimos su objeción{c.objectedAt ? ` (${fmtDateTime(c.objectedAt)})` : ""}. El caso no se cerrará hasta que un segundo nivel de
          revisión emita una respuesta complementaria motivada.
        </p>
      )}
      {c.closureReason && <p className="text-sm text-emerald-800">✓ {closureES[c.closureReason]}</p>}

      {c.canGiveFeedback && (
        <section className="rounded-lg border border-sky-200 bg-sky-50 p-4">
          <p className="text-sm text-sky-950">
            ¿Esta respuesta resuelve su solicitud? Tiene hasta el <b>{c.conformityDeadline ? fmtDateTime(c.conformityDeadline) : "—"}</b>{" "}
            para confirmar o presentar una objeción. Si no responde, el caso se cerrará.
          </p>
          {!canAct ? (
            <p className="mt-2 text-xs text-sky-900">Consulte con su número de radicado y PIN para responder.</p>
          ) : mode === null ? (
            <div className="mt-3 flex flex-wrap gap-2">
              <button onClick={() => setMode("confirm")} className="rounded-md bg-emerald-600 px-4 py-2 text-sm font-semibold text-white hover:bg-emerald-700">
                Confirmar conformidad y cerrar el caso
              </button>
              <button onClick={() => setMode("object")} className="rounded-md border border-amber-400 bg-white px-4 py-2 text-sm font-semibold text-amber-800 hover:bg-amber-50">
                Presentar objeción / Solicitar aclaración
              </button>
            </div>
          ) : mode === "confirm" ? (
            <div className="mt-3 rounded-md bg-white p-3">
              <p className="text-sm text-slate-700">Al confirmar, su caso quedará cerrado. ¿Está conforme con la respuesta?</p>
              <div className="mt-2 flex gap-2">
                <button onClick={() => onFeedback("CONFIRM")} disabled={!!busy}
                  className="flex items-center gap-2 rounded-md bg-emerald-600 px-4 py-2 text-sm font-semibold text-white disabled:opacity-60">
                  {busy === "CONFIRM" && <Spinner />} Sí, estoy conforme
                </button>
                <button onClick={() => setMode(null)} className="rounded-md border border-slate-300 px-3 py-2 text-sm">Volver</button>
              </div>
            </div>
          ) : (
            <div className="mt-3 rounded-md bg-white p-3">
              <Field label="¿Con qué no está de acuerdo o qué quedó sin resolver?" hint="Sea concreto: cada punto será revisado por un segundo nivel.">
                <textarea value={reason} onChange={(e) => setReason(e.target.value)} rows={5} maxLength={4000} className={inputCls} />
              </Field>
              <div className="mt-2 flex gap-2">
                <button onClick={() => onFeedback("OBJECT", reason)} disabled={!!busy || reason.trim().length < 15}
                  className="flex items-center gap-2 rounded-md bg-amber-600 px-4 py-2 text-sm font-semibold text-white disabled:opacity-60">
                  {busy === "OBJECT" && <Spinner />} Enviar objeción
                </button>
                <button onClick={() => setMode(null)} className="rounded-md border border-slate-300 px-3 py-2 text-sm">Volver</button>
              </div>
            </div>
          )}
        </section>
      )}
    </article>
  );
}
