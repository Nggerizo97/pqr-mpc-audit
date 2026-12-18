"use client";

import { useCallback, useEffect, useMemo, useState } from "react";
import { AppShell, Card, useMe } from "@/components/AppShell";
import { Alert, inputCls, Skeleton, Spinner } from "@/components/ui";
import { api, errorText } from "@/lib/api";
import type { KpiDepartment, KpiMetric, KpiProcedureRow, KpiStats, KpiTrackRow, KpiView, KpiWindow } from "@/lib/types";
import { cx, formatLocale } from "@/lib/format";
import { useI18n } from "@/components/LanguageProvider";
import { legalTypeLabel, type Dict } from "@/lib/i18n";

export default function AnalyticsPage() {
  return (
    <AppShell>
      <Analytics />
    </AppShell>
  );
}

const WINDOWS: KpiWindow[] = ["30d", "90d", "all"];
const ALL_KPIS: KpiMetric[] = ["deadline_compliance", "resolution_time", "pending_backlog", "objection_rate", "reopened_cases", "pii_redaction_events"];

const pct = (r: number) => new Intl.NumberFormat(formatLocale(), { style: "percent", maximumFractionDigits: 0 }).format(r);
const num = (n: number, digits = 1) => new Intl.NumberFormat(formatLocale(), { maximumFractionDigits: digits }).format(n);

function ago(iso: string, now: number): string {
  const secs = Math.round((new Date(iso).getTime() - now) / 1000);
  const rtf = new Intl.RelativeTimeFormat(formatLocale(), { numeric: "auto" });
  return Math.abs(secs) < 60 ? rtf.format(secs, "second") : rtf.format(Math.round(secs / 60), "minute");
}

/** Compliance colour: legal terms are a hard obligation, so anything under 90 % is a warning. */
const complianceTone = (r: number | null) =>
  r === null ? "text-slate-500" : r >= 0.9 ? "text-emerald-700" : r >= 0.75 ? "text-amber-700" : "text-rose-700";

function Analytics() {
  const { t } = useI18n();
  const A = t.analytics;
  const { me, isAdmin } = useMe();
  const [win, setWin] = useState<KpiWindow>("30d");
  const [view, setView] = useState<KpiView | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [now, setNow] = useState(() => Date.now());

  // State is only set from the promise callbacks, never synchronously in the effect.
  const load = useCallback(
    (w: KpiWindow, refresh = false) =>
      api.kpis(w, refresh).then(
        (v) => { setView(v); setError(null); setNow(Date.now()); },
        (e: unknown) => setError(errorText(e)),
      ),
    [],
  );
  useEffect(() => { void load(win); }, [win, load]);
  async function refresh() {
    setBusy(true);
    await load(win, true);
    setBusy(false);
  }
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), 30_000);
    return () => clearInterval(id);
  }, []);

  const canRefresh = !!view && now >= new Date(view.nextRefreshAt).getTime() && !busy;
  const dept = view?.scope === "department" ? view.departments[0] : undefined;

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="text-xl font-semibold text-slate-900">{A.title}</h1>
          <p className="text-sm text-slate-500">
            {isAdmin ? A.subOrg : A.subDept(dept?.name ?? me?.user.areaName ?? "—")}
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-3">
          <div role="group" aria-label={A.windowLabel} className="inline-flex rounded-lg border border-slate-200 bg-white p-0.5">
            {WINDOWS.map((w) => (
              <button key={w} type="button" aria-pressed={win === w} onClick={() => setWin(w)}
                className={cx("rounded-md px-3 py-1.5 text-xs font-medium", win === w ? "bg-indigo-600 text-white" : "text-slate-600 hover:bg-slate-100")}>
                {A.windows[w]}
              </button>
            ))}
          </div>
          {view && (
            <div className="flex items-center gap-2 text-xs text-slate-500" title={A.refreshHint}>
              <span>{A.updated(ago(view.generatedAt, now))}</span>
              <button type="button" disabled={!canRefresh} onClick={refresh}
                className="inline-flex items-center gap-1 rounded-md border border-slate-200 bg-white px-2.5 py-1 font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-40">
                {busy && <Spinner className="h-3 w-3" />}{busy ? A.refreshing : A.refresh}
              </button>
            </div>
          )}
        </div>
      </div>

      {error && <Alert>{error}</Alert>}
      {!view && !error && (
        <div className="space-y-3" aria-busy="true" aria-label={t.common.loading}>
          <div className="grid grid-cols-2 gap-3 lg:grid-cols-3">{[0, 1, 2, 3, 4, 5].map((k) => <Skeleton key={k} className="h-24 rounded-xl" />)}</div>
          <Skeleton className="h-64 rounded-xl" />
        </div>
      )}

      {view && view.scope === "department" && view.departments.length === 0 && <Alert tone="warning">{A.noArea}</Alert>}
      {view && view.org && <Overview t={t} s={view.org} />}
      {view && view.departments.length > 0 && <Departments t={t} view={view} />}
      {view && (view.procedures.length > 0 || view.departments.length > 0) && <Procedures t={t} view={view} />}
      {view && <Definitions t={t} packId={view.packId} />}
    </div>
  );
}

