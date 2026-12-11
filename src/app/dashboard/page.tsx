"use client";

import { useCallback, useEffect, useMemo, useState } from "react";
import Link from "next/link";
import { AppShell, Card, Modal, useMe } from "@/components/AppShell";
import { LegalBadge, RoutingPills, SecurityStatusBadge, SlaBadge, StatusBadge } from "@/components/Badges";
import { McpTimeline } from "@/components/McpTimeline";
import { Alert } from "@/components/ui";
import { api, errorText } from "@/lib/api";
import { FINAL_STATUSES, RESPONSE_ISSUED } from "@/lib/types";
import type { CaseNotice, CaseStatus, McpTraceLog, Notification, PqrCase } from "@/lib/types";
import { cx, fmtDate, fmtDateTime } from "@/lib/format";

const CLOSED_GROUP: CaseStatus[] = ["CLOSED", "CLOSED_CONFIRMED", "CLOSED_EXPIRED"];
const filters: { k: string; l: string; match: (s: CaseStatus) => boolean }[] = [
  { k: "ALL", l: "Todas", match: () => true },
  { k: "READY_FOR_REVIEW", l: "Por revisar", match: (s) => s === "READY_FOR_REVIEW" },
  { k: "OBJECTED", l: "Objetadas", match: (s) => s === "OBJECTED" },
  { k: "PROPOSED_RESOLUTION", l: "En conformidad", match: (s) => s === "PROPOSED_RESOLUTION" },
  { k: "AWAITING_INFO", l: "Requiere aclaración", match: (s) => s === "AWAITING_INFO" },
  { k: "ANALYZING", l: "En análisis", match: (s) => s === "ANALYZING" || s === "RECEIVED" },
  { k: "CLOSED", l: "Cerradas", match: (s) => CLOSED_GROUP.includes(s) },
  { k: "WITHDRAWN", l: "Desistidas", match: (s) => s === "WITHDRAWN" },
  { k: "REJECTED_SECURITY", l: "Seguridad", match: (s) => s === "REJECTED_SECURITY" },
  { k: "REJECTED_IRRELEVANT", l: "No es PQR", match: (s) => s === "REJECTED_IRRELEVANT" },
];

const isFinal = (s: CaseStatus) => FINAL_STATUSES.includes(s);
const answered = (s: CaseStatus) => s === "PROPOSED_RESOLUTION" || s === "OBJECTED";

export default function DashboardPage() {
  return (
    <AppShell>
      <Inbox />
    </AppShell>
  );
}

