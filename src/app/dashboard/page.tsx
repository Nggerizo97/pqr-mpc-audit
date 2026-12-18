"use client";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import Link from "next/link";
import { AppShell, Card, Modal, useMe } from "@/components/AppShell";
import { LegalBadge, RoutingPills, SecurityStatusBadge, SlaBadge, StatusBadge } from "@/components/Badges";
import { McpTimeline } from "@/components/McpTimeline";
import { Alert, inputCls, Skeleton } from "@/components/ui";
import { api, errorText } from "@/lib/api";
import { FINAL_STATUSES, RESPONSE_ISSUED } from "@/lib/types";
import type { CaseNotice, CaseStatus, ContactReveal, McpTraceLog, Notification, PqrCase } from "@/lib/types";
import { cx, fmtDate, fmtDateTime } from "@/lib/format";
import { useI18n } from "@/components/LanguageProvider";
import { noticeLabel } from "@/lib/i18n";

const CLOSED_GROUP: CaseStatus[] = ["CLOSED", "CLOSED_CONFIRMED", "CLOSED_EXPIRED"];
type FilterKey = "ALL" | "READY_FOR_REVIEW" | "OBJECTED" | "PROPOSED_RESOLUTION" | "AWAITING_INFO" | "ANALYZING" | "CLOSED" | "WITHDRAWN" | "REJECTED_SECURITY" | "REJECTED_IRRELEVANT";
const filters: { k: FilterKey; match: (s: CaseStatus) => boolean }[] = [
  { k: "ALL", match: () => true },
  { k: "READY_FOR_REVIEW", match: (s) => s === "READY_FOR_REVIEW" },
  { k: "OBJECTED", match: (s) => s === "OBJECTED" },
  { k: "PROPOSED_RESOLUTION", match: (s) => s === "PROPOSED_RESOLUTION" },
  { k: "AWAITING_INFO", match: (s) => s === "AWAITING_INFO" },
  { k: "ANALYZING", match: (s) => s === "ANALYZING" || s === "RECEIVED" },
  { k: "CLOSED", match: (s) => CLOSED_GROUP.includes(s) },
  { k: "WITHDRAWN", match: (s) => s === "WITHDRAWN" },
  { k: "REJECTED_SECURITY", match: (s) => s === "REJECTED_SECURITY" },
  { k: "REJECTED_IRRELEVANT", match: (s) => s === "REJECTED_IRRELEVANT" },
];

const isFinal = (s: CaseStatus) => FINAL_STATUSES.includes(s);
const answered = (s: CaseStatus) => s === "PROPOSED_RESOLUTION" || s === "OBJECTED";
const PAGE_SIZE = 20;

function useDebouncedValue<T>(value: T, delayMs: number): T {
  const [debounced, setDebounced] = useState(value);
  useEffect(() => {
    const id = setTimeout(() => setDebounced(value), delayMs);
    return () => clearTimeout(id);
  }, [value, delayMs]);
  return debounced;
}

export default function DashboardPage() {
  return (
    <AppShell>
      <Inbox />
    </AppShell>
  );
}