/** Objections: lower is better (0 % is good news, above 20 % deserves attention). */
const objectionTone = (r: number | null) =>
  r === null ? "text-slate-500" : r <= 0.1 ? "text-emerald-700" : r <= 0.2 ? "text-amber-700" : "text-rose-700";

function Rate({ t, r, n, d, tone = complianceTone }: { t: Dict; r: number | null; n: number; d: number; tone?: (r: number | null) => string }) {
  if (r === null) return <span className="text-slate-500" title={t.analytics.naTitle}>{t.analytics.na}</span>;
  return (
    <span className="whitespace-nowrap">
      <span className={cx("font-semibold", tone(r))}>{pct(r)}</span>
      <span className="ml-1 text-[11px] text-slate-500">{t.analytics.of(n, d)}</span>
    </span>
  );
}

function Tile({ label, value, sub, tone }: { label: string; value: React.ReactNode; sub?: React.ReactNode; tone?: string }) {
  return (
    <div className="rounded-xl border border-slate-200 bg-white p-4 shadow-sm">
      <div className="text-xs font-medium uppercase tracking-wide text-slate-500">{label}</div>
      <div className={cx("mt-1 text-2xl font-semibold text-slate-900", tone)}>{value}</div>
      {sub && <div className="mt-1 text-xs text-slate-500">{sub}</div>}
    </div>
  );
}

function Overview({ t, s }: { t: Dict; s: KpiStats }) {
  const A = t.analytics;
  const T = A.tiles;
  return (
    <section aria-labelledby="kpi-l1" className="space-y-2">
      <div>
        <h2 id="kpi-l1" className="text-sm font-semibold text-slate-800">{A.l1}</h2>
        <p className="text-xs text-slate-500">{A.l1Note}</p>
      </div>
      {s.total > 0 && s.total < SMALL_SAMPLE && (
        <p role="note" className="rounded-lg border border-amber-200 bg-amber-50 px-4 py-2 text-xs text-amber-800">{A.smallSample(s.total, SMALL_SAMPLE)}</p>
      )}
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
        <Tile label={T.total} value={s.total} sub={T.rejected(s.rejected)} />
        <Tile label={T.compliance} tone={complianceTone(s.complianceRate)}
          value={s.complianceRate === null ? <span title={A.naTitle}>{A.na}</span> : pct(s.complianceRate)}
          sub={T.complianceSub(s.answeredOnTime, s.complianceBase)} />
        <Tile label={T.resolution}
          value={s.avgResolutionDays === null ? <span className="text-slate-500" title={A.naTitle}>{A.na}</span> : A.days(num(s.avgResolutionDays))}
          sub={s.medianResolutionDays === null ? undefined : T.resolutionSub(A.days(num(s.medianResolutionDays)))} />
        <Tile label={T.pending} value={s.pending} sub={T.pendingSub(s.awaitingInfo, s.secondReviewPending)} />
        <Tile label={T.overdue} value={s.overdue} tone={s.overdue > 0 ? "text-rose-700" : undefined} sub={T.overdueSub} />
        <Tile label={T.objection} tone={s.objectionRate === null ? undefined : objectionTone(s.objectionRate)}
          value={s.objectionRate === null ? <span className="text-slate-500" title={A.naTitle}>{A.na}</span> : pct(s.objectionRate)}
          sub={T.objectionSub(s.objected, s.proposed)} />
      </div>
      <div className="flex flex-wrap gap-x-6 gap-y-1 rounded-lg border border-slate-200 bg-white px-4 py-2 text-xs text-slate-600">
        <span>{T.conformity}: <b className="text-slate-800">{s.inConformity}</b></span>
        <span>{T.reopen}: <b className="text-slate-800">{s.reopenEvents}</b></span>
        <span>{T.pii}: <b className="text-slate-800">{s.piiRedactions}</b> {T.piiSub(s.casesWithPii)}</span>
      </div>
    </section>
  );
}