function Inbox() {
  const { isAdmin, me } = useMe();
  const [cases, setCases] = useState<PqrCase[]>([]);
  const [loaded, setLoaded] = useState(false);
  const [selected, setSelected] = useState<string | null>(null);
  const [filter, setFilter] = useState("ALL");

  const load = useCallback(async () => {
    try {
      const r = await api.listCases();
      setCases(r.items);
      setSelected((cur) => cur ?? r.items[0]?.id ?? null);
    } finally {
      setLoaded(true);
    }
  }, []);

  useEffect(() => {
    load();
    const t = setInterval(() => load().catch(() => {}), 3000);
    return () => clearInterval(t);
  }, [load]);

  const visible = useMemo(() => {
    const f = filters.find((x) => x.k === filter) ?? filters[0];
    return cases.filter((c) => f.match(c.status));
  }, [cases, filter]);
  const counts = useMemo(() => {
    const m: Record<string, number> = {};
    filters.forEach((f) => (m[f.k] = cases.filter((c) => f.match(c.status)).length));
    return m;
  }, [cases]);
  const atRisk = cases.filter((c) => c.status === "READY_FOR_REVIEW" && c.businessDaysRemaining <= 3).length;

  return (
    <div className="space-y-4">
      <WelcomeBanner company={me?.tenant.companyName} />
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Stat label="PQR abiertas" value={cases.filter((c) => !isFinal(c.status)).length} />
        <Stat label="Listas para revisión / objetadas" value={(counts.READY_FOR_REVIEW ?? 0) + (counts.OBJECTED ?? 0)} tone={counts.OBJECTED ? "amber" : "indigo"} />
        <Stat label="SLA en riesgo (≤3 días hábiles)" value={atRisk} tone={atRisk ? "rose" : undefined} />
        <Stat label="Rechazadas automáticamente (seguridad / no PQR)" value={(counts.REJECTED_SECURITY ?? 0) + (counts.REJECTED_IRRELEVANT ?? 0)}
          tone={(counts.REJECTED_SECURITY ?? 0) + (counts.REJECTED_IRRELEVANT ?? 0) ? "amber" : undefined} />
      </div>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-[380px_minmax(0,1fr)]">
        <Card title={isAdmin ? "Bandeja de PQR" : `Mi área${me?.user.areaName ? ` · ${me.user.areaName}` : ""}`}
          actions={isAdmin ? <Link href="/playground" className="text-xs font-medium text-indigo-600 hover:underline">+ Enviar PQR de prueba</Link> : undefined} className="lg:sticky lg:top-20 lg:h-[calc(100vh-7rem)] lg:overflow-hidden">
          <div className="-mx-4 -mt-4 mb-3 flex gap-1 overflow-x-auto border-b border-slate-100 px-3 py-2">
            {filters.map((f) => (
              <button key={f.k} onClick={() => setFilter(f.k)}
                className={cx("whitespace-nowrap rounded-full px-2.5 py-1 text-xs", filter === f.k ? "bg-slate-900 text-white" : "text-slate-600 hover:bg-slate-100")}>
                {f.l} <span className="opacity-60">{counts[f.k] ?? 0}</span>
              </button>
            ))}
          </div>
          <ul className="-mx-4 -mb-4 max-h-[60vh] divide-y divide-slate-100 overflow-y-auto lg:max-h-[calc(100%-2.5rem)]">
            {!loaded && <li className="p-4 text-sm text-slate-500">Cargando…</li>}
            {loaded && visible.length === 0 && (
              <li className="p-6 text-center text-sm text-slate-500">
                {isAdmin
                  ? <>Aún no hay PQR en esta vista. Envía una desde la <Link className="text-indigo-600 underline" href="/playground">Consola de pruebas</Link>.</>
                  : "No hay PQR enrutadas a tu área en este momento."}
              </li>
            )}
            {visible.map((c) => (
              <li key={c.id}>
                <button onClick={() => setSelected(c.id)} className={cx("w-full px-4 py-3 text-left hover:bg-slate-50", selected === c.id && "bg-indigo-50/60")}>
                  <div className="flex items-center justify-between gap-2">
                    <span className="font-mono text-xs text-slate-500">{c.radicadoNumber}</span>
                    <StatusBadge status={c.status} />
                  </div>
                  <p className="mt-1 line-clamp-1 text-sm font-medium text-slate-900">{c.subject}</p>
                  <div className="mt-1.5 flex flex-wrap items-center gap-1.5">
                    <LegalBadge type={c.legalType} />
                    {c.areaRouting?.map((r) => (
                      <span key={r.areaId} className="rounded bg-slate-100 px-1.5 py-0.5 text-[11px] text-slate-600">{r.area.split(" ")[0]} {r.weight}%</span>
                    ))}
                  </div>
                  {c.slaDeadline && !c.status.startsWith("REJECTED") && (
                    <div className="mt-1.5"><SlaBadge deadline={c.slaDeadline} remaining={c.businessDaysRemaining} closed={isFinal(c.status)} paused={c.status === "AWAITING_INFO"} answered={answered(c.status)} /></div>
                  )}
                </button>
              </li>
            ))}
          </ul>
        </Card>

        {selected ? <CaseDetail key={selected} id={selected} onChanged={load} /> : <Card><p className="text-sm text-slate-500">Selecciona una PQR para ver su detalle.</p></Card>}
      </div>
    </div>
  );
}

function Stat({ label, value, tone }: { label: string; value: number; tone?: "indigo" | "rose" | "amber" }) {
  const c = tone === "indigo" ? "text-indigo-700" : tone === "rose" ? "text-rose-700" : tone === "amber" ? "text-amber-700" : "text-slate-900";
  return (
    <div className="rounded-xl border border-slate-200 bg-white px-4 py-3">
      <p className="text-xs text-slate-500">{label}</p>
      <p className={cx("mt-1 text-2xl font-semibold", c)}>{value}</p>
    </div>
  );
}

