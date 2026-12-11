import type { AreaWeight, CaseStatus, LegalType } from "@/lib/types";
import { cx, fmtDate } from "@/lib/format";

const statusStyles: Record<CaseStatus, string> = {
  RECEIVED: "bg-slate-100 text-slate-700 ring-slate-300",
  ANALYZING: "bg-amber-50 text-amber-800 ring-amber-300 animate-pulse",
  READY_FOR_REVIEW: "bg-indigo-50 text-indigo-700 ring-indigo-300",
  AWAITING_INFO: "bg-amber-50 text-amber-800 ring-amber-300",
  PROPOSED_RESOLUTION: "bg-sky-50 text-sky-800 ring-sky-300",
  OBJECTED: "bg-orange-50 text-orange-800 ring-orange-300",
  CLOSED_CONFIRMED: "bg-emerald-50 text-emerald-700 ring-emerald-300",
  CLOSED_EXPIRED: "bg-emerald-50 text-emerald-700 ring-emerald-300",
  WITHDRAWN: "bg-zinc-100 text-zinc-600 ring-zinc-300",
  CLOSED: "bg-emerald-50 text-emerald-700 ring-emerald-300",
  REJECTED_SECURITY: "bg-rose-50 text-rose-700 ring-rose-300",
  REJECTED_IRRELEVANT: "bg-zinc-100 text-zinc-600 ring-zinc-300",
};

const statusLabel: Record<CaseStatus, string> = {
  RECEIVED: "Radicada",
  ANALYZING: "En análisis IA",
  READY_FOR_REVIEW: "Lista para revisión",
  AWAITING_INFO: "Requiere aclaración",
  PROPOSED_RESOLUTION: "En ventana de conformidad",
  OBJECTED: "Objetada (2.ª revisión)",
  CLOSED_CONFIRMED: "Cerrada (conforme)",
  CLOSED_EXPIRED: "Cerrada (término vencido)",
  WITHDRAWN: "Cerrada (desistimiento)",
  CLOSED: "Cerrada (conforme)",
  REJECTED_SECURITY: "Rechazada (seguridad)",
  REJECTED_IRRELEVANT: "Descartada (no es PQR)",
};

const statusExtraLabels: Record<string, string> = {
  NEEDS_CLARIFICATION: "Requiere aclaración",
};

export function StatusBadge({ status }: { status: CaseStatus }) {
  const style = statusStyles[status] ?? "bg-amber-50 text-amber-800 ring-amber-300";
  const label = statusLabel[status] ?? statusExtraLabels[status] ?? status;
  return (
    <span className={cx("inline-flex items-center rounded-full px-2 py-0.5 text-xs font-medium ring-1 ring-inset", style)}>
      {label}
    </span>
  );
}

const legalStyles: Record<LegalType, string> = {
  PETICION: "bg-sky-100 text-sky-800",
  PETICION_DOCUMENTOS: "bg-cyan-100 text-cyan-800",
  CONSULTA: "bg-teal-100 text-teal-800",
  QUEJA: "bg-orange-100 text-orange-800",
  RECLAMO: "bg-violet-100 text-violet-800",
  RECURSO: "bg-fuchsia-100 text-fuchsia-800",
};

const legalLabel: Record<LegalType, string> = {
  PETICION: "PETICIÓN",
  PETICION_DOCUMENTOS: "DOCUMENTOS (10 d)",
  CONSULTA: "CONSULTA (30 d)",
  QUEJA: "QUEJA",
  RECLAMO: "RECLAMO",
  RECURSO: "RECURSO",
};

export function LegalBadge({ type }: { type?: LegalType }) {
  if (!type) return null;
  return (
    <span className={cx("rounded px-1.5 py-0.5 text-[11px] font-semibold tracking-wide", legalStyles[type] ?? "bg-slate-100 text-slate-800")}>
      {legalLabel[type] ?? type}
    </span>
  );
}