function Inbox() {
  const { isAdmin, me } = useMe();
  const { t } = useI18n();
  const D = t.dashboard;
  const [cases, setCases] = useState<PqrCase[]>([]);
  const [loaded, setLoaded] = useState(false);
  const [selected, setSelected] = useState<string | null>(null);
  const [filter, setFilter] = useState<FilterKey>("ALL");
  const [query, setQuery] = useState("");
  const [page, setPage] = useState(0);
  const debouncedQuery = useDebouncedValue(query, 300);
  const inFlight = useRef(false);
  const listRef = useRef<HTMLUListElement>(null);

  const load = useCallback(async () => {
    if (inFlight.current) return;
    inFlight.current = true;
    try {
      const r = await api.listCases({ limit: 200 });
      setCases(r.items);
      // Deep link from the SLA reminder email: /dashboard?case=<id> (only cases this user can see).
      const linked = new URLSearchParams(window.location.search).get("case");
      setSelected((cur) => cur ?? (r.items.some((c) => c.id === linked) ? linked : r.items[0]?.id) ?? null);
    } finally {
      inFlight.current = false;
      setLoaded(true);
    }
  }, []);

  useEffect(() => {
    void load().catch(() => {});
    const timer = setInterval(() => {
      if (document.visibilityState === "visible") void load().catch(() => {});
    }, 3000);
    return () => clearInterval(timer);
  }, [load]);

  const visible = useMemo(() => {
    const f = filters.find((x) => x.k === filter) ?? filters[0];
    const q = debouncedQuery.trim().toLowerCase();
    return cases.filter((c) => {
      if (!f.match(c.status)) return false;
      if (!q) return true;
      const areas = (c.areaRouting ?? []).map((r) => r.area.toLowerCase()).join(" ");
      return (
        c.radicadoNumber.toLowerCase().includes(q) ||
        c.subject.toLowerCase().includes(q) ||
        (c.customerRef ?? "").toLowerCase().includes(q) ||
        (c.remitterNameMasked ?? "").toLowerCase().includes(q) ||
        areas.includes(q)
      );
    });
  }, [cases, filter, debouncedQuery]);

  const maxPage = Math.max(0, Math.ceil(visible.length / PAGE_SIZE) - 1);
  const safePage = Math.min(page, maxPage);
  useEffect(() => {
    listRef.current?.scrollTo({ top: 0 });
  }, [safePage, filter, debouncedQuery]);
  const pageItems = useMemo(
    () => visible.slice(safePage * PAGE_SIZE, (safePage + 1) * PAGE_SIZE),
    [visible, safePage],
  );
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
        <Stat label={D.statOpen} value={cases.filter((c) => !isFinal(c.status)).length} loading={!loaded} />
        <Stat label={D.statReview} value={(counts.READY_FOR_REVIEW ?? 0) + (counts.OBJECTED ?? 0)} tone={counts.OBJECTED ? "amber" : "indigo"} loading={!loaded} />
        <Stat label={D.statRisk} value={atRisk} tone={atRisk ? "rose" : undefined} loading={!loaded} />
        <Stat label={D.statRejected} value={(counts.REJECTED_SECURITY ?? 0) + (counts.REJECTED_IRRELEVANT ?? 0)}
          tone={(counts.REJECTED_SECURITY ?? 0) + (counts.REJECTED_IRRELEVANT ?? 0) ? "amber" : undefined} loading={!loaded} />
      </div>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-[380px_minmax(0,1fr)]">
        <Card title={isAdmin ? D.queue : D.myArea(me?.user.areaName)}
          actions={isAdmin ? <Link href="/playground" className="text-xs font-medium text-indigo-600 hover:underline">{D.sendTest}</Link> : undefined}
          className="flex flex-col lg:sticky lg:top-20 lg:h-[calc(100vh-7rem)]"
          bodyClassName="flex min-h-0 flex-1 flex-col">
          <div className="-mx-4 -mt-4 shrink-0 border-b border-slate-100 px-3 py-2">
            <div className="relative mb-2">
              <input
                type="search"
                value={query}
                aria-label={D.searchAria}
                placeholder={D.searchPh}
                onChange={(e) => { setQuery(e.target.value); setPage(0); }}
                className={cx(inputCls, "py-1.5 pr-16 text-xs")}
              />
              {query && (
                <button
                  type="button"
                  onClick={() => { setQuery(""); setPage(0); }}
                  className="absolute right-2 top-1/2 -translate-y-1/2 rounded px-1.5 py-0.5 text-[11px] font-medium text-slate-600 hover:bg-slate-100"
                >
                  {D.clearSearch}
                </button>
              )}
            </div>
            <div className="flex flex-wrap gap-1 pb-0.5">
              {filters.map((f) => (
                <button key={f.k} type="button" onClick={() => { setFilter(f.k); setPage(0); }}
                  className={cx("whitespace-nowrap rounded-full px-2.5 py-1 text-xs", filter === f.k ? "bg-slate-900 text-white" : "text-slate-600 hover:bg-slate-100")}>
                  {D.filters[f.k]} <span className="opacity-70">{counts[f.k] ?? 0}</span>
                </button>
              ))}
            </div>
          </div>
          <ul ref={listRef} aria-busy={!loaded} className="-mx-4 min-h-0 max-h-[55vh] flex-1 divide-y divide-slate-100 overflow-y-auto lg:max-h-none">
            {!loaded && [0, 1, 2, 3, 4].map((k) => (
              <li key={k} className="space-y-2 px-4 py-3">
                <div className="flex items-center justify-between gap-2">
                  <Skeleton className="h-3.5 w-28" />
                  <Skeleton className="h-5 w-24 rounded-full" />
                </div>
                <Skeleton className="h-4 w-4/5" />
                <div className="flex gap-2">
                  <Skeleton className="h-4 w-16" />
                  <Skeleton className="h-4 w-24" />
                </div>
              </li>
            ))}
            {loaded && visible.length === 0 && (
              <li className="p-6 text-center text-sm text-slate-500">
                {debouncedQuery.trim()
                  ? D.noSearchMatches
                  : isAdmin
                    ? <>{D.emptyAdminA}<Link className="text-indigo-600 underline" href="/playground">{D.emptyAdminLink}</Link>{D.emptyAdminB}</>
                    : D.emptySpecialist}
              </li>
            )}
            {pageItems.map((c) => (
              <li key={c.id}>
                <button type="button" onClick={() => setSelected(c.id)} className={cx("w-full px-4 py-3 text-left hover:bg-slate-50", selected === c.id && "bg-indigo-50/60")}>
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
          {visible.length > PAGE_SIZE && (
            <div className="-mx-4 -mb-4 mt-2 flex shrink-0 items-center justify-between border-t border-slate-100 bg-slate-50/70 px-3 py-2 text-xs text-slate-600">
              <span>{D.pageInfo(safePage * PAGE_SIZE + 1, Math.min((safePage + 1) * PAGE_SIZE, visible.length), visible.length)}</span>
              <div className="flex gap-1.5">
                <button
                  type="button"
                  disabled={safePage === 0}
                  onClick={() => setPage((p) => Math.max(0, Math.min(p, maxPage) - 1))}
                  className="rounded border border-slate-300 bg-white px-2 py-0.5 font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-40"
                >
                  {D.prevPage}
                </button>
                <button
                  type="button"
                  disabled={safePage >= maxPage}
                  onClick={() => setPage((p) => Math.min(maxPage, p + 1))}
                  className="rounded border border-slate-300 bg-white px-2 py-0.5 font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-40"
                >
                  {D.nextPage}
                </button>
              </div>
            </div>
          )}
        </Card>

        {!loaded && !selected ? <CaseDetailSkeleton label={D.loadingCase} /> : selected ? <CaseDetail key={selected} id={selected} onChanged={load} /> : <Card><p className="text-sm text-slate-500">{D.selectCase}</p></Card>}
      </div>
    </div>
  );
}

function Stat({ label, value, tone, loading }: { label: string; value: number; tone?: "indigo" | "rose" | "amber"; loading?: boolean }) {
  const c = tone === "indigo" ? "text-indigo-700" : tone === "rose" ? "text-rose-700" : tone === "amber" ? "text-amber-700" : "text-slate-900";
  return (
    <div className="rounded-xl border border-slate-200 bg-white px-4 py-3">
      <p className="text-xs text-slate-600">{label}</p>
      {loading ? <Skeleton className="mt-2 h-7 w-12" /> : <p className={cx("mt-1 text-2xl font-semibold tabular-nums", c)}>{value}</p>}
    </div>
  );
}

function CaseDetailSkeleton({ label }: { label: string }) {
  return (
    <div aria-busy="true" aria-label={label} className="min-w-0 space-y-4">
      <Card>
        <div className="space-y-3">
          <div className="flex items-center gap-2">
            <Skeleton className="h-4 w-32" />
            <Skeleton className="h-5 w-28 rounded-full" />
          </div>
          <Skeleton className="h-6 w-3/4" />
          <Skeleton className="h-4 w-1/2" />
          <div className="grid gap-4 pt-2 md:grid-cols-2">
            <Skeleton className="h-10" />
            <Skeleton className="h-10" />
          </div>
          <Skeleton className="h-16 rounded-lg" />
        </div>
      </Card>
      <Card>
        <div className="space-y-2.5">
          <Skeleton className="h-4 w-44" />
          <Skeleton className="h-64 rounded-lg" />
        </div>
      </Card>
    </div>
  );
}

function CaseDetail({ id, onChanged }: { id: string; onChanged: () => void }) {
  const { areas, isAdmin, refreshMe } = useMe();
  const { t } = useI18n();
  const D = t.dashboard;
  const [c, setC] = useState<PqrCase | null>(null);
  const [traces, setTraces] = useState<McpTraceLog[]>([]);
  const [draft, setDraft] = useState("");
  const [dirty, setDirty] = useState(false);
  const dirtyRef = useRef(false);
  const markDirty = (v: boolean) => {
    dirtyRef.current = v;
    setDirty(v);
  };
  const [busy, setBusy] = useState<string | null>(null);
  const [msg, setMsg] = useState<{ ok: boolean; t: string } | null>(null);
  const [confirm, setConfirm] = useState(false);
  const [notification, setNotification] = useState<Notification | null>(null);

  const load = useCallback(
    () =>
      api.getCase(id).then((r) => {
        setC(r.case);
        setTraces(r.traces);
        const editing = r.case.status === "READY_FOR_REVIEW" || (r.case.status === "OBJECTED" && !r.case.secondReviewCompleted);
        setDraft((d) => (dirtyRef.current ? d : editing ? r.case.draftResponse || r.case.finalResponse || "" : r.case.finalResponse || r.case.draftResponse || ""));
      }),
    [id],
  );

  useEffect(() => {
    void load().catch(() => {});
  }, [load]);
  useEffect(() => {
    if (c && (c.status === "RECEIVED" || c.status === "ANALYZING")) {
      const timer = setInterval(() => {
        if (document.visibilityState === "visible") void load().catch(() => {});
      }, 1000);
      return () => clearInterval(timer);
    }
    if (c && c.status === "OBJECTED" && !c.objectionReview) {
      const t = setInterval(() => {
        if (document.visibilityState === "visible") void load().catch(() => {});
      }, 3000);
      const stop = setTimeout(() => clearInterval(t), 120_000);
      return () => { clearInterval(t); clearTimeout(stop); };
    }
    if (c && RESPONSE_ISSUED.includes(c.status) && c.notificationStatus === "QUEUED") {
      const t = setInterval(() => {
        if (document.visibilityState === "visible") void load().catch(() => {});
      }, 3000);
      const stop = setTimeout(() => clearInterval(t), 120_000);
      return () => { clearInterval(t); clearTimeout(stop); };
    }
  }, [c, load]);

  if (!c) return <CaseDetailSkeleton label={D.loadingCase} />;

  const routed = (c.areaRouting ?? []).map((r) => ({ r, area: areas.find((a) => a.id === r.areaId) }));
  const flags = c.securityFlags ?? [];
  const attachments = c.attachmentKeys ?? [];
  const secondReview = c.status === "OBJECTED" && !c.secondReviewCompleted;
  const editable = c.status === "READY_FOR_REVIEW" || secondReview;

  async function saveDraft() {
    setBusy("save");
    try {
      await api.saveDraft(id, draft);
      markDirty(false);
      setMsg({ ok: true, t: D.draftSaved });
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
        markDirty(false);
        setConfirm(false);
        setMsg({ ok: true, t: D.secondReviewDone });
        onChanged();
        return;
      }
      const r = await api.approve(id, draft);
      setC(r.case);
      setNotification(r.notification);
      markDirty(false);
      setConfirm(false);
      const n = r.notification;
      const errs = n.errors ?? [];
      setMsg({
        ok: n.status === "SENT" || n.status === "QUEUED",
        t: n.status === "QUEUED"
          ? D.approvedQueued(D.windowNote)
          : errs.length
            ? D.sentWithWarnings(errs.join("; "))
            : D.sent((n.emails ?? []).length, D.windowNote),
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
            <p className="text-sm text-slate-600">
              {c.isAnonymous ? (
                <span title={D.anonTitle}>
                  {c.remitterNameMasked && c.remitterNameMasked !== D.anonymousName ? D.anonNoEmail(c.remitterNameMasked) : D.anonPetition}
                </span>
              ) : (
                <span title={D.piiTitle}>{c.remitterNameMasked} &lt;{c.remitterEmailMasked}&gt;</span>
              )}
              {c.remitterPhoneMasked && <> · <span title={D.piiTitle} className="font-mono text-xs">{c.remitterPhoneMasked}</span></>}{" "}
              {c.customerRef && <>· {D.customer} <span className="font-mono">{c.customerRef}</span></>} · {D.filedOn(fmtDateTime(c.createdAt))}
            </p>
          </div>
          {!c.status.startsWith("REJECTED") && <SlaBadge deadline={c.slaDeadline} remaining={c.businessDaysRemaining} closed={isFinal(c.status)} paused={c.status === "AWAITING_INFO"} answered={answered(c.status)} />}
        </div>
        {c.isAnonymous && c.lookupPin && (
          <div className="mt-3 rounded-lg border border-violet-200 bg-violet-50 px-3 py-2 text-sm text-violet-900">
            <b>{D.anonBoxTitle}</b>{D.anonBoxA}
            <span className="font-mono">{c.radicadoNumber}</span>{D.anonBoxB}<span className="font-mono font-semibold tracking-widest">{c.lookupPin}</span>{D.anonBoxC}
          </div>
        )}
        {c.expiresAt && (
          <p className="mt-3 text-xs text-slate-500" title={D.retentionTitle}>
            {D.retention(fmtDate(c.expiresAt))}
          </p>
        )}
        <div className="mt-4 grid gap-4 md:grid-cols-2">
          <div>
            <p className="mb-1.5 text-[11px] font-semibold uppercase tracking-wide text-slate-500">{D.routing}</p>
            <RoutingPills routing={c.areaRouting} />
          </div>
          <div>
            <p className="mb-1.5 text-[11px] font-semibold uppercase tracking-wide text-slate-500">{D.security}</p>
            <SecurityStatusBadge flags={flags} />
          </div>
        </div>
        {c.aiSummary && (
          <div className="mt-4 rounded-lg bg-slate-50 p-3 text-sm text-slate-700">
            <span className="mr-1 font-semibold">{D.aiSummary}</span>{c.aiSummary}
          </div>
        )}
        <details className="mt-3">
          <summary className="cursor-pointer text-xs font-medium text-slate-600">{D.originalMessage}{attachments.length ? ` · ${D.attachments(attachments.length)}` : ""}</summary>
          <p className="mt-2 whitespace-pre-wrap rounded-lg border border-dashed border-slate-300 p-3 text-sm text-slate-700">{c.rawBody}</p>
          {attachments.map((k) => <p key={k} className="mt-1 font-mono text-[11px] text-slate-600">{k}</p>)}
        </details>
      </Card>

      <Card title={D.mcpTitle}>
        {c.status === "ANALYZING" || c.status === "RECEIVED" ? (
          <p className="animate-pulse text-sm text-amber-700">{D.mcpRunning}</p>
        ) : (
          <McpTimeline traces={traces} />
        )}
      </Card>

      {c.status === "REJECTED_IRRELEVANT" && (
        <Card title={D.irrelevantTitle}>
          <p className="text-sm text-slate-600">
            {D.irrelevantBody} <code>IRRELEVANT_DOCUMENT</code>.
          </p>
        </Card>
      )}

      {(RESPONSE_ISSUED.includes(c.status) && c.status !== "CLOSED") && (
        <ConformityPanel c={c} onCase={(nc) => { setC(nc); onChanged(); }} />
      )}

      {!c.status.startsWith("REJECTED") && c.status !== "RECEIVED" && c.status !== "ANALYZING" && (
        <PetitionerPanel key={c.id} c={c} onCase={(nc) => { setC(nc); onChanged(); }} />
      )}

      {!c.status.startsWith("REJECTED") && c.status !== "WITHDRAWN" && (
        <Card title={secondReview ? D.draftSecond
            : c.status === "AWAITING_INFO" ? D.draftOnHold
            : c.status === "READY_FOR_REVIEW" ? D.draftEditable
            : c.closureReason === "SECOND_REVIEW" ? D.draftSupplementalSent : D.draftSent}
          actions={(c.proposedAt || c.closedAt) && c.closedByLabel && (
            <span className="text-xs text-slate-500">
              {c.closureReason === "SECOND_REVIEW" ? D.issuedBy(fmtDateTime(c.closedAt!), c.closedByLabel) : D.approvedBy(fmtDateTime(c.proposedAt ?? c.closedAt!), c.closedByLabel)}
            </span>
          )}>
          <textarea value={draft} readOnly={!editable} aria-label={D.draftEditable} onChange={(e) => { setDraft(e.target.value); markDirty(true); }}
            className={cx("h-80 w-full rounded-lg border border-slate-300 p-3 font-mono text-[13px] leading-relaxed outline-none focus:border-indigo-500 focus:ring-2 focus:ring-indigo-100", !editable && "bg-slate-50")} />
          {editable && (
            <p className="mt-2 text-xs text-slate-500">
              <code className="rounded bg-slate-100 px-1">[[REMITENTE]]</code>{D.placeholderNote}
            </p>
          )}
          {editable && (
            <div className="mt-3 flex flex-wrap items-center gap-2">
              <button type="button" onClick={saveDraft} disabled={!!busy || !dirty} className="rounded-md border border-slate-300 px-3 py-2 text-sm hover:bg-slate-50 disabled:opacity-50">
                {busy === "save" ? t.common.saving : D.saveDraft}
              </button>
              <button type="button" onClick={() => setConfirm(true)} disabled={!!busy || draft.trim().length < (secondReview ? 40 : 20)}
                className="rounded-md bg-emerald-600 px-4 py-2 text-sm font-semibold text-white hover:bg-emerald-700 disabled:opacity-50">
                {secondReview ? D.issueSupplemental : D.approveSend}
              </button>
              <span className="text-xs text-slate-500">{D.humanOnly}</span>
            </div>
          )}
          {msg && <p className={cx("mt-3 rounded-md px-3 py-2 text-sm", msg.ok ? "bg-emerald-50 text-emerald-800" : "bg-rose-50 text-rose-700")}>{msg.t}</p>}
          {c.auditReportKey && <p className="mt-2 font-mono text-[11px] text-slate-500">{D.auditArchived} {c.auditReportKey}</p>}
        </Card>
      )}

      {notification && (notification.emails ?? []).length > 0 && (
        <Card title={D.dispatched}>
          <ul className="space-y-2 text-sm">
            {(notification.emails ?? []).map((e, i) => (
              <li key={e.messageId || `${e.kind}-${i}`} className="rounded-lg border border-slate-200 p-3">
                <p className="text-xs font-semibold text-slate-500">
                  {e.kind === "REMITTER_RESPONSE" ? D.toPetitioner : D.toAreas}
                  {e.transport === "suppressed-demo" && <span className="ml-2 font-normal text-amber-700">{D.skippedSandbox}</span>}
                </p>
                <p className="mt-1 font-medium">{e.subject}</p>
                <p className="text-xs text-slate-500">→ {e.toMasked.join(", ")}</p>
              </li>
            ))}
          </ul>
        </Card>
      )}

      <Modal open={confirm} onClose={() => setConfirm(false)} title={secondReview ? D.confirmSecondTitle : D.confirmApproveTitle}>
        <p className="text-sm text-slate-600">
          {secondReview ? D.confirmSecondBody(c.radicadoNumber) : D.confirmApproveBody(c.radicadoNumber)}
        </p>
        <ul className="mt-3 list-disc space-y-1 pl-5 text-sm text-slate-700">
          <li>{D.petitioner} {c.isAnonymous ? <b>{D.petitionerAnon}</b> : <b>{c.remitterEmailMasked}</b>}</li>
          {routed.map(({ r, area }) => <li key={r.areaId}>{r.area}{area ? <>: <b>{area.specialistEmailMasked}</b></> : D.areaMailbox}</li>)}
        </ul>
        <div className="mt-5 flex justify-end gap-2">
          <button type="button" onClick={() => setConfirm(false)} className="rounded-md border border-slate-300 px-3 py-2 text-sm">{t.common.cancel}</button>
          <button type="button" onClick={approve} disabled={busy === "approve"} className="rounded-md bg-emerald-600 px-4 py-2 text-sm font-semibold text-white disabled:opacity-60">
            {busy === "approve" ? t.common.sending : secondReview ? D.issueAndClose : D.approveAndSend}
          </button>
        </div>
      </Modal>
    </div>
  );
}

/** Una fila por tipo de notificación: último resultado, número de intentos y opción de reenvío. */
function NoticeLine({ n, attempts, onResend, busy, phone }: { n: CaseNotice; attempts: number; onResend?: () => void; busy?: boolean; phone?: string }) {
  const { t } = useI18n();
  const D = t.dashboard;
  const problem = n.status === "FAILED" || n.status === "BOUNCED" || n.status === "COMPLAINED";
  const isFallbackInfo = n.kind === "SMS_FALLBACK_READY";
  const tone = n.status === "SENT" ? "text-emerald-700" : problem ? "text-rose-700" : n.status === "READY" ? "text-sky-700" : "text-amber-700";
  const label = n.status === "SENT" ? D.emailed : n.status === "FAILED" ? D.failed : n.status === "BOUNCED" ? D.bounced : n.status === "COMPLAINED" ? D.complained
    : n.status === "READY" ? D.smsFallbackReady : n.status === "SKIPPED_SANDBOX" ? D.skippedSandbox
    : n.kind === "OBJECTION_ALERT" || n.kind.startsWith("SLA_") ? D.skippedArea : D.skippedPetitioner;
  return (
    <li className="text-sm">
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <span className="text-slate-700">{noticeLabel(t, n.kind)}</span>
        <span className={cx("text-xs", tone)}>
          {label} · {fmtDateTime(n.at)}{attempts > 1 ? D.attempts(attempts) : ""}
          {onResend && (
            <button type="button" onClick={onResend} disabled={busy} className="ml-2 font-semibold text-indigo-700 underline disabled:opacity-50">
              {busy ? t.common.sending : t.common.resend}
            </button>
          )}
        </span>
      </div>
      {problem && n.detail && <p className="mt-0.5 text-xs text-rose-700">{n.detail}</p>}
      {/* The stored detail is English audit text; staff only need the masked phone, localized. */}
      {isFallbackInfo && phone && <p className="mt-0.5 text-xs text-slate-600">{D.smsPhone(phone)}</p>}
    </li>
  );
}

/** Comunicaciones con el peticionario y flujo de aclaración (Ley 1755, art. 17). */
function PetitionerPanel({ c, onCase }: { c: PqrCase; onCase: (c: PqrCase) => void }) {
  const { isAdmin } = useMe();
  const { t } = useI18n();
  const D = t.dashboard;
  const [asking, setAsking] = useState(false);
  // The request is emailed to the petitioner, so its default text stays in Spanish.
  const [message, setMessage] = useState(D.clarifyDefault);
  const [info, setInfo] = useState("");
  const [busy, setBusy] = useState<string | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [confirmWithdraw, setConfirmWithdraw] = useState(false);
  // Break-glass revealed contact stays strictly in volatile component state (never browser storage).
  const [revealOpen, setRevealOpen] = useState(false);
  const [revealReason, setRevealReason] = useState("");
  const [revealErr, setRevealErr] = useState<string | null>(null);
  const [revealed, setRevealed] = useState<ContactReveal | null>(null);
  const [copiedKey, setCopiedKey] = useState<string | null>(null);
  const copyTimer = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(() => () => {
    if (copyTimer.current) clearTimeout(copyTimer.current);
  }, []);

  const notices = c.notices ?? [];
  const kinds = [...new Set(notices.map((n) => n.kind))];
  const rounds = c.clarifications ?? [];
  const open = c.status === "AWAITING_INFO" ? rounds[rounds.length - 1] : undefined;
  const [now] = useState(() => Date.now());
  const respondByPassed = !!open && new Date(open.respondBy).getTime() < now;
  const windowOpen = !!c.clarificationOpenUntil && new Date(c.clarificationOpenUntil).getTime() >= now;
  const issuedAt = c.closureReason === "SECOND_REVIEW" ? c.closedAt : c.proposedAt ?? c.closedAt;
  const hasEncryptedContact = Boolean(c.remitterEmailMasked || c.remitterPhoneMasked);
  const hasDeliveryFailure =
    c.notificationStatus === "FAILED" ||
    c.notificationStatus === "PARTIAL" ||
    notices.some((n) => n.status === "FAILED" || n.status === "BOUNCED" || n.status === "COMPLAINED");
  const canReveal = hasEncryptedContact && (hasDeliveryFailure || isAdmin);
  const reasonValid = hasDeliveryFailure || revealReason.trim().length >= 5;

  function copyValue(key: string, value: string) {
    if (!navigator?.clipboard) return;
    void navigator.clipboard.writeText(value).then(() => {
      setCopiedKey(key);
      if (copyTimer.current) clearTimeout(copyTimer.current);
      copyTimer.current = setTimeout(() => setCopiedKey(null), 2000);
    }).catch(() => {});
  }

  async function submitReveal() {
    setBusy("reveal");
    setRevealErr(null);
    try {
      const res = await api.revealContact(c.id, revealReason);
      setRevealed(res);
      setRevealOpen(false);
      setRevealReason("");
    } catch (e) {
      setRevealErr(errorText(e));
    } finally {
      setBusy(null);
    }
  }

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
    <Card
      title={D.commsTitle}
      actions={canReveal && !revealed ? (
        <button
          type="button"
          onClick={() => { setRevealErr(null); setRevealOpen(true); }}
          className="rounded-md border border-slate-300 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-50"
        >
          {D.revealBtn}
        </button>
      ) : undefined}
    >
      {kinds.length > 0 || RESPONSE_ISSUED.includes(c.status) ? (
        <ul className="space-y-2">
          {kinds.map((k) => {
            const all = notices.filter((n) => n.kind === k);
            const last = all[all.length - 1];
            const delivered = all.some((n) => n.status === "SENT");
            const attemptsMade = k === "SMS_FALLBACK_READY" ? [] : all.filter((n) => n.status !== "BOUNCED" && n.status !== "COMPLAINED");
            // A bounce or spam report from SES comes after "sent" and wins: the email did not arrive.
            const reported = all.filter((n) => n.status === "BOUNCED" || n.status === "COMPLAINED").pop();
            return <NoticeLine key={k} n={reported ?? (delivered ? all.filter((n) => n.status === "SENT").pop()! : last)} attempts={attemptsMade.length} phone={c.remitterPhoneMasked}
              busy={busy === "resend-" + k} onResend={!delivered && last.status === "FAILED" ? () => act("resend-" + k, () => api.resendNotice(c.id, k)) : undefined} />;
          })}
          {RESPONSE_ISSUED.includes(c.status) && c.notificationStatus && (
            <li className="text-sm">
              <div className="flex flex-wrap items-baseline justify-between gap-2">
                <span className="text-slate-700">{c.isAnonymous ? D.copiesAnon : D.copies}</span>
                <span className={cx("text-xs", c.notificationStatus === "SENT" ? "text-emerald-700" : c.notificationStatus === "FAILED" ? "text-rose-700" : "text-amber-700")}>
                  {c.notificationStatus === "SENT" ? D.emailed : c.notificationStatus === "FAILED" ? D.failed : c.notificationStatus === "PARTIAL" ? D.partial
                    : c.notificationStatus === "SKIPPED_SANDBOX" ? D.skippedSandbox : t.common.sending}
                  {(c.notificationStatus === "FAILED" || (c.notificationStatus === "QUEUED" && !!issuedAt && now - new Date(issuedAt).getTime() > 120_000)) && (
                    <button type="button" onClick={() => act("resend-close", () => api.resendCloseEmails(c.id))} disabled={busy === "resend-close"}
                      className="ml-2 font-semibold text-indigo-700 underline disabled:opacity-50">{busy === "resend-close" ? t.common.sending : t.common.resend}</button>
                  )}
                </span>
              </div>
            </li>
          )}
        </ul>
      ) : (
        <p className="text-sm text-slate-500">{D.noEmailsYet}</p>
      )}

      {open && (
        <div className="mt-4 rounded-lg border border-amber-200 bg-amber-50 p-3 text-sm">
          <p className="font-semibold text-amber-900">{D.waitingTitle}</p>
          <p className="mt-1 whitespace-pre-wrap text-amber-900">“{open.message}”</p>
          <p className="mt-1 text-xs text-amber-800">
            {D.waitingMeta(fmtDateTime(open.requestedAt), open.requestedBy, fmtDate(open.respondBy), open.pausedDaysLeft)}
          </p>
          <label className="mt-3 block text-xs font-medium text-amber-900">
            {D.infoLabel}
            <textarea value={info} onChange={(e) => setInfo(e.target.value)} rows={4}
              className="mt-1 w-full rounded-md border border-amber-300 bg-white p-2 text-sm text-slate-800 outline-none focus:border-indigo-500" />
          </label>
          <div className="mt-2 flex flex-wrap items-center gap-2">
            <button type="button" onClick={() => act("received", () => api.clarificationReceived(c.id, info))} disabled={!!busy || info.trim().length < 5}
              className="rounded-md bg-slate-900 px-3 py-2 text-sm font-semibold text-white hover:bg-slate-800 disabled:opacity-50">
              {busy === "received" ? t.common.saving : D.recordInfo}
            </button>
            {respondByPassed ? (
              <button type="button" onClick={() => setConfirmWithdraw(true)} disabled={!!busy}
                className="rounded-md border border-rose-300 px-3 py-2 text-sm font-medium text-rose-700 hover:bg-rose-50 disabled:opacity-50">
                {D.closeWithdrawn}
              </button>
            ) : (
              <span className="text-xs text-amber-800">{D.withdrawAfter(fmtDate(open.respondBy))}</span>
            )}
          </div>
        </div>
      )}

      {c.status === "READY_FOR_REVIEW" && (
        windowOpen ? (
          !asking ? (
            <div className="mt-4 flex flex-wrap items-center gap-3">
              <button type="button" onClick={() => setAsking(true)} className="rounded-md border border-slate-300 px-3 py-2 text-sm font-medium hover:bg-slate-50">
                {D.requestClarification}
              </button>
              <span className="text-xs text-slate-500">{D.clarifyAvailable(fmtDate(c.clarificationOpenUntil!))}</span>
            </div>
          ) : (
            <div className="mt-4 rounded-lg border border-slate-200 p-3">
              <label className="block text-xs font-medium text-slate-700">
                {D.clarifyLabel}
                <textarea value={message} onChange={(e) => setMessage(e.target.value)} rows={4}
                  className="mt-1 w-full rounded-md border border-slate-300 p-2 text-sm outline-none focus:border-indigo-500" />
              </label>
              <div className="mt-2 flex gap-2">
                <button type="button" onClick={() => act("ask", () => api.requestClarification(c.id, message))} disabled={!!busy || message.trim().length < 20}
                  className="rounded-md bg-indigo-600 px-3 py-2 text-sm font-semibold text-white hover:bg-indigo-700 disabled:opacity-50">
                  {busy === "ask" ? t.common.sending : D.sendRequest}
                </button>
                <button type="button" onClick={() => setAsking(false)} className="rounded-md border border-slate-300 px-3 py-2 text-sm">{t.common.cancel}</button>
              </div>
            </div>
          )
        ) : (
          <p className="mt-4 text-xs text-slate-500">{D.clarifyClosed}</p>
        )
      )}

      {rounds.filter((r) => r.receivedAt).length > 0 && (
        <details className="mt-3">
          <summary className="cursor-pointer text-xs font-medium text-slate-500">{D.clarifyHistory}</summary>
          <ul className="mt-2 space-y-2 text-xs text-slate-600">
            {rounds.filter((r) => r.receivedAt).map((r, i) => (
              <li key={i}>{D.clarifyRound(fmtDateTime(r.requestedAt), r.requestedBy, r.message, fmtDateTime(r.receivedAt!), r.receivedBy ?? "—")}</li>
            ))}
          </ul>
        </details>
      )}

      {revealed && (
        <div className="mt-4 rounded-lg border border-indigo-200 bg-indigo-50/50 p-3 text-sm">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <p className="font-semibold text-slate-900">{D.revealedTitle}</p>
            <button
              type="button"
              onClick={() => setRevealed(null)}
              className="rounded border border-slate-300 bg-white px-2 py-0.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
            >
              {D.hideRevealedBtn}
            </button>
          </div>
          <p className="mt-0.5 text-xs text-slate-600">{D.revealedAuditNote}</p>
          <div className="mt-3 rounded-md border border-sky-200 bg-white px-3 py-2">
            <p className="text-xs font-semibold text-slate-900">{D.guideTitle}</p>
            <ol className="mt-1 list-decimal space-y-0.5 pl-4 text-xs text-slate-700">
              {(revealed.manualMessage ? D.guideWithLinks : D.guideContactOnly).map((step) => <li key={step}>{step}</li>)}
            </ol>
          </div>
          <dl className="mt-3 space-y-2">
            {revealed.remitterEmail && (
              <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-slate-200 bg-white px-2.5 py-1.5">
                <div className="min-w-0">
                  <dt className="text-[11px] font-medium text-slate-500">{D.revealedEmail}</dt>
                  <dd className="break-all font-mono text-xs text-slate-900">{revealed.remitterEmail}</dd>
                </div>
                <button
                  type="button"
                  onClick={() => copyValue("email", revealed.remitterEmail!)}
                  className="rounded border border-slate-300 px-2 py-1 text-xs font-medium text-slate-700 hover:bg-slate-50"
                >
                  {copiedKey === "email" ? D.copiedBtn : D.copyBtn}
                </button>
              </div>
            )}
            {revealed.remitterPhone && (
              <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-slate-200 bg-white px-2.5 py-1.5">
                <div className="min-w-0">
                  <dt className="text-[11px] font-medium text-slate-500">{D.revealedPhone}</dt>
                  <dd className="font-mono text-xs text-slate-900">{revealed.remitterPhone}</dd>
                </div>
                <button
                  type="button"
                  onClick={() => copyValue("phone", revealed.remitterPhone!)}
                  className="rounded border border-slate-300 px-2 py-1 text-xs font-medium text-slate-700 hover:bg-slate-50"
                >
                  {copiedKey === "phone" ? D.copiedBtn : D.copyBtn}
                </button>
              </div>
            )}
          </dl>
          {(revealed.confirmUrl || revealed.lookupUrl || revealed.manualMessage) && (
            <div className="mt-3 border-t border-indigo-200/80 pt-3">
              {revealed.manualMessage && (
                <div>
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-[11px] font-medium text-slate-700">{D.manualMessageLabel}</span>
                    <button
                      type="button"
                      onClick={() => copyValue("msg", revealed.manualMessage!)}
                      className="rounded border border-slate-300 bg-white px-2 py-0.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
                    >
                      {copiedKey === "msg" ? D.copiedBtn : D.copyBtn}
                    </button>
                  </div>
                  <textarea
                    readOnly
                    rows={5}
                    value={revealed.manualMessage}
                    aria-label={D.manualMessageLabel}
                    className="mt-1 w-full rounded-md border border-slate-200 bg-white p-2 font-mono text-[11px] leading-relaxed text-slate-800 outline-none"
                  />
                </div>
              )}
              <details className="mt-2 rounded-md border border-slate-200 bg-white/60 px-2.5 py-1.5">
                <summary className="cursor-pointer text-xs font-semibold text-slate-900">{D.manualLinkTitle}</summary>
                <p className="mt-1 text-xs text-slate-600">{D.manualLinkHint}</p>
                <div className="mt-2 space-y-1.5">
                  {([
                    ["lookup", D.manualLookupLink, revealed.lookupUrl],
                    ["confirm", D.manualConfirmLink, revealed.confirmUrl],
                    ["object", D.manualObjectLink, revealed.objectUrl],
                  ] as const).map(([key, label, href]) => href ? (
                    <div key={key} className="flex items-center justify-between gap-2 rounded-md border border-slate-200 bg-white px-2.5 py-1.5">
                      <div className="min-w-0 flex-1">
                        <span className="block text-[11px] font-medium text-slate-500">{label}</span>
                        <span className="block truncate font-mono text-[11px] text-slate-800">{href}</span>
                      </div>
                      <button
                        type="button"
                        onClick={() => copyValue(key, href)}
                        className="shrink-0 rounded border border-slate-300 px-2 py-1 text-xs font-medium text-slate-700 hover:bg-slate-50"
                      >
                        {copiedKey === key ? D.copiedBtn : D.copyBtn}
                      </button>
                    </div>
                  ) : null)}
                </div>
              </details>
            </div>
          )}
        </div>
      )}

      {err && <div className="mt-3"><Alert>{err}</Alert></div>}

      <Modal open={revealOpen} onClose={() => setRevealOpen(false)} title={D.revealModalTitle}>
        <p className="text-sm text-slate-600">
          {hasDeliveryFailure ? D.revealModalBounceNote : D.revealModalAdminNote}
        </p>
        <label className="mt-3 block text-xs font-medium text-slate-700">
          {D.revealReasonLabel}
          <input
            type="text"
            value={revealReason}
            maxLength={240}
            placeholder={hasDeliveryFailure ? D.revealReasonOptionalPh : D.revealReasonRequiredPh}
            onChange={(e) => setRevealReason(e.target.value)}
            className={cx(inputCls, "mt-1")}
          />
        </label>
        {revealErr && <div className="mt-3"><Alert>{revealErr}</Alert></div>}
        <div className="mt-5 flex justify-end gap-2">
          <button type="button" onClick={() => setRevealOpen(false)} className="rounded-md border border-slate-300 px-3 py-2 text-sm">{t.common.cancel}</button>
          <button
            type="button"
            onClick={submitReveal}
            disabled={busy === "reveal" || !reasonValid}
            className="rounded-md bg-indigo-600 px-4 py-2 text-sm font-semibold text-white hover:bg-indigo-700 disabled:opacity-50"
          >
            {busy === "reveal" ? D.revealing : D.revealConfirmBtn}
          </button>
        </div>
      </Modal>

      <Modal open={confirmWithdraw} onClose={() => setConfirmWithdraw(false)} title={D.withdrawTitle}>
        <p className="text-sm text-slate-600">{D.withdrawBody(c.radicadoNumber)}</p>
        <div className="mt-5 flex justify-end gap-2">
          <button type="button" onClick={() => setConfirmWithdraw(false)} className="rounded-md border border-slate-300 px-3 py-2 text-sm">{t.common.cancel}</button>
          <button type="button" onClick={() => act("withdraw", () => api.withdraw(c.id))} disabled={busy === "withdraw"}
            className="rounded-md bg-rose-600 px-4 py-2 text-sm font-semibold text-white disabled:opacity-60">
            {busy === "withdraw" ? D.closing : D.closeAsWithdrawn}
          </button>
        </div>
      </Modal>
    </Card>
  );
}

/** Ventana de conformidad, objeciones e historial de segunda revisión. */
function ConformityPanel({ c, onCase }: { c: PqrCase; onCase: (c: PqrCase) => void }) {
  const { t } = useI18n();
  const D = t.dashboard;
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
    <Card title={D.conformityTitle}>
      {c.status === "PROPOSED_RESOLUTION" && (
        <div className="rounded-lg border border-sky-200 bg-sky-50 p-3 text-sm text-sky-900">
          <p className="font-semibold">{D.conformityWaiting}</p>
          <p className="mt-1">
            {c.isAnonymous ? D.conformityAnon : D.conformityEmail}{D.until}
            <b>{c.conformityDeadline ? fmtDateTime(c.conformityDeadline) : "—"}</b>{D.conformityAuto}
          </p>
          {expired && (
            <button type="button" onClick={finalize} disabled={busy} className="mt-2 rounded-md bg-slate-900 px-3 py-1.5 text-xs font-semibold text-white disabled:opacity-50">
              {busy ? D.closing : D.closeNow}
            </button>
          )}
        </div>
      )}

      {(c.status === "OBJECTED" || c.reopenCount > 0) && c.objectionReason && (
        <div className={cx("rounded-lg border p-3 text-sm", c.status === "OBJECTED" ? "border-orange-200 bg-orange-50 text-orange-950" : "mt-3 border-slate-200 bg-slate-50 text-slate-800")}>
          <p className="font-semibold">
            {c.status === "OBJECTED" ? D.objectedBlocked : D.objectionResolved}
          </p>
          <p className="mt-1 text-xs opacity-80">{D.objectionMeta(c.objectedAt ? fmtDateTime(c.objectedAt) : "—", c.reopenCount)}</p>
          <p className="mt-2 whitespace-pre-wrap">“{c.objectionReason}”</p>
          {c.status === "OBJECTED" && !review && <p className="mt-2 animate-pulse text-xs">{D.comparing}</p>}
          {review && (
            <div className="mt-3 rounded-md bg-white/70 p-2.5">
              <p className="text-xs font-semibold uppercase tracking-wide opacity-70">{D.unresolved}</p>
              {points.length ? (
                <ol className="mt-1 list-decimal space-y-1 pl-5">{points.map((p, i) => <li key={i}>{p}</li>)}</ol>
              ) : (
                <p className="mt-1 text-xs">{D.noNewPoints}</p>
              )}
              <p className="mt-2 text-xs opacity-80">{review.summary} <span className="font-mono">({review.source})</span></p>
            </div>
          )}
          {c.status === "OBJECTED" && (
            <p className="mt-2 text-xs">{D.answerEach}</p>
          )}
        </div>
      )}

      {c.closureReason && <p className="mt-3 text-sm font-medium text-emerald-800">{D.closure[c.closureReason]} {c.closedAt && <span className="font-normal text-xs text-slate-500">({fmtDateTime(c.closedAt)})</span>}</p>}

      {prior.length > 0 && (
        <details className="mt-3">
          <summary className="cursor-pointer text-xs font-medium text-slate-500">{D.prior(prior.length)}</summary>
          {prior.map((r, i) => (
            <div key={i} className="mt-2">
              <p className="text-xs text-slate-500">{D.priorMeta(fmtDateTime(r.issuedAt), r.issuedBy)}</p>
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
  const { t } = useI18n();
  const D = t.dashboard;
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
        <p className="font-semibold">{D.welcome(company)}</p>
        {trial ? (
          <p className="mt-0.5">{D.welcomeTrialA}<Link href="/settings" className="underline">{t.shell.nav.settings}</Link>{D.welcomeTrialB}<Link href="/playground" className="underline">{t.shell.nav.playground}</Link>.</p>
        ) : (
          <p className="mt-0.5">{D.welcomeNoTrialA}<Link href="/billing" className="underline">{t.shell.nav.billing}</Link>.</p>
        )}
      </div>
      <button type="button" onClick={() => setKind(null)} aria-label={t.common.close} className="rounded px-1 text-lg leading-none opacity-70 hover:opacity-100">×</button>
    </div>
  );
}