function CaseDetail({ id, onChanged }: { id: string; onChanged: () => void }) {
  const { areas, isAdmin, refreshMe } = useMe();
  const [c, setC] = useState<PqrCase | null>(null);
  const [traces, setTraces] = useState<McpTraceLog[]>([]);
  const [draft, setDraft] = useState("");
  const [dirty, setDirty] = useState(false);
  const [busy, setBusy] = useState<string | null>(null);
  const [msg, setMsg] = useState<{ ok: boolean; t: string } | null>(null);
  const [confirm, setConfirm] = useState(false);
  const [notification, setNotification] = useState<Notification | null>(null);

  const load = useCallback(
    () =>
      api.getCase(id).then((r) => {
        setC(r.case);
        setTraces(r.traces);
        // Mientras sea editable (primera respuesta o respuesta complementaria de 2.ª revisión) muestra el borrador de trabajo.
        const editing = r.case.status === "READY_FOR_REVIEW" || (r.case.status === "OBJECTED" && !r.case.secondReviewCompleted);
        setDraft((d) => (dirty ? d : editing ? r.case.draftResponse || r.case.finalResponse || "" : r.case.finalResponse || r.case.draftResponse || ""));
      }),
    [id, dirty],
  );

  useEffect(() => {
    load().catch(() => {});
  }, [load]);
  useEffect(() => {
    if (c && (c.status === "RECEIVED" || c.status === "ANALYZING")) {
      const t = setInterval(() => load().catch(() => {}), 1000);
      return () => clearInterval(t);
    }
    if (c && c.status === "OBJECTED" && !c.objectionReview) {
      const t = setInterval(() => load().catch(() => {}), 3000);
      const stop = setTimeout(() => clearInterval(t), 120_000);
      return () => { clearInterval(t); clearTimeout(stop); };
    }
    if (c && RESPONSE_ISSUED.includes(c.status) && c.notificationStatus === "QUEUED") {
      const t = setInterval(() => load().catch(() => {}), 3000);
      const stop = setTimeout(() => clearInterval(t), 120_000);
      return () => { clearInterval(t); clearTimeout(stop); };
    }
  }, [c, load]);

  if (!c) return <Card><p className="text-sm text-slate-500">Cargando caso…</p></Card>;

  const routed = (c.areaRouting ?? []).map((r) => ({ r, area: areas.find((a) => a.id === r.areaId) }));
  const flags = c.securityFlags ?? [];
  const attachments = c.attachmentKeys ?? [];
  const secondReview = c.status === "OBJECTED" && !c.secondReviewCompleted;
  const editable = c.status === "READY_FOR_REVIEW" || secondReview;

  async function saveDraft() {
    setBusy("save");
    try {
      await api.saveDraft(id, draft);
      setDirty(false);
      setMsg({ ok: true, t: "Borrador guardado correctamente." });
    } catch (e) {
      setMsg({ ok: false, t: errorText(e) });
    } finally {
      setBusy(null);
    }
  }

  async function approve() {
    setBusy("approve");
    try {
      if (secondReview) {
        const r = await api.secondReview(id, draft);
        setC(r.case);
        setDirty(false);
        setConfirm(false);
        setMsg({ ok: true, t: "Respuesta complementaria emitida y caso cerrado. Los correos se están enviando." });
        onChanged();
        return;
      }
      const r = await api.approve(id, draft);
      setC(r.case);
      setNotification(r.notification);
      setDirty(false);
      setConfirm(false);
      const n = r.notification;
      const errs = n.errors ?? [];
      const windowNote = "El peticionario tiene 5 días hábiles para confirmar su conformidad o presentar una objeción.";
      setMsg({
        ok: n.status === "SENT" || n.status === "QUEUED",
        t: n.status === "QUEUED"
          ? `Aprobada. Los correos de respuesta se están enviando. ${windowNote}`
          : errs.length
            ? `Enviada con advertencias de entrega: ${errs.join("; ")}`
            : `Respuesta enviada (${(n.emails ?? []).length} ${(n.emails ?? []).length === 1 ? "correo" : "correos"}). ${windowNote}`,
      });
      onChanged();
      if (isAdmin) refreshMe();
    } catch (e) {
      setMsg({ ok: false, t: errorText(e) });
      setConfirm(false);
    } finally {
      setBusy(null);
    }
  }

  return (
    <div className="min-w-0 space-y-4">
      <Card>
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div>
            <div className="flex flex-wrap items-center gap-2">
              <span className="font-mono text-sm text-slate-500">{c.radicadoNumber}</span>
              <StatusBadge status={c.status} />
              <LegalBadge type={c.legalType} />
            </div>
            <h1 className="mt-1 text-lg font-semibold text-slate-900">{c.subject}</h1>
            <p className="text-sm text-slate-500">
              {c.isAnonymous ? (
                <span title="Ley 1755/2015, art. 15: el peticionario consulta el caso en el portal público">
                  🕶 {c.remitterNameMasked && c.remitterNameMasked !== "Anónimo" ? `${c.remitterNameMasked} · sin correo` : "Petición anónima"}
                </span>
              ) : (
                <span title="Los datos personales están cifrados y enmascarados">🔒 {c.remitterNameMasked} &lt;{c.remitterEmailMasked}&gt;</span>
              )}{" "}
              {c.customerRef && <>· cliente <span className="font-mono">{c.customerRef}</span></>} · radicada el {fmtDateTime(c.createdAt)}
            </p>
          </div>
          {!c.status.startsWith("REJECTED") && <SlaBadge deadline={c.slaDeadline} remaining={c.businessDaysRemaining} closed={isFinal(c.status)} paused={c.status === "AWAITING_INFO"} answered={answered(c.status)} />}
        </div>
        {c.isAnonymous && c.lookupPin && (
          <div className="mt-3 rounded-lg border border-violet-200 bg-violet-50 px-3 py-2 text-sm text-violet-900">
            <b>Sin correo registrado (radicación anónima).</b> El peticionario consulta este caso en el portal público con el radicado{" "}
            <span className="font-mono">{c.radicadoNumber}</span> y el PIN <span className="font-mono font-semibold tracking-widest">{c.lookupPin}</span>.
            {" "}Las respuestas se publican en ese portal en lugar de enviarse por correo.
          </div>
        )}
        {c.expiresAt && (
          <p className="mt-3 text-xs text-slate-500" title="Minimización de datos (Ley 1581 de 2012): los casos cerrados se eliminan automáticamente">
            🗑 Política de retención: este caso cerrado se eliminará automáticamente el {fmtDate(c.expiresAt)}. Los adjuntos originales se depuran a los 30 días de su carga.
          </p>
        )}
        <div className="mt-4 grid gap-4 md:grid-cols-2">
          <div>
            <p className="mb-1.5 text-[11px] font-semibold uppercase tracking-wide text-slate-500">Enrutamiento ponderado por áreas</p>
            <RoutingPills routing={c.areaRouting} />
          </div>
          <div>
            <p className="mb-1.5 text-[11px] font-semibold uppercase tracking-wide text-slate-500">Seguridad</p>
            <SecurityStatusBadge flags={flags} />
          </div>
        </div>
        {c.aiSummary && (
          <div className="mt-4 rounded-lg bg-slate-50 p-3 text-sm text-slate-700">
            <span className="mr-1 font-semibold">Resumen IA:</span>{c.aiSummary}
          </div>
        )}
        <details className="mt-3">
          <summary className="cursor-pointer text-xs font-medium text-slate-500">Mensaje original{attachments.length ? ` · ${attachments.length} ${attachments.length === 1 ? "adjunto" : "adjuntos"}` : ""}</summary>
          <p className="mt-2 whitespace-pre-wrap rounded-lg border border-dashed border-slate-300 p-3 text-sm text-slate-700">{c.rawBody}</p>
          {attachments.map((k) => <p key={k} className="mt-1 font-mono text-[11px] text-slate-500">📎 {k}</p>)}
        </details>
      </Card>

      <Card title="Trazabilidad de ejecución MCP">
        {c.status === "ANALYZING" || c.status === "RECEIVED" ? (
          <p className="animate-pulse text-sm text-amber-700">El agente de IA está consultando las herramientas MCP…</p>
        ) : (
          <McpTimeline traces={traces} />
        )}
      </Card>

      {c.status === "REJECTED_IRRELEVANT" && (
        <Card title="Descartada automáticamente">
          <p className="text-sm text-slate-600">
            Esta radicación no corresponde a una petición, queja, reclamo o recurso (por ejemplo, un meme, publicidad, un escaneo en blanco o spam),
            por lo que no ingresó a las bandejas de especialistas. No se ejecutó investigación ni se enviará respuesta. El crédito se retuvo
            como protección antispam y quedó registrado en el libro contable como <code>IRRELEVANT_DOCUMENT</code>.
          </p>
        </Card>
      )}

      {(RESPONSE_ISSUED.includes(c.status) && c.status !== "CLOSED") && (
        <ConformityPanel c={c} onCase={(nc) => { setC(nc); onChanged(); }} />
      )}

      {!c.status.startsWith("REJECTED") && c.status !== "RECEIVED" && c.status !== "ANALYZING" && (
        <PetitionerPanel c={c} onCase={(nc) => { setC(nc); onChanged(); }} />
      )}

      {!c.status.startsWith("REJECTED") && c.status !== "WITHDRAWN" && (
        <Card title={secondReview ? "Respuesta complementaria (2.ª revisión · editable)"
            : c.status === "AWAITING_INFO" ? "Borrador de respuesta (en pausa mientras responde el peticionario)"
            : c.status === "READY_FOR_REVIEW" ? "Borrador de respuesta (editable)"
            : c.closureReason === "SECOND_REVIEW" ? "Respuesta complementaria enviada (definitiva)" : "Respuesta oficial enviada"}
          actions={(c.proposedAt || c.closedAt) && c.closedByLabel && (
            <span className="text-xs text-slate-500">
              {c.closureReason === "SECOND_REVIEW" ? `Emitida el ${fmtDateTime(c.closedAt!)}` : `Aprobada el ${fmtDateTime(c.proposedAt ?? c.closedAt!)}`} por {c.closedByLabel}
            </span>
          )}>
          <textarea value={draft} readOnly={!editable} onChange={(e) => { setDraft(e.target.value); setDirty(true); }}
            className={cx("h-80 w-full rounded-lg border border-slate-300 p-3 font-mono text-[13px] leading-relaxed outline-none focus:border-indigo-500", !editable && "bg-slate-50")} />
          {editable && (
            <p className="mt-2 text-xs text-slate-500">
              <code className="rounded bg-slate-100 px-1">[[REMITENTE]]</code> se reemplaza por el nombre del peticionario únicamente al despachar el correo. Nombres y correos permanecen cifrados hasta ese momento.
            </p>
          )}
          {editable && (
            <div className="mt-3 flex flex-wrap items-center gap-2">
              <button onClick={saveDraft} disabled={!!busy || !dirty} className="rounded-md border border-slate-300 px-3 py-2 text-sm hover:bg-slate-50 disabled:opacity-50">
                {busy === "save" ? "Guardando…" : "Guardar borrador"}
              </button>
              <button onClick={() => setConfirm(true)} disabled={!!busy || draft.trim().length < (secondReview ? 40 : 20)}
                className="rounded-md bg-emerald-600 px-4 py-2 text-sm font-semibold text-white hover:bg-emerald-700 disabled:opacity-50">
                {secondReview ? "✓ Emitir respuesta complementaria y cerrar" : "✓ Aprobar y enviar respuesta"}
              </button>
              <span className="text-xs text-slate-500">Solo una persona puede aprobar y enviar — nunca la IA.</span>
            </div>
          )}
          {msg && <p className={cx("mt-3 rounded-md px-3 py-2 text-sm", msg.ok ? "bg-emerald-50 text-emerald-800" : "bg-rose-50 text-rose-700")}>{msg.t}</p>}
          {c.auditReportKey && <p className="mt-2 font-mono text-[11px] text-slate-500">Reporte de auditoría archivado: {c.auditReportKey}</p>}
        </Card>
      )}

      {notification && (notification.emails ?? []).length > 0 && (
        <Card title="Correos despachados">
          <ul className="space-y-2 text-sm">
            {(notification.emails ?? []).map((e) => (
              <li key={e.messageId} className="rounded-lg border border-slate-200 p-3">
                <p className="text-xs font-semibold text-slate-500">{e.kind === "REMITTER_RESPONSE" ? "Al peticionario (respuesta oficial)" : "A las áreas responsables (copia de auditoría)"}</p>
                <p className="mt-1 font-medium">{e.subject}</p>
                <p className="text-xs text-slate-500">→ {e.toMasked.join(", ")}</p>
              </li>
            ))}
          </ul>
        </Card>
      )}

      <Modal open={confirm} onClose={() => setConfirm(false)} title={secondReview ? "¿Emitir respuesta complementaria y cerrar?" : "¿Aprobar y enviar esta respuesta?"}>
        {secondReview ? (
          <p className="text-sm text-slate-600">
            Esta acción completa la segunda revisión del radicado <b>{c.radicadoNumber}</b>: se envía la respuesta complementaria motivada y el caso
            queda cerrado de forma definitiva. Esta acción no se puede deshacer.
          </p>
        ) : (
          <p className="text-sm text-slate-600">
            Se enviará la respuesta oficial para <b>{c.radicadoNumber}</b> y se detendrá el reloj del término legal. El caso permanecerá abierto durante
            {" "}<b>5 días hábiles</b> para que el peticionario confirme o presente una objeción; se cerrará al confirmar o al vencerse el plazo sin
            objeciones. Una objeción lo reabrirá para segunda revisión.
          </p>
        )}
        <ul className="mt-3 space-y-1 text-sm">
          <li>📨 Peticionario: {c.isAnonymous ? <b>sin correo — publicada en el portal de consulta (radicado + PIN)</b> : <b>{c.remitterEmailMasked}</b>}</li>
          {routed.map(({ r, area }) => <li key={r.areaId}>🗂 {r.area}{area ? <>: <b>{area.specialistEmailMasked}</b></> : " (correo del área)"}</li>)}
        </ul>
        <div className="mt-5 flex justify-end gap-2">
          <button onClick={() => setConfirm(false)} className="rounded-md border border-slate-300 px-3 py-2 text-sm">Cancelar</button>
          <button onClick={approve} disabled={busy === "approve"} className="rounded-md bg-emerald-600 px-4 py-2 text-sm font-semibold text-white disabled:opacity-60">
            {busy === "approve" ? "Enviando…" : secondReview ? "Emitir y cerrar" : "Aprobar y enviar"}
          </button>
        </div>
      </Modal>
    </div>
  );
}