const th = "px-3 py-2 text-left text-[11px] font-semibold uppercase tracking-wide text-slate-600";
const td = "px-3 py-2 align-top";

/** KPI cells, each hidden when the department turned that KPI off. */
function MetricCells({ t, s, active, pii = true }: { t: Dict; s: KpiStats; active: KpiMetric[]; pii?: boolean }) {
  const A = t.analytics;
  const on = (m: KpiMetric) => active.includes(m);
  const off = <span className="text-slate-500" title={A.disabledTitle}>{A.disabled}</span>;
  return (
    <>
      <td className={td}>{on("deadline_compliance") ? <Rate t={t} r={s.complianceRate} n={s.answeredOnTime} d={s.complianceBase} /> : off}</td>
      <td className={cx(td, "whitespace-nowrap")}>
        {on("resolution_time") ? (s.avgResolutionDays === null ? <span className="text-slate-500" title={A.naTitle}>{A.na}</span> : A.days(num(s.avgResolutionDays))) : off}
      </td>
      <td className={cx(td, "whitespace-nowrap")}>
        {on("pending_backlog") ? <>{s.pending} <span className={cx("text-xs", s.overdue > 0 ? "font-semibold text-rose-700" : "text-slate-500")}>({s.overdue})</span></> : off}
      </td>
      <td className={td}>{on("objection_rate") ? <Rate t={t} r={s.objectionRate} n={s.objected} d={s.proposed} tone={objectionTone} /> : off}</td>
      <td className={td}>{on("reopened_cases") ? s.reopenEvents : off}</td>
      {pii && <td className={td}>{on("pii_redaction_events") ? s.piiRedactions : off}</td>}
    </>
  );
}

function MetricHeaders({ t, pii = true }: { t: Dict; pii?: boolean }) {
  const C = t.analytics.cols;
  return (
    <>
      <th scope="col" className={th}>{C.compliance}</th>
      <th scope="col" className={th}>{C.resolution}</th>
      <th scope="col" className={th}>{C.backlog}</th>
      <th scope="col" className={th}>{C.objection}</th>
      <th scope="col" className={th}>{C.reopen}</th>
      {pii && <th scope="col" className={th}>{C.pii}</th>}
    </>
  );
}

const deptName = (t: Dict, d: KpiDepartment) =>
  d.status === "UNROUTED" ? t.analytics.unrouted
    : d.status === "DELETED" ? (d.name ? t.analytics.deletedNamed(d.name) : t.analytics.deleted) : d.name;

// shortcut: a fixed rule of thumb, not a statistical test; below it the page warns that rates are volatile.
const SMALL_SAMPLE = 30;