/** Conteo de días hábiles en Colombia hasta el vencimiento legal (Ley 1755/2015). */
export function SlaBadge({ deadline, remaining, closed, paused, answered }: { deadline?: string; remaining: number; closed?: boolean; paused?: boolean; answered?: boolean }) {
  if (!deadline) return <span className="text-xs text-slate-400">SLA pendiente</span>;
  if (answered && !closed) {
    return (
      <span title="La respuesta ya fue emitida; el término legal se detuvo" className="inline-flex items-center gap-1 rounded-md bg-slate-100 px-2 py-0.5 text-xs font-medium text-slate-700">
        <span aria-hidden>✓</span>
        Respondida {remaining >= 0 ? `con ${remaining} días hábiles de margen` : `con ${-remaining} días hábiles de retraso`} · vencía {fmtDate(deadline)}
      </span>
    );
  }
  if (paused && !closed) {
    return (
      <span title="Término legal suspendido mientras el peticionario completa la solicitud (Ley 1755, art. 17)" className="inline-flex items-center gap-1 rounded-md bg-slate-100 px-2 py-0.5 text-xs font-medium text-slate-700">
        <span aria-hidden>⏸</span>
        En pausa · {remaining} días hábiles restantes al reanudar
      </span>
    );
  }
  const tone = closed
    ? "bg-slate-100 text-slate-600"
    : remaining < 0
      ? "bg-rose-600 text-white"
      : remaining <= 3
        ? "bg-rose-100 text-rose-800"
        : remaining <= 7
          ? "bg-amber-100 text-amber-800"
          : "bg-emerald-100 text-emerald-800";
  const label = closed
    ? `Cerrada · vencimiento ${fmtDate(deadline)}`
    : remaining < 0
      ? `Vencida (${-remaining} días hábiles)`
      : `Días hábiles restantes: ${remaining} · vence ${fmtDate(deadline)}`;
  return (
    <span title="Días hábiles en Colombia (excluye fines de semana y festivos nacionales)" className={cx("inline-flex items-center gap-1 rounded-md px-2 py-0.5 text-xs font-medium", tone)}>
      <span aria-hidden>⏱</span>
      {label}
    </span>
  );
}

const pillColors = ["bg-indigo-500", "bg-teal-500", "bg-amber-500", "bg-rose-500"];

/** Pastillas ponderadas de enrutamiento multiárea y barra apilada. */
export function RoutingPills({ routing }: { routing: AreaWeight[] | null }) {
  if (!routing?.length) return <span className="text-xs text-slate-400">Sin enrutar aún</span>;
  return (
    <div className="space-y-1.5">
      <div className="flex h-1.5 w-full overflow-hidden rounded-full bg-slate-100">
        {routing.map((r, i) => (
          <div key={r.areaId} className={pillColors[i % pillColors.length]} style={{ width: `${r.weight}%` }} />
        ))}
      </div>
      <div className="flex flex-wrap gap-1.5">
        {routing.map((r, i) => (
          <span key={r.areaId} className="inline-flex items-center gap-1.5 rounded-full border border-slate-200 bg-white px-2 py-0.5 text-xs text-slate-700">
            <span className={cx("h-2 w-2 rounded-full", pillColors[i % pillColors.length])} />
            {r.area} <b className="font-semibold">{r.weight}%</b>
          </span>
        ))}
      </div>
    </div>
  );
}

export function SecurityStatusBadge({ flags }: { flags: string[] }) {
  if (!flags?.length)
    return <span className="inline-flex items-center gap-1 rounded-md bg-emerald-50 px-2 py-0.5 text-xs text-emerald-700">🛡 Controles de seguridad aprobados</span>;
  return (
    <div className="flex flex-wrap gap-1">
      {flags.map((f) => (
        <span key={f} className="rounded-md bg-rose-50 px-2 py-0.5 font-mono text-[11px] text-rose-700 ring-1 ring-rose-200">⚠ {f}</span>
      ))}
    </div>
  );
}