const noticeLabel: Record<CaseNotice["kind"], string> = {
  RECEIPT: "Constancia de radicación",
  CLARIFICATION: "Solicitud de aclaración / complementación (art. 17)",
  WITHDRAWN: "Notificación de cierre por desistimiento tácito",
  OBJECTION_ALERT: "Alerta de objeción al área responsable",
};

/** Una fila por tipo de notificación: último resultado, número de intentos y opción de reenvío. */
function NoticeLine({ n, attempts, onResend, busy }: { n: CaseNotice; attempts: number; onResend?: () => void; busy?: boolean }) {
  const tone = n.status === "SENT" ? "text-emerald-700" : n.status === "FAILED" ? "text-rose-700" : "text-amber-700";
  const label = n.status === "SENT" ? "Enviado por correo" : n.status === "FAILED" ? "Falló el envío"
    : n.kind === "OBJECTION_ALERT" ? "No enviado (sin correo de alertas configurado en el área)" : "No enviado (sin correo del peticionario · ver portal de consulta)";
  return (
    <li className="text-sm">
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <span className="text-slate-700">{noticeLabel[n.kind] ?? n.kind}</span>
        <span className={cx("text-xs", tone)}>
          {label} · {fmtDateTime(n.at)}{attempts > 1 ? ` · ${attempts} intentos` : ""}
          {onResend && (
            <button onClick={onResend} disabled={busy} className="ml-2 font-semibold text-indigo-700 underline disabled:opacity-50">
              {busy ? "Enviando…" : "Reenviar"}
            </button>
          )}
        </span>
      </div>
      {n.status === "FAILED" && n.detail && <p className="mt-0.5 text-xs text-rose-700">{n.detail}</p>}
    </li>
  );
}