function Departments({ t, view }: { t: Dict; view: KpiView }) {
  const A = t.analytics;
  return (
    <Card title={A.l2} actions={<span className="hidden text-xs text-slate-500 md:inline">{A.l2Note}</span>}>
      <div className="-mx-4 -my-4 overflow-x-auto">
        <table className="w-full min-w-[56rem] text-sm">
          <thead className="border-b border-slate-100 bg-slate-50">
            <tr>
              <th scope="col" className={th}>{A.cols.area}</th>
              <th scope="col" className={th}>{A.cols.volume}</th>
              <MetricHeaders t={t} />
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-100">
            {view.departments.map((d) => (
              <tr key={d.areaId || "unrouted"} className={d.status === "ACTIVE" ? "" : "bg-slate-50/60 text-slate-500"}>
                <th scope="row" className={cx(td, "text-left font-medium text-slate-800")}>
                  {deptName(t, d)}
                  {d.status === "ACTIVE" && d.activeKpis.length < ALL_KPIS.length && (
                    <span className="ml-2 rounded bg-slate-100 px-1.5 py-0.5 text-[10px] font-normal text-slate-500">{A.config.count(d.activeKpis.length, ALL_KPIS.length)}</span>
                  )}
                </th>
                <td className={td}>
                  <span className="font-semibold">{d.stats.total}</span>
                  {d.stats.rejected > 0 && <span className="ml-1 text-[11px] text-slate-500">+{d.stats.rejected}</span>}
                </td>
                <MetricCells t={t} s={d.stats} active={d.activeKpis} />
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <p className="mt-6 text-xs text-slate-500 md:hidden">{A.l2Note}</p>
    </Card>
  );
}

function procedureName(t: Dict, p: KpiProcedureRow) {
  if (p.procedureId === "UNCLASSIFIED") return t.analytics.unclassified;
  return p.legalType ? legalTypeLabel(t, p.legalType) : p.procedureId;
}

function Procedures({ t, view }: { t: Dict; view: KpiView }) {
  const A = t.analytics;
  const org = view.scope === "organization";
  const [scope, setScope] = useState<string>("*"); // "*" = whole organization, else an areaId
  const selected = useMemo(() => view.departments.find((d) => d.areaId === scope), [view, scope]);
  const rows: KpiProcedureRow[] = org && scope === "*" ? view.procedures : (selected ?? view.departments[0])?.procedures ?? [];
  const tracks: KpiTrackRow[] = org && scope === "*" ? view.tracks : (selected ?? view.departments[0])?.tracks ?? [];
  const active = org && scope === "*" ? ALL_KPIS : (selected ?? view.departments[0])?.activeKpis ?? ALL_KPIS;

  return (
    <Card title={A.l3} actions={org ? (
      <label className="flex items-center gap-2 text-xs text-slate-500">
        {A.scopeLabel}
        <select className={cx(inputCls, "w-auto py-1 text-xs")} value={scope} onChange={(e) => setScope(e.target.value)}>
          <option value="*">{A.scopeAll}</option>
          {view.departments.map((d) => <option key={d.areaId || "unrouted"} value={d.areaId}>{deptName(t, d)}</option>)}
        </select>
      </label>
    ) : undefined}>
      <p className="mb-3 text-xs text-slate-500">{A.l3Note}</p>
      {rows.length === 0 ? <p className="text-sm text-slate-500">{A.empty}</p> : (
        <div className="-mx-4 overflow-x-auto">
          <table className="w-full min-w-[52rem] text-sm">
            <thead className="border-y border-slate-100 bg-slate-50">
              <tr>
                <th scope="col" className={th}>{A.cols.procedure}</th>
                <th scope="col" className={th}>{A.cols.term}</th>
                <th scope="col" className={th}>{A.cols.volume}</th>
                <MetricHeaders t={t} pii={false} />
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-100">
              {rows.map((p) => (
                <tr key={p.procedureId}>
                  <th scope="row" className={cx(td, "text-left font-medium text-slate-800")}>{procedureName(t, p)}</th>
                  <td className={cx(td, "whitespace-nowrap text-slate-600")}>{A.termDays(p.statutoryDays)}</td>
                  <td className={td}><span className="font-semibold">{p.stats.total}</span></td>
                  <MetricCells t={t} s={p.stats} active={active} pii={false} />
                </tr>
              ))}
              {tracks.length > 0 && (
                <tr className="bg-slate-50">
                  <th scope="colgroup" colSpan={8} className="px-3 py-1.5 text-left text-[11px] font-semibold uppercase tracking-wide text-slate-500">{A.tracksTitle}</th>
                </tr>
              )}
              {tracks.map((tr) => (
                <tr key={tr.track} className="text-slate-700">
                  <th scope="row" className={cx(td, "text-left font-normal italic")}>{A.tracks[tr.track]}</th>
                  <td className={td}>—</td>
                  <td className={td}>{tr.stats.total}</td>
                  <MetricCells t={t} s={tr.stats} active={active} pii={false} />
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Card>
  );
}

function Definitions({ t, packId }: { t: Dict; packId: string }) {
  const A = t.analytics;
  return (
    <details className="rounded-xl border border-slate-200 bg-white px-4 py-3 text-sm shadow-sm">
      <summary className="cursor-pointer font-medium text-slate-700">{A.definitions}</summary>
      <dl className="mt-3 grid gap-x-6 gap-y-2 md:grid-cols-2">
        {ALL_KPIS.map((m) => (
          <div key={m}>
            <dt className="text-xs font-semibold text-slate-700">{A.metrics[m]}</dt>
            <dd className="text-xs text-slate-500">{A.defs[m]}</dd>
          </div>
        ))}
      </dl>
      <p className="mt-3 text-xs text-slate-500">{A.pack(packId)} · {A.refreshHint}</p>
    </details>
  );
}
