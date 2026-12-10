"use client";

import { useCallback, useEffect, useMemo, useState } from "react";
import Link from "next/link";
import { AppShell, Card, Modal, useMe } from "@/components/AppShell";
import { LegalBadge, RoutingPills, SecurityStatusBadge, SlaBadge, StatusBadge } from "@/components/Badges";
import { McpTimeline } from "@/components/McpTimeline";
import { api, errorText } from "@/lib/api";
import type { CaseStatus, McpTraceLog, Notification, PqrCase } from "@/lib/types";
import { cx, fmtDateTime } from "@/lib/format";

const filters: { k: "ALL" | CaseStatus; l: string }[] = [
  { k: "ALL", l: "All" },
  { k: "READY_FOR_REVIEW", l: "To review" },
  { k: "ANALYZING", l: "Analyzing" },
  { k: "CLOSED", l: "Closed" },
  { k: "REJECTED_SECURITY", l: "Security" },
  { k: "REJECTED_IRRELEVANT", l: "Not a PQR" },
];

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
  const [filter, setFilter] = useState<(typeof filters)[number]["k"]>("ALL");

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
    const t = setInterval(() => load().catch(() => {}), 3000); // live queue (AppSync subscriptions in AWS mode)
    return () => clearInterval(t);
  }, [load]);

  const visible = useMemo(() => cases.filter((c) => filter === "ALL" || c.status === filter), [cases, filter]);
  const counts = useMemo(() => {
    const m: Record<string, number> = { ALL: cases.length };
    cases.forEach((c) => (m[c.status] = (m[c.status] ?? 0) + 1));
    return m;
  }, [cases]);
  const atRisk = cases.filter((c) => c.status === "READY_FOR_REVIEW" && c.businessDaysRemaining <= 3).length;

  return (
    <div className="space-y-4">
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Stat label="Open PQRs" value={cases.filter((c) => c.status !== "CLOSED" && !c.status.startsWith("REJECTED")).length} />
        <Stat label="Ready for review" value={counts.READY_FOR_REVIEW ?? 0} tone="indigo" />
        <Stat label="SLA at risk (≤3 business days)" value={atRisk} tone={atRisk ? "rose" : undefined} />
        <Stat label="Auto-rejected (security / not a PQR)" value={(counts.REJECTED_SECURITY ?? 0) + (counts.REJECTED_IRRELEVANT ?? 0)}
          tone={(counts.REJECTED_SECURITY ?? 0) + (counts.REJECTED_IRRELEVANT ?? 0) ? "amber" : undefined} />
      </div>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-[380px_minmax(0,1fr)]">
        <Card title={isAdmin ? "PQR queue" : `My department${me?.user.areaName ? ` · ${me.user.areaName}` : ""}`}
          actions={isAdmin ? <Link href="/playground" className="text-xs font-medium text-indigo-600 hover:underline">+ Send test PQR</Link> : undefined} className="lg:sticky lg:top-20 lg:h-[calc(100vh-7rem)] lg:overflow-hidden">
          <div className="-mx-4 -mt-4 mb-3 flex gap-1 overflow-x-auto border-b border-slate-100 px-3 py-2">
            {filters.map((f) => (
              <button key={f.k} onClick={() => setFilter(f.k)}
                className={cx("whitespace-nowrap rounded-full px-2.5 py-1 text-xs", filter === f.k ? "bg-slate-900 text-white" : "text-slate-600 hover:bg-slate-100")}>
                {f.l} <span className="opacity-60">{counts[f.k] ?? 0}</span>
              </button>
            ))}
          </div>
          <ul className="-mx-4 -mb-4 max-h-[60vh] divide-y divide-slate-100 overflow-y-auto lg:max-h-[calc(100%-2.5rem)]">
            {!loaded && <li className="p-4 text-sm text-slate-500">Loading…</li>}
            {loaded && visible.length === 0 && (
              <li className="p-6 text-center text-sm text-slate-500">
                {isAdmin
                  ? <>No PQRs yet. Send one from the <Link className="text-indigo-600 underline" href="/playground">Test Console</Link>.</>
                  : "No PQRs are currently routed to your department."}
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
                    <div className="mt-1.5"><SlaBadge deadline={c.slaDeadline} remaining={c.businessDaysRemaining} closed={c.status === "CLOSED"} /></div>
                  )}
                </button>
              </li>
            ))}
          </ul>
        </Card>

        {selected ? <CaseDetail key={selected} id={selected} onChanged={load} /> : <Card><p className="text-sm text-slate-500">Select a PQR.</p></Card>}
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
        setDraft((d) => (dirty ? d : r.case.finalResponse || r.case.draftResponse || ""));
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
  }, [c, load]);

  if (!c) return <Card><p className="text-sm text-slate-500">Loading case…</p></Card>;

  const routed = (c.areaRouting ?? []).map((r) => ({ r, area: areas.find((a) => a.id === r.areaId) }));
  const flags = c.securityFlags ?? [];
  const attachments = c.attachmentKeys ?? [];
  const editable = c.status === "READY_FOR_REVIEW";

  async function saveDraft() {
    setBusy("save");
    try {
      await api.saveDraft(id, draft);
      setDirty(false);
      setMsg({ ok: true, t: "Draft saved." });
    } catch (e) {
      setMsg({ ok: false, t: errorText(e) });
    } finally {
      setBusy(null);
    }
  }

  async function approve() {
    setBusy("approve");
    try {
      const r = await api.approve(id, draft);
      setC(r.case);
      setNotification(r.notification);
      setDirty(false);
      setConfirm(false);
      const n = r.notification;
      const errs = n.errors ?? [];
      setMsg({
        ok: n.status === "SENT" || n.status === "QUEUED",
        t: n.status === "QUEUED" ? "Approved. The response emails are being sent." : errs.length ? `Closed with delivery warnings: ${errs.join("; ")}` : `Closed. ${(n.emails ?? []).length} emails sent.`,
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
              <span title="Personal data is encrypted and masked">🔒 {c.remitterNameMasked} &lt;{c.remitterEmailMasked}&gt;</span>{" "}
              {c.customerRef && <>· customer <span className="font-mono">{c.customerRef}</span></>} · received {fmtDateTime(c.createdAt)}
            </p>
          </div>
          {!c.status.startsWith("REJECTED") && <SlaBadge deadline={c.slaDeadline} remaining={c.businessDaysRemaining} closed={c.status === "CLOSED"} />}
        </div>
        <div className="mt-4 grid gap-4 md:grid-cols-2">
          <div>
            <p className="mb-1.5 text-[11px] font-semibold uppercase tracking-wide text-slate-500">Weighted department routing</p>
            <RoutingPills routing={c.areaRouting} />
          </div>
          <div>
            <p className="mb-1.5 text-[11px] font-semibold uppercase tracking-wide text-slate-500">Security</p>
            <SecurityStatusBadge flags={flags} />
          </div>
        </div>
        {c.aiSummary && (
          <div className="mt-4 rounded-lg bg-slate-50 p-3 text-sm text-slate-700">
            <span className="mr-1 font-semibold">AI summary:</span>{c.aiSummary}
          </div>
        )}
        <details className="mt-3">
          <summary className="cursor-pointer text-xs font-medium text-slate-500">Original message{attachments.length ? ` · ${attachments.length} attachment(s)` : ""}</summary>
          <p className="mt-2 whitespace-pre-wrap rounded-lg border border-dashed border-slate-300 p-3 text-sm text-slate-700">{c.rawBody}</p>
          {attachments.map((k) => <p key={k} className="mt-1 font-mono text-[11px] text-slate-500">📎 {k}</p>)}
        </details>
      </Card>

      <Card title="MCP execution timeline">
        {c.status === "ANALYZING" || c.status === "RECEIVED" ? (
          <p className="animate-pulse text-sm text-amber-700">The agent worker is calling MCP tools…</p>
        ) : (
          <McpTimeline traces={traces} />
        )}
      </Card>

      {c.status === "REJECTED_IRRELEVANT" && (
        <Card title="Automatically rejected">
          <p className="text-sm text-slate-600">
            This submission does not contain a petition, complaint, claim or appeal (for example a meme, a selfie, a blank scan or spam),
            so it was kept out of the specialists&apos; queues. No investigation ran and no response will be sent. The credit was retained
            as anti-spam protection and is recorded in the billing ledger as <code>IRRELEVANT_DOCUMENT</code>.
          </p>
        </Card>
      )}

      {!c.status.startsWith("REJECTED") && (
        <Card title={c.status === "CLOSED" ? "Final response sent" : "Draft response (editable)"}
          actions={c.closedAt && <span className="text-xs text-slate-500">Closed {fmtDateTime(c.closedAt)} by {c.closedByLabel}</span>}>
          <textarea value={draft} readOnly={!editable} onChange={(e) => { setDraft(e.target.value); setDirty(true); }}
            className={cx("h-80 w-full rounded-lg border border-slate-300 p-3 font-mono text-[13px] leading-relaxed outline-none focus:border-indigo-500", !editable && "bg-slate-50")} />
          {editable && (
            <p className="mt-2 text-xs text-slate-500">
              <code className="rounded bg-slate-100 px-1">[[REMITENTE]]</code> is replaced with the customer&apos;s name only when the email is sent. Names and emails stay encrypted until then.
            </p>
          )}
          {editable && (
            <div className="mt-3 flex flex-wrap items-center gap-2">
              <button onClick={saveDraft} disabled={!!busy || !dirty} className="rounded-md border border-slate-300 px-3 py-2 text-sm hover:bg-slate-50 disabled:opacity-50">
                {busy === "save" ? "Saving…" : "Save draft"}
              </button>
              <button onClick={() => setConfirm(true)} disabled={!!busy || draft.trim().length < 20}
                className="rounded-md bg-emerald-600 px-4 py-2 text-sm font-semibold text-white hover:bg-emerald-700 disabled:opacity-50">
                ✓ Approve & Send Dual Email
              </button>
              <span className="text-xs text-slate-500">Only a person can approve and send — never the AI.</span>
            </div>
          )}
          {msg && <p className={cx("mt-3 rounded-md px-3 py-2 text-sm", msg.ok ? "bg-emerald-50 text-emerald-800" : "bg-rose-50 text-rose-700")}>{msg.t}</p>}
          {c.auditReportKey && <p className="mt-2 font-mono text-[11px] text-slate-500">Audit report archived: {c.auditReportKey}</p>}
        </Card>
      )}

      {notification && (notification.emails ?? []).length > 0 && (
        <Card title="Dispatched emails">
          <ul className="space-y-2 text-sm">
            {(notification.emails ?? []).map((e) => (
              <li key={e.messageId} className="rounded-lg border border-slate-200 p-3">
                <p className="text-xs font-semibold text-slate-500">{e.kind === "REMITTER_RESPONSE" ? "To the customer (official response)" : "To the departments involved (audit trail)"}</p>
                <p className="mt-1 font-medium">{e.subject}</p>
                <p className="text-xs text-slate-500">→ {e.toMasked.join(", ")}</p>
              </li>
            ))}
          </ul>
        </Card>
      )}

      <Modal open={confirm} onClose={() => setConfirm(false)} title="Approve & close this PQR?">
        <p className="text-sm text-slate-600">This closes <b>{c.radicadoNumber}</b> and sends the official response. It cannot be undone.</p>
        <ul className="mt-3 space-y-1 text-sm">
          <li>📨 Customer: <b>{c.remitterEmailMasked}</b></li>
          {routed.map(({ r, area }) => <li key={r.areaId}>🗂 {r.area}{area ? <>: <b>{area.specialistEmailMasked}</b></> : " (department contact)"}</li>)}
        </ul>
        <div className="mt-5 flex justify-end gap-2">
          <button onClick={() => setConfirm(false)} className="rounded-md border border-slate-300 px-3 py-2 text-sm">Cancel</button>
          <button onClick={approve} disabled={busy === "approve"} className="rounded-md bg-emerald-600 px-4 py-2 text-sm font-semibold text-white disabled:opacity-60">
            {busy === "approve" ? "Sending…" : "Approve & send"}
          </button>
        </div>
      </Modal>
    </div>
  );
}