/** Comunicaciones con el peticionario y flujo de aclaración (Ley 1755, art. 17). */
function PetitionerPanel({ c, onCase }: { c: PqrCase; onCase: (c: PqrCase) => void }) {
  const [asking, setAsking] = useState(false);
  const [message, setMessage] = useState("Para poder dar respuesta a su solicitud necesitamos que nos indique: ");
  const [info, setInfo] = useState("");
  const [busy, setBusy] = useState<string | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [confirmWithdraw, setConfirmWithdraw] = useState(false);
  const notices = c.notices ?? [];
  const kinds = [...new Set(notices.map((n) => n.kind))];
  const rounds = c.clarifications ?? [];
  const open = c.status === "AWAITING_INFO" ? rounds[rounds.length - 1] : undefined;
  const [now] = useState(() => Date.now());
  const respondByPassed = !!open && new Date(open.respondBy).getTime() < now;
  const windowOpen = !!c.clarificationOpenUntil && new Date(c.clarificationOpenUntil).getTime() >= now;
  const issuedAt = c.closureReason === "SECOND_REVIEW" ? c.closedAt : c.proposedAt ?? c.closedAt;

  async function act(kind: string, fn: () => Promise<{ case: PqrCase }>) {
    setBusy(kind);
    setErr(null);
    try {
      const r = await fn();
      onCase(r.case);
      setAsking(false);
      setConfirmWithdraw(false);
      setInfo("");
    } catch (e) {
      setErr(errorText(e));
    } finally {
      setBusy(null);
    }
  }

  return (
    <Card title="Comunicaciones con el peticionario">
      {kinds.length > 0 || RESPONSE_ISSUED.includes(c.status) ? (
        <ul className="space-y-2">
          {kinds.map((k) => {
            const all = notices.filter((n) => n.kind === k);
            const last = all[all.length - 1];
            const delivered = all.some((n) => n.status === "SENT");
            return <NoticeLine key={k} n={delivered ? all.filter((n) => n.status === "SENT").pop()! : last} attempts={all.length}
              busy={busy === "resend-" + k} onResend={!delivered && last.status === "FAILED" ? () => act("resend-" + k, () => api.resendNotice(c.id, k)) : undefined} />;
          })}
          {RESPONSE_ISSUED.includes(c.status) && c.notificationStatus && (
            <li className="text-sm">
              <div className="flex flex-wrap items-baseline justify-between gap-2">
                <span className="text-slate-700">{c.isAnonymous ? "Copias a las áreas (respuesta publicada en el portal de consulta)" : "Respuesta oficial y copias a las áreas"}</span>
                <span className={cx("text-xs", c.notificationStatus === "SENT" ? "text-emerald-700" : c.notificationStatus === "FAILED" ? "text-rose-700" : "text-amber-700")}>
                  {c.notificationStatus === "SENT" ? "Enviado por correo" : c.notificationStatus === "FAILED" ? "Falló el envío" : c.notificationStatus === "PARTIAL" ? "Entrega parcial" : "Enviando…"}
                  {(c.notificationStatus === "FAILED" || (c.notificationStatus === "QUEUED" && !!issuedAt && now - new Date(issuedAt).getTime() > 120_000)) && (
                    <button onClick={() => act("resend-close", () => api.resendCloseEmails(c.id))} disabled={busy === "resend-close"}
                      className="ml-2 font-semibold text-indigo-700 underline disabled:opacity-50">{busy === "resend-close" ? "Enviando…" : "Reenviar"}</button>
                  )}
                </span>
              </div>
            </li>
          )}
        </ul>
      ) : (
        <p className="text-sm text-slate-500">Aún no se han enviado correos al peticionario.</p>
      )}

      {open && (
        <div className="mt-4 rounded-lg border border-amber-200 bg-amber-50 p-3 text-sm">
          <p className="font-semibold text-amber-900">En espera del peticionario · término legal suspendido</p>
          <p className="mt-1 whitespace-pre-wrap text-amber-900">“{open.message}”</p>
          <p className="mt-1 text-xs text-amber-800">
            Solicitada el {fmtDateTime(open.requestedAt)} por {open.requestedBy} · el peticionario tiene plazo hasta el <b>{fmtDate(open.respondBy)}</b> ·
            {" "}al recibir la información quedarán {open.pausedDaysLeft} días hábiles.
          </p>
          <label className="mt-3 block text-xs font-medium text-amber-900">
            Información aportada por el peticionario (pégala aquí para incorporarla al expediente)
            <textarea value={info} onChange={(e) => setInfo(e.target.value)} rows={4}
              className="mt-1 w-full rounded-md border border-amber-300 bg-white p-2 text-sm text-slate-800 outline-none focus:border-indigo-500" />
          </label>
          <div className="mt-2 flex flex-wrap items-center gap-2">
            <button onClick={() => act("received", () => api.clarificationReceived(c.id, info))} disabled={!!busy || info.trim().length < 5}
              className="rounded-md bg-slate-900 px-3 py-2 text-sm font-semibold text-white hover:bg-slate-800 disabled:opacity-50">
              {busy === "received" ? "Guardando…" : "Registrar información y reanudar término"}
            </button>
            {respondByPassed ? (
              <button onClick={() => setConfirmWithdraw(true)} disabled={!!busy}
                className="rounded-md border border-rose-300 px-3 py-2 text-sm font-medium text-rose-700 hover:bg-rose-50 disabled:opacity-50">
                Cerrar por desistimiento tácito
              </button>
            ) : (
              <span className="text-xs text-amber-800">Podrá cerrarse por desistimiento tácito después del {fmtDate(open.respondBy)} si no llega respuesta.</span>
            )}
          </div>
        </div>
      )}

      {c.status === "READY_FOR_REVIEW" && (
        windowOpen ? (
          !asking ? (
            <div className="mt-4 flex flex-wrap items-center gap-3">
              <button onClick={() => setAsking(true)} className="rounded-md border border-slate-300 px-3 py-2 text-sm font-medium hover:bg-slate-50">
                Solicitar aclaración al peticionario
              </button>
              <span className="text-xs text-slate-500">
                Suspende el término legal (Ley 1755, art. 17). Disponible hasta el {fmtDate(c.clarificationOpenUntil!)} (10 días hábiles desde la radicación).
              </span>
            </div>
          ) : (
            <div className="mt-4 rounded-lg border border-slate-200 p-3">
              <label className="block text-xs font-medium text-slate-700">
                ¿Qué información debe completar el peticionario? Este texto se le enviará por correo con su radicado y un plazo de un mes.
                <textarea value={message} onChange={(e) => setMessage(e.target.value)} rows={4}
                  className="mt-1 w-full rounded-md border border-slate-300 p-2 text-sm outline-none focus:border-indigo-500" />
              </label>
              <div className="mt-2 flex gap-2">
                <button onClick={() => act("ask", () => api.requestClarification(c.id, message))} disabled={!!busy || message.trim().length < 20}
                  className="rounded-md bg-indigo-600 px-3 py-2 text-sm font-semibold text-white hover:bg-indigo-700 disabled:opacity-50">
                  {busy === "ask" ? "Enviando…" : "Enviar requerimiento y pausar término"}
                </button>
                <button onClick={() => setAsking(false)} className="rounded-md border border-slate-300 px-3 py-2 text-sm">Cancelar</button>
              </div>
            </div>
          )
        ) : (
          <p className="mt-4 text-xs text-slate-500">
            Ya venció el plazo de 10 días hábiles para requerir al peticionario (Ley 1755, art. 17). Responde con la información disponible;
            aún puedes contactarlo, pero el término legal no se suspende.
          </p>
        )
      )}

      {rounds.filter((r) => r.receivedAt).length > 0 && (
        <details className="mt-3">
          <summary className="cursor-pointer text-xs font-medium text-slate-500">Historial de aclaraciones</summary>
          <ul className="mt-2 space-y-2 text-xs text-slate-600">
            {rounds.filter((r) => r.receivedAt).map((r, i) => (
              <li key={i}>Solicitada el {fmtDateTime(r.requestedAt)} por {r.requestedBy}: “{r.message}” · respondida el {fmtDateTime(r.receivedAt!)} (registrada por {r.receivedBy})</li>
            ))}
          </ul>
        </details>
      )}

      {err && <div className="mt-3"><Alert>{err}</Alert></div>}

      <Modal open={confirmWithdraw} onClose={() => setConfirmWithdraw(false)} title="¿Cerrar por desistimiento tácito?">
        <p className="text-sm text-slate-600">
          El peticionario no completó la solicitud dentro del plazo de un mes. Esta acción cierra el radicado <b>{c.radicadoNumber}</b> por
          desistimiento tácito (Ley 1755, art. 17) y le envía notificación por correo. Podrá radicar nuevamente en cualquier momento. Esta acción no se puede deshacer.
        </p>
        <div className="mt-5 flex justify-end gap-2">
          <button onClick={() => setConfirmWithdraw(false)} className="rounded-md border border-slate-300 px-3 py-2 text-sm">Cancelar</button>
          <button onClick={() => act("withdraw", () => api.withdraw(c.id))} disabled={busy === "withdraw"}
            className="rounded-md bg-rose-600 px-4 py-2 text-sm font-semibold text-white disabled:opacity-60">
            {busy === "withdraw" ? "Cerrando…" : "Cerrar por desistimiento"}
          </button>
        </div>
      </Modal>
    </Card>
  );
}

