"use client";

import { useCallback, useEffect, useMemo, useState } from "react";
import Link from "next/link";
import { AppShell, Card, Modal, useTenant } from "@/components/AppShell";
import { LegalBadge, RoutingPills, SecurityStatusBadge, SlaBadge, StatusBadge } from "@/components/Badges";
import { McpTimeline } from "@/components/McpTimeline";
import { api, ApiError } from "@/lib/api";
import type { CaseStatus, McpTraceLog, PqrCase, SentEmail } from "@/lib/types";
import { cx, fmtDateTime } from "@/lib/format";

const filters: { k: "ALL" | CaseStatus; l: string }[] = [
  { k: "ALL", l: "All" },
  { k: "READY_FOR_REVIEW", l: "To review" },
  { k: "ANALYZING", l: "Analyzing" },
  { k: "CLOSED", l: "Closed" },
  { k: "REJECTED_SECURITY", l: "Security" },
];

export default function DashboardPage() {
  return (
    <AppShell>
      <Inbox />
    </AppShell>
  );
}

function Inbox() {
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
        <Stat label="Open PQRs" value={cases.filter((c) => c.status !== "CLOSED" && c.status !== "REJECTED_SECURITY").length} />
        <Stat label="Ready for review" value={counts.READY_FOR_REVIEW ?? 0} tone="indigo" />
        <Stat label="SLA at risk (≤3 business days)" value={atRisk} tone={atRisk ? "rose" : undefined} />
        <Stat label="Blocked by security" value={counts.REJECTED_SECURITY ?? 0} tone={counts.REJECTED_SECURITY ? "amber" : undefined} />
      </div>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-[380px_minmax(0,1fr)]">
        <Card title="PQR queue" actions={<Link href="/playground" className="text-xs font-medium text-indigo-600 hover:underline">+ Send test PQR</Link>} className="lg:sticky lg:top-20 lg:h-[calc(100vh-7rem)] lg:overflow-hidden">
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
                No PQRs yet. Fire one from the <Link className="text-indigo-600 underline" href="/playground">Webhook Playground</Link>.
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
                  {c.slaDeadline && c.status !== "REJECTED_SECURITY" && (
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
  const { areas, refreshTenant } = useTenant();
  const [c, setC] = useState<PqrCase | null>(null);
  const [traces, setTraces] = useState<McpTraceLog[]>([]);
  const [draft, setDraft] = useState("");
  const [dirty, setDirty] = useState(false);
  const [busy, setBusy] = useState<string | null>(null);
  const [msg, setMsg] = useState<{ ok: boolean; t: string } | null>(null);
  const [confirm, setConfirm] = useState(false);
  const [sent, setSent] = useState<SentEmail[] | null>(null);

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

  const specialists = (c.areaRouting ?? []).map((r) => areas.find((a) => a.id === r.areaId)).filter(Boolean);
  const editable = c.status === "READY_FOR_REVIEW";

  async function saveDraft() {
    setBusy("save");
    try {
      await api.saveDraft(id, draft);
      setDirty(false);
      setMsg({ ok: true, t: "Draft saved." });
    } catch (e) {
      setMsg({ ok: false, t: e instanceof ApiError ? e.message : String(e) });
    } finally {
      setBusy(null);
    }
  }

  async function approve() {
    setBusy("approve");
    try {
      const r = await api.approve(id, draft);
      setC(r.case);
      setSent(r.emails);
      setDirty(false);
      setConfirm(false);
      setMsg({ ok: r.errors.length === 0, t: r.errors.length ? `Closed with warnings: ${r.errors.join("; ")}` : `Closed. ${r.emails.length} emails dispatched.` });
      onChanged();
      refreshTenant();
    } catch (e) {
      setMsg({ ok: false, t: e instanceof ApiError ? e.message : String(e) });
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
              {c.remitterName} &lt;{c.remitterEmail}&gt; {c.customerRef && <>· customer <span className="font-mono">{c.customerRef}</span></>} · received {fmtDateTime(c.createdAt)}
            </p>
          </div>
          {c.status !== "REJECTED_SECURITY" && <SlaBadge deadline={c.slaDeadline} remaining={c.businessDaysRemaining} closed={c.status === "CLOSED"} />}
        </div>
        <div className="mt-4 grid gap-4 md:grid-cols-2">
          <div>
            <p className="mb-1.5 text-[11px] font-semibold uppercase tracking-wide text-slate-500">Weighted department routing</p>
            <RoutingPills routing={c.areaRouting} />
          </div>
          <div>
            <p className="mb-1.5 text-[11px] font-semibold uppercase tracking-wide text-slate-500">Security</p>
            <SecurityStatusBadge flags={c.securityFlags} />
          </div>
        </div>
        {c.aiSummary && (
          <div className="mt-4 rounded-lg bg-slate-50 p-3 text-sm text-slate-700">
            <span className="mr-1 font-semibold">AI summary:</span>{c.aiSummary}
          </div>
        )}
        <details className="mt-3">
          <summary className="cursor-pointer text-xs font-medium text-slate-500">Original message (untrusted content){c.attachmentKeys.length ? ` · ${c.attachmentKeys.length} attachment(s)` : ""}</summary>
          <p className="mt-2 whitespace-pre-wrap rounded-lg border border-dashed border-slate-300 p-3 text-sm text-slate-700">{c.rawBody}</p>
          {c.attachmentKeys.map((k) => <p key={k} className="mt-1 font-mono text-[11px] text-slate-500">📎 {k}</p>)}
        </details>
      </Card>

      <Card title="MCP execution timeline">
        {c.status === "ANALYZING" || c.status === "RECEIVED" ? (
          <p className="animate-pulse text-sm text-amber-700">The agent worker is calling MCP tools…</p>
        ) : (
          <McpTimeline traces={traces} />
        )}
      </Card>

      {c.status !== "REJECTED_SECURITY" && (
        <Card title={c.status === "CLOSED" ? "Final response sent" : "Draft response (editable)"}
          actions={c.closedAt && <span className="text-xs text-slate-500">Closed {fmtDateTime(c.closedAt)} by {c.closedBy}</span>}>
          <textarea value={draft} readOnly={!editable} onChange={(e) => { setDraft(e.target.value); setDirty(true); }}
            className={cx("h-80 w-full rounded-lg border border-slate-300 p-3 font-mono text-[13px] leading-relaxed outline-none focus:border-indigo-500", !editable && "bg-slate-50")} />
          {editable && (
            <div className="mt-3 flex flex-wrap items-center gap-2">
              <button onClick={saveDraft} disabled={!!busy || !dirty} className="rounded-md border border-slate-300 px-3 py-2 text-sm hover:bg-slate-50 disabled:opacity-50">
                {busy === "save" ? "Saving…" : "Save draft"}
              </button>
              <button onClick={() => setConfirm(true)} disabled={!!busy || draft.trim().length < 20}
                className="rounded-md bg-emerald-600 px-4 py-2 text-sm font-semibold text-white hover:bg-emerald-700 disabled:opacity-50">
                ✓ Approve & Send Dual Email
              </button>
              <span className="text-xs text-slate-500">Only a signed-in specialist can send email or close a case — never the AI.</span>
            </div>
          )}
          {msg && <p className={cx("mt-3 rounded-md px-3 py-2 text-sm", msg.ok ? "bg-emerald-50 text-emerald-800" : "bg-rose-50 text-rose-700")}>{msg.t}</p>}
          {c.auditReportKey && <p className="mt-2 font-mono text-[11px] text-slate-500">Audit report archived: {c.auditReportKey}</p>}
        </Card>
      )}

      {sent && (
        <Card title="Dispatched emails">
          <ul className="space-y-2 text-sm">
            {sent.map((e) => (
              <li key={e.messageId} className="rounded-lg border border-slate-200 p-3">
                <p className="text-xs font-semibold text-slate-500">{e.kind === "REMITTER_RESPONSE" ? "To remitter (official response)" : "To area specialists (audit trail)"} · via {e.transport}</p>
                <p className="mt-1 font-medium">{e.subject}</p>
                <p className="text-xs text-slate-500">→ {e.to.join(", ")}</p>
              </li>
            ))}
          </ul>
        </Card>
      )}

      <Modal open={confirm} onClose={() => setConfirm(false)} title="Approve & close this PQR?">
        <p className="text-sm text-slate-600">This sends two emails and closes <b>{c.radicadoNumber}</b>. It cannot be undone.</p>
        <ul className="mt-3 space-y-1 text-sm">
          <li>📨 Remitter: <b>{c.remitterEmail}</b></li>
          {specialists.map((a) => a && <li key={a.id}>🗂 {a.name}: <b>{a.specialistEmail}</b></li>)}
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