const closureText: Record<string, string> = {
  CITIZEN_CONFIRMED: "El peticionario confirmó su conformidad con la respuesta.",
  WINDOW_EXPIRED: "La ventana de conformidad de 5 días hábiles venció sin objeciones.",
  SECOND_REVIEW: "Cerrada mediante la respuesta complementaria motivada de segunda revisión.",
};

/** Ventana de conformidad, objeciones e historial de segunda revisión. */
function ConformityPanel({ c, onCase }: { c: PqrCase; onCase: (c: PqrCase) => void }) {
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const [now] = useState(() => Date.now());
  const expired = !!c.conformityDeadline && new Date(c.conformityDeadline).getTime() < now;
  const review = c.objectionReview;
  const points = review?.unresolvedPoints ?? [];
  const prior = c.priorResponses ?? [];

  async function finalize() {
    setBusy(true);
    setErr(null);
    try {
      onCase((await api.finalize(c.id)).case);
    } catch (e) {
      setErr(errorText(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Card title="Conformidad del peticionario">
      {c.status === "PROPOSED_RESOLUTION" && (
        <div className="rounded-lg border border-sky-200 bg-sky-50 p-3 text-sm text-sky-900">
          <p className="font-semibold">En ventana de conformidad · reloj legal detenido</p>
          <p className="mt-1">
            {c.isAnonymous ? "El peticionario puede responder desde el portal de consulta pública" : "El correo de respuesta incluye dos enlaces: confirmar y cerrar, u objetar"} hasta el{" "}
            <b>{c.conformityDeadline ? fmtDateTime(c.conformityDeadline) : "—"}</b>. Si no responde, el caso se cerrará automáticamente por término vencido.
          </p>
          {expired && (
            <button onClick={finalize} disabled={busy} className="mt-2 rounded-md bg-slate-900 px-3 py-1.5 text-xs font-semibold text-white disabled:opacity-50">
              {busy ? "Cerrando…" : "Cerrar ahora (término vencido)"}
            </button>
          )}
        </div>
      )}

      {(c.status === "OBJECTED" || c.reopenCount > 0) && c.objectionReason && (
        <div className={cx("rounded-lg border p-3 text-sm", c.status === "OBJECTED" ? "border-orange-200 bg-orange-50 text-orange-950" : "mt-3 border-slate-200 bg-slate-50 text-slate-800")}>
          <p className="font-semibold">
            {c.status === "OBJECTED" ? "El peticionario objetó la respuesta — el cierre está bloqueado hasta emitir segunda revisión" : "Objeción atendida mediante segunda revisión"}
          </p>
          <p className="mt-1 text-xs opacity-80">Recibida el {c.objectedAt ? fmtDateTime(c.objectedAt) : "—"} · objeción n.º {c.reopenCount}</p>
          <p className="mt-2 whitespace-pre-wrap">“{c.objectionReason}”</p>
          {c.status === "OBJECTED" && !review && <p className="mt-2 animate-pulse text-xs">Comparando la objeción con la respuesta enviada anteriormente…</p>}
          {review && (
            <div className="mt-3 rounded-md bg-white/70 p-2.5">
              <p className="text-xs font-semibold uppercase tracking-wide opacity-70">Puntos no resueltos por la respuesta anterior</p>
              {points.length ? (
                <ol className="mt-1 list-decimal space-y-1 pl-5">{points.map((p, i) => <li key={i}>{p}</li>)}</ol>
              ) : (
                <p className="mt-1 text-xs">No se detectaron puntos nuevos.</p>
              )}
              <p className="mt-2 text-xs opacity-80">{review.summary} <span className="font-mono">({review.source})</span></p>
            </div>
          )}
          {c.status === "OBJECTED" && (
            <p className="mt-2 text-xs">Responde de fondo cada punto en el borrador complementario de abajo. Al emitirlo se completa la segunda revisión y se cierra el caso.</p>
          )}
        </div>
      )}

      {c.closureReason && <p className="mt-3 text-sm text-emerald-800">✓ {closureText[c.closureReason]} {c.closedAt && <span className="text-xs text-slate-500">({fmtDateTime(c.closedAt)})</span>}</p>}

      {prior.length > 0 && (
        <details className="mt-3">
          <summary className="cursor-pointer text-xs font-medium text-slate-500">Respuesta anterior ({prior.length})</summary>
          {prior.map((r, i) => (
            <div key={i} className="mt-2">
              <p className="text-xs text-slate-500">Enviada el {fmtDateTime(r.issuedAt)} por {r.issuedBy}</p>
              <p className="mt-1 whitespace-pre-wrap rounded-lg border border-dashed border-slate-300 p-3 font-mono text-[12px] text-slate-700">{r.text}</p>
            </div>
          ))}
        </details>
      )}
      {err && <div className="mt-3"><Alert>{err}</Alert></div>}
    </Card>
  );
}

/** Se muestra una única vez después de crear el espacio de trabajo. */
function WelcomeBanner({ company }: { company?: string }) {
  const [kind, setKind] = useState<string | null>(null);
  useEffect(() => {
    const k = window.sessionStorage.getItem("pqr.welcome");
    if (k) {
      window.sessionStorage.removeItem("pqr.welcome");
      setKind(k); // eslint-disable-line react-hooks/set-state-in-effect
    }
  }, []);
  if (!kind) return null;
  const trial = kind === "trial";
  return (
    <div role="status" className={cx("flex items-start justify-between gap-3 rounded-xl border px-4 py-3 text-sm",
      trial ? "border-emerald-200 bg-emerald-50 text-emerald-900" : "border-amber-200 bg-amber-50 text-amber-900")}>
      <div>
        <p className="font-semibold">Tu espacio de trabajo{company ? ` ${company}` : ""} fue creado con éxito.</p>
        {trial ? (
          <p className="mt-0.5">Tienes 5 créditos PQR gratuitos. Siguiente paso: crea una API Key en <Link href="/settings" className="underline">Configuración</Link> o envía una PQR de prueba desde la <Link href="/playground" className="underline">Consola de pruebas</Link>.</p>
        ) : (
          <p className="mt-0.5">
            No se agregaron créditos de prueba gratuita porque este NIT o correo ya los utilizó en un espacio anterior (una prueba por empresa).
            Puedes recargar créditos en <Link href="/billing" className="underline">Facturación</Link>.
          </p>
        )}
      </div>
      <button onClick={() => setKind(null)} aria-label="Cerrar" className="text-lg leading-none opacity-60 hover:opacity-100">×</button>
    </div>
  );
}
