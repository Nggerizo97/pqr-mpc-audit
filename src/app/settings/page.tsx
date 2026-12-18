"use client";

import { useCallback, useEffect, useState } from "react";
import { useRouter } from "next/navigation";
import { AppShell, Card, Modal, useMe } from "@/components/AppShell";
import { Alert, Field, inputCls, Skeleton, Spinner } from "@/components/ui";
import { api, authApi, errorText, session } from "@/lib/api";
import type { ApiKey, AreaKind, AuditEntry, CountryPack, DepartmentArea, JurisdictionCatalog, KpiMetric, PackCheck, Role, UserView } from "@/lib/types";
import { cx, fmtDateTime, maskKey } from "@/lib/format";
import { useI18n } from "@/components/LanguageProvider";
import { areaKindLabel, roleLabel } from "@/lib/i18n";

export default function SettingsPage() {
  return (
    <AppShell adminOnly>
      <Settings />
    </AppShell>
  );
}

type Report = (ok: boolean, t: string) => void;

function Settings() {
  const { t } = useI18n();
  const [msg, setMsg] = useState<{ ok: boolean; t: string } | null>(null);
  const [auditTick, setAuditTick] = useState(0);
  const report: Report = (ok, t) => {
    setMsg({ ok, t });
    setAuditTick((n) => n + 1);
  };
  return (
    <div className="space-y-4">
      <div>
        <h1 className="text-xl font-semibold text-slate-900">{t.settings.title}</h1>
        <p className="text-sm text-slate-500">{t.settings.sub}</p>
      </div>
      {msg && <Alert tone={msg.ok ? "success" : "error"} onClose={() => setMsg(null)}>{msg.t}</Alert>}
      <ApiKeys report={report} />
      <Team report={report} />
      <Departments report={report} />
      <Jurisdictions />
      <McpIntegration report={report} />
      <AuditLog tick={auditTick} />
      <DangerZone report={report} />
    </div>
  );
}

function ApiKeys({ report }: { report: Report }) {
  const { t } = useI18n();
  const K = t.settings.keys;
  const [keys, setKeys] = useState<ApiKey[]>([]);
  const [loaded, setLoaded] = useState(false);
  const [label, setLabel] = useState("");
  const [busy, setBusy] = useState(false);
  const [revealed, setRevealed] = useState<{ raw: string; prefix: string } | null>(null);
  const [copied, setCopied] = useState(false);

  const load = useCallback(() => api.listKeys().then((r) => setKeys(r.items)).finally(() => setLoaded(true)), []);
  useEffect(() => {
    load().catch((e) => report(false, errorText(e)));
  }, [load]); // eslint-disable-line react-hooks/exhaustive-deps

  async function mint() {
    setBusy(true);
    try {
      const r = await api.mintKey(label || K.defaultLabel);
      setRevealed({ raw: r.rawApiKey, prefix: r.apiKey.keyPrefix });
      setCopied(false);
      setLabel("");
      await load();
    } catch (e) {
      report(false, errorText(e));
    } finally {
      setBusy(false);
    }
  }

  function closeReveal() {
    setRevealed(null); // la clave completa sale de memoria; en adelante solo se muestra su prefijo
    report(true, K.created);
  }

  return (
    <Card title={K.title} actions={<span className="text-xs text-slate-500">{K.hint}</span>}>
      <div className="mb-3 flex gap-2">
        <input value={label} aria-label={K.cols.name} onChange={(e) => setLabel(e.target.value)} placeholder={K.labelPh} className={inputCls} />
        <button type="button" onClick={mint} disabled={busy} className="inline-flex items-center gap-2 whitespace-nowrap rounded-lg bg-slate-900 px-4 text-sm font-semibold text-white disabled:opacity-60">
          {busy && <Spinner />} {K.create}
        </button>
      </div>
      <div className="-mx-4 -mb-4 overflow-x-auto">
        <table className="w-full min-w-[560px] text-sm">
          <thead className="bg-slate-50 text-left text-xs uppercase tracking-wide text-slate-600">
            <tr><th className="px-4 py-2">{K.cols.key}</th><th className="px-4 py-2">{K.cols.name}</th><th className="px-4 py-2">{K.cols.lastUsed}</th><th className="px-4 py-2">{K.cols.status}</th><th /></tr>
          </thead>
          <tbody className="divide-y divide-slate-100">
            {!loaded && [0, 1].map((k) => (
              <tr key={k}><td colSpan={5} className="px-4 py-2.5"><Skeleton className="h-4 w-full" /></td></tr>
            ))}
            {loaded && keys.length === 0 && <tr><td colSpan={5} className="px-4 py-4 text-sm text-slate-500">{K.empty}</td></tr>}
            {keys.map((k) => (
              <tr key={k.id}>
                <td className="px-4 py-2 font-mono text-xs">{maskKey(k.keyPrefix)}</td>
                <td className="px-4 py-2">{k.label}</td>
                <td className="px-4 py-2 text-slate-600">{k.lastUsedAt ? fmtDateTime(k.lastUsedAt) : t.common.never}</td>
                <td className="px-4 py-2">{k.isActive ? <span className="text-emerald-700">{K.active}</span> : <span className="text-slate-500">{K.revoked}</span>}</td>
                <td className="px-4 py-2 text-right">
                  {k.isActive && (
                    <button type="button" onClick={async () => {
                      if (!window.confirm(K.confirmRevoke(k.label))) return;
                      try { await api.revokeKey(k.id); await load(); report(true, K.revokedMsg); } catch (e) { report(false, errorText(e)); }
                    }} className="text-xs text-rose-700 hover:underline">{K.revoke}</button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      <Modal open={!!revealed} onClose={closeReveal} dismissible={false} title={K.saveTitle}>
        {revealed && (
          <div className="space-y-3">
            <Alert tone="warning">{K.onlyOnce}</Alert>
            <div className="flex gap-2">
              <code className="flex-1 select-all overflow-x-auto whitespace-nowrap rounded-lg border border-slate-200 bg-slate-50 px-3 py-2 font-mono text-xs">{revealed.raw}</code>
              <button type="button" onClick={async () => { await navigator.clipboard.writeText(revealed.raw); setCopied(true); }}
                className="rounded-lg bg-indigo-600 px-3 text-xs font-semibold text-white">{copied ? K.copied : K.copy}</button>
            </div>
            <button type="button" onClick={closeReveal} className="w-full rounded-lg bg-slate-900 py-2 text-sm font-semibold text-white">{K.stored}</button>
          </div>
        )}
      </Modal>
    </Card>
  );
}

function Team({ report }: { report: Report }) {
  const { areas, me } = useMe();
  const { t } = useI18n();
  const T = t.settings.team;
  const [users, setUsers] = useState<UserView[]>([]);
  const [loaded, setLoaded] = useState(false);
  const [busy, setBusy] = useState(false);
  const blank = { fullName: "", email: "", role: "SPECIALIST" as Role, areaId: "", temporaryPassword: "" };
  const [form, setForm] = useState(blank);
  const load = useCallback(() => api.team().then((r) => setUsers(r.items)).finally(() => setLoaded(true)), []);
  useEffect(() => {
    load().catch((e) => report(false, errorText(e)));
  }, [load]); // eslint-disable-line react-hooks/exhaustive-deps

  async function invite(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    try {
      await api.invite({ ...form, areaId: form.role === "SPECIALIST" ? form.areaId || areas[0]?.id || "" : "" });
      setForm(blank);
      await load();
      report(true, T.added);
    } catch (err) {
      report(false, errorText(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Card title={T.title} actions={<span className="text-xs text-slate-500">{T.hint}</span>}>
      <div className="mb-4">
        <Alert tone="info" title={T.calloutTitle}>
          <p>{T.calloutBody}</p>
          <div className="mt-2 grid gap-2 sm:grid-cols-2">
            <div className="rounded-md border border-indigo-200 bg-white/70 p-2">
              <span className="rounded bg-indigo-100 px-1.5 py-0.5 text-[11px] font-semibold text-indigo-700">{roleLabel(t, "ADMIN")}</span>
              <p className="mt-1 text-xs">{T.adminAccess}</p>
            </div>
            <div className="rounded-md border border-teal-200 bg-white/70 p-2">
              <span className="rounded bg-teal-100 px-1.5 py-0.5 text-[11px] font-semibold text-teal-700">{roleLabel(t, "SPECIALIST")}</span>
              <p className="mt-1 text-xs">{T.specialistAccess}</p>
            </div>
          </div>
        </Alert>
      </div>
      <div className="-mx-4 overflow-x-auto">
        <table className="w-full min-w-[640px] text-sm">
          <thead className="bg-slate-50 text-left text-xs uppercase tracking-wide text-slate-600">
            <tr><th className="px-4 py-2">{T.cols.name}</th><th className="px-4 py-2">{T.cols.email}</th><th className="px-4 py-2">{T.cols.role}</th><th className="px-4 py-2">{T.cols.lastLogin}</th><th /></tr>
          </thead>
          <tbody className="divide-y divide-slate-100">
            {!loaded && [0, 1].map((k) => (
              <tr key={k}><td colSpan={5} className="px-4 py-2.5"><Skeleton className="h-4 w-full" /></td></tr>
            ))}
            {users.map((u) => (
              <tr key={u.id} className={cx(!u.isActive && "opacity-50")}>
                <td className="px-4 py-2">{u.fullNameMasked} <span className="font-mono text-[11px] text-slate-500">{u.shortId}</span></td>
                <td className="px-4 py-2 font-mono text-xs">{u.emailMasked}</td>
                <td className="px-4 py-2">
                  <span className={cx("rounded px-1.5 py-0.5 text-[11px] font-semibold", u.role === "ADMIN" ? "bg-indigo-100 text-indigo-700" : "bg-teal-100 text-teal-700")}>
                    {roleLabel(t, u.role, u.role === "SPECIALIST" ? u.areaName ?? "—" : undefined)}
                  </span>
                </td>
                <td className="px-4 py-2 text-slate-600">{u.lastLoginAt ? fmtDateTime(u.lastLoginAt) : t.common.never}</td>
                <td className="px-4 py-2 text-right">
                  {u.isActive && u.id !== me?.user.id ? (
                    <button type="button" onClick={async () => {
                      if (!window.confirm(T.confirmDeactivate)) return;
                      try { await api.deactivate(u.id); await load(); report(true, T.deactivated); } catch (e) { report(false, errorText(e)); }
                    }} className="text-xs text-rose-700 hover:underline">{T.deactivate}</button>
                  ) : !u.isActive ? <span className="text-xs text-slate-500">{T.deactivatedTag}</span> : <span className="text-xs text-slate-500">{T.you}</span>}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <form onSubmit={invite} className="mt-4 grid gap-3 rounded-lg border border-dashed border-slate-300 bg-slate-50 p-3 md:grid-cols-6">
        <div className="md:col-span-2"><Field label={T.fullName}><input required placeholder={T.fullNamePh} className={inputCls} value={form.fullName} onChange={(e) => setForm({ ...form, fullName: e.target.value })} /></Field></div>
        <div className="md:col-span-2"><Field label={T.email}><input required type="email" placeholder={T.emailPh} className={inputCls} value={form.email} onChange={(e) => setForm({ ...form, email: e.target.value })} /></Field></div>
        <div className="md:col-span-2"><Field label={T.role}>
          <select className={inputCls} value={form.role} onChange={(e) => setForm({ ...form, role: e.target.value as Role })}>
            <option value="SPECIALIST">{T.roleSpecialistOpt}</option>
            <option value="ADMIN">{T.roleAdminOpt}</option>
          </select></Field></div>
        {form.role === "SPECIALIST" && (
          <div className="md:col-span-3"><Field label={T.area}>
            <select className={inputCls} value={form.areaId || areas[0]?.id || ""} onChange={(e) => setForm({ ...form, areaId: e.target.value })}>
              {areas.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}
            </select></Field></div>
        )}
        <div className={form.role === "SPECIALIST" ? "md:col-span-3" : "md:col-span-6"}>
          <Field label={T.tempPassword} hint={T.tempPasswordHint}>
            <input required type="password" minLength={10} autoComplete="new-password" className={inputCls} value={form.temporaryPassword}
              onChange={(e) => setForm({ ...form, temporaryPassword: e.target.value })} />
          </Field>
        </div>
        <div className="md:col-span-6">
          <button disabled={busy} className="inline-flex items-center gap-2 rounded-lg bg-indigo-600 px-4 py-2 text-sm font-semibold text-white disabled:opacity-60">
            {busy && <Spinner />} {T.addMember}
          </button>
        </div>
      </form>
    </Card>
  );
}

const DEPT_GRID = "grid gap-2 md:grid-cols-[1.3fr_1.35fr_1.1fr_1.5fr_0.75fr_6.5rem] md:items-center";

function Departments({ report }: { report: Report }) {
  const { areas, refreshMe } = useMe();
  const { t } = useI18n();
  const Dp = t.settings.depts;
  const cols = [
    [Dp.cols.name, Dp.cols.nameHint], [Dp.cols.kind, Dp.cols.kindHint], [Dp.cols.lead, Dp.cols.leadHint],
    [Dp.cols.inbox, Dp.cols.inboxHint], [Dp.cols.sla, Dp.cols.slaHint],
  ];
  return (
    <Card title={Dp.title} actions={<span className="text-xs text-slate-500">{Dp.hint}</span>}>
      <div className="mb-3 rounded-lg border border-slate-200 bg-slate-50 px-3 py-2 text-xs text-slate-600">
        <b>{Dp.noteTitle}</b> {Dp.note}
      </div>
      <div aria-hidden="true" className={cx("hidden px-3 pb-1.5 text-[11px] font-semibold uppercase tracking-wide text-slate-600 md:grid", DEPT_GRID)}>
        {cols.map(([label, hint]) => (
          <div key={label}>
            {label}
            <span className="block font-normal normal-case tracking-normal text-slate-500">{hint}</span>
          </div>
        ))}
        <div className="text-right">{Dp.cols.actions}</div>
      </div>
      <div className="space-y-2">
        {areas.map((a) => <AreaRow key={a.id} area={a} onSaved={refreshMe} report={report} />)}
        <AreaRow onSaved={refreshMe} report={report} />
      </div>
    </Card>
  );
}

const AREA_KINDS: AreaKind[] = ["BILLING", "MAINTENANCE", "LEGAL", "GENERAL"];

function AreaRow({ area, onSaved, report }: { area?: DepartmentArea; onSaved: () => Promise<void>; report: Report }) {
  const { t } = useI18n();
  const Dp = t.settings.depts;
  const blank = { name: "", kind: "GENERAL", specialistName: "", specialistEmail: "", slaBusinessDays: 15 };
  const init = area ? { name: area.name, kind: area.kind, specialistName: area.specialistName, specialistEmail: "", slaBusinessDays: area.slaBusinessDays } : blank;
  const [a, setA] = useState(init);
  const [dirty, setDirty] = useState(false);
  const set = (p: Partial<typeof a>) => { setA({ ...a, ...p }); setDirty(true); };

  async function save() {
    try {
      await api.saveArea(area?.id, { ...a, slaBusinessDays: Number(a.slaBusinessDays) });
      setDirty(false);
      setA(area ? { ...a, specialistEmail: "" } : blank);
      await onSaved();
      report(true, area ? Dp.updated : Dp.added);
    } catch (e) {
      report(false, errorText(e));
    }
  }

  const label = (text: string) => <span className="mb-1 block text-[11px] font-medium text-slate-500 md:hidden">{text}</span>;
  return (
    <div className={cx("rounded-lg border p-3", DEPT_GRID, area ? "border-slate-200" : "border-dashed border-slate-300 bg-slate-50")}>
      <div>
        {label(Dp.cols.name)}
        <input className={inputCls} placeholder={Dp.namePh} aria-label={Dp.cols.name} value={a.name} onChange={(e) => set({ name: e.target.value })} />
      </div>
      <div>
        {label(Dp.cols.kind)}
        <select className={inputCls} aria-label={Dp.cols.kind} value={a.kind} onChange={(e) => set({ kind: e.target.value })}>
          {AREA_KINDS.map((k) => <option key={k} value={k}>{areaKindLabel(t, k)}</option>)}
        </select>
      </div>
      <div>
        {label(Dp.cols.lead)}
        <input className={inputCls} placeholder={Dp.leadPh} aria-label={Dp.cols.lead} value={a.specialistName} onChange={(e) => set({ specialistName: e.target.value })} />
      </div>
      <div>
        {label(Dp.cols.inbox)}
        <input className={inputCls} type="email" aria-label={Dp.cols.inbox}
          placeholder={area ? Dp.keepInbox(area.specialistEmailMasked) : Dp.inboxPh}
          value={a.specialistEmail} onChange={(e) => set({ specialistEmail: e.target.value })} />
      </div>
      <div>
        {label(Dp.cols.sla)}
        <input className={inputCls} type="number" min={1} max={30} title={`${Dp.cols.sla} · ${Dp.cols.slaHint}`} aria-label={Dp.cols.sla}
          value={a.slaBusinessDays} onChange={(e) => set({ slaBusinessDays: Number(e.target.value) })} />
      </div>
      <div className="flex justify-end gap-1">
        <button type="button" disabled={!dirty} onClick={save} className="rounded-md bg-indigo-600 px-3 py-2 text-sm font-semibold text-white disabled:opacity-40">{area ? t.common.save : t.common.add}</button>
        {area && (
          <button type="button" onClick={async () => {
            if (!window.confirm(Dp.confirmDelete(area.name))) return;
            try { await api.deleteArea(area.id); await onSaved(); report(true, Dp.deleted); } catch (e) { report(false, errorText(e)); }
          }} className="rounded-md px-2 text-sm text-rose-700 hover:bg-rose-50" aria-label={Dp.deleteLabel}>✕</button>
        )}
      </div>
      {area && <AreaKpis area={area} onSaved={onSaved} report={report} />}
    </div>
  );
}

const KPI_CATALOG: KpiMetric[] = ["deadline_compliance", "resolution_time", "pending_backlog", "objection_rate", "reopened_cases", "pii_redaction_events"];

/** Which catalog KPIs this department shows in Analytics (stored per department). */
function AreaKpis({ area, onSaved, report }: { area: DepartmentArea; onSaved: () => Promise<void>; report: Report }) {
  const { t } = useI18n();
  const C = t.analytics.config;
  const initial = area.activeKpis ?? KPI_CATALOG;
  const [active, setActive] = useState<KpiMetric[]>(initial);
  const [saving, setSaving] = useState(false);
  const dirty = active.length !== initial.length || active.some((m) => !initial.includes(m));
  const toggle = (m: KpiMetric) => setActive((cur) => (cur.includes(m) ? cur.filter((x) => x !== m) : KPI_CATALOG.filter((x) => x === m || cur.includes(x))));

  async function save() {
    setSaving(true);
    try {
      await api.saveAreaKpis(area.id, active);
      await onSaved();
      report(true, C.saved(area.name));
    } catch (e) {
      report(false, errorText(e));
    } finally {
      setSaving(false);
    }
  }

  return (
    <div className="flex flex-wrap items-center gap-2 border-t border-slate-100 pt-2 md:col-span-full">
      <span className="text-[11px] font-semibold uppercase tracking-wide text-slate-500" title={C.hint}>
        {C.label} <span className="font-normal normal-case tracking-normal">· {C.count(active.length, KPI_CATALOG.length)}</span>
      </span>
      <div role="group" aria-label={`${C.label}: ${area.name}`} className="flex flex-wrap gap-1.5">
        {KPI_CATALOG.map((m) => {
          const on = active.includes(m);
          return (
            <button key={m} type="button" aria-pressed={on} onClick={() => toggle(m)} title={t.analytics.defs[m]}
              className={cx("rounded-full border px-2.5 py-0.5 text-xs", on ? "border-indigo-200 bg-indigo-50 text-indigo-700" : "border-slate-200 bg-white text-slate-500 line-through")}>
              {t.analytics.metrics[m]}
            </button>
          );
        })}
      </div>
      {dirty && (
        <button type="button" disabled={saving} onClick={save}
          className="ml-auto rounded-md border border-indigo-200 px-2.5 py-1 text-xs font-semibold text-indigo-700 hover:bg-indigo-50 disabled:opacity-40">
          {C.save}
        </button>
      )}
    </div>
  );
}

const PACK_TONE: Record<CountryPack["status"], string> = {
  approved: "bg-emerald-100 text-emerald-800",
  under_review: "bg-amber-100 text-amber-800",
  draft: "bg-slate-100 text-slate-600",
};

/** Read-only view of the platform-governed Country Pack catalog. */
function Jurisdictions() {
  const { t, lang } = useI18n();
  const J = t.jurisdiction;
  const [cat, setCat] = useState<JurisdictionCatalog | null>(null);
  const [error, setError] = useState(false);
  useEffect(() => {
    api.jurisdictions().then(setCat, () => setError(true));
  }, []);
  const active = cat?.packs.find((p) => p.pack_id === cat.activePackId);
  const others = cat?.packs.filter((p) => p.pack_id !== cat.activePackId) ?? [];
  const summary = (p: CountryPack) => (lang === "en" && p.summary_en ? p.summary_en : p.summary);

  return (
    <Card title={J.title} actions={<span className="text-xs text-slate-500">{J.hint}</span>}>
      <p className="mb-3 text-sm text-slate-600">{J.intro}</p>
      {error && <Alert>{J.loadError}</Alert>}
      {!cat && !error && <Skeleton className="h-40 rounded-lg" />}
      {active && (
        <div className="space-y-4 rounded-lg border border-emerald-200 p-4">
          <div className="flex flex-wrap items-center gap-2">
            <span className="font-mono text-sm font-semibold text-slate-900">{active.pack_id}</span>
            <span className="text-sm text-slate-700">{active.country_name} · {active.language} · {J.version(active.version)}</span>
            <span className={cx("rounded-full px-2 py-0.5 text-xs font-semibold", PACK_TONE[active.status])}>{J.statuses[active.status]}</span>
            <span className="rounded-full bg-indigo-50 px-2 py-0.5 text-xs font-semibold text-indigo-700">{J.active}</span>
          </div>
          <p className="text-sm text-slate-600">{summary(active)}</p>

          <div>
            <h3 className="mb-1 text-xs font-semibold uppercase tracking-wide text-slate-500">{J.governance}</h3>
            <div className="grid gap-2 md:grid-cols-3">
              <CheckBadge label={J.technical} c={active.governance.technical_validation} />
              <CheckBadge label={J.legal} c={active.governance.legal_validation} />
              <div className="rounded-md border border-slate-200 px-3 py-2 text-xs">
                <div className="font-semibold text-slate-700">{J.approvedBy}</div>
                <div className="text-slate-600">{active.governance.approved_by ?? "—"}</div>
                <div className="text-slate-500">{active.governance.approved_on}</div>
              </div>
            </div>
          </div>

          <div>
            <h3 className="mb-1 text-xs font-semibold uppercase tracking-wide text-slate-500">{J.procedures}</h3>
            <div className="-mx-4 overflow-x-auto">
              <table className="w-full min-w-[44rem] text-sm">
                <thead className="border-y border-slate-100 bg-slate-50 text-left text-[11px] font-semibold uppercase tracking-wide text-slate-600">
                  <tr><th scope="col" className="px-4 py-1.5">{J.procCols.name}</th><th scope="col" className="px-3 py-1.5">{J.procCols.term}</th><th scope="col" className="px-3 py-1.5">{J.procCols.basis}</th><th scope="col" className="px-3 py-1.5">{J.procCols.ai}</th></tr>
                </thead>
                <tbody className="divide-y divide-slate-100">
                  {active.procedures.map((p) => (
                    <tr key={p.id}>
                      <th scope="row" className="px-4 py-2 text-left font-medium text-slate-800">
                        {lang === "en" && p.name_en ? p.name_en : p.name}
                        <span className="block font-mono text-[10px] font-normal text-slate-500">{p.id}</span>
                      </th>
                      <td className="whitespace-nowrap px-3 py-2 text-slate-700" title={p.term_note}>
                        {t.analytics.termDays(p.statutory_business_days)}
                        {p.max_extension_business_days ? <span className="block text-[11px] text-slate-500">{J.extension(p.max_extension_business_days)}</span> : null}
                      </td>
                      <td className="px-3 py-2 text-xs text-slate-600">{p.legal_basis}</td>
                      <td className="px-3 py-2 text-xs text-slate-600">{J.aiModes[p.ai_assignment.mode]}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </div>

          <div>
            <h3 className="mb-1 text-xs font-semibold uppercase tracking-wide text-slate-500">{J.sources}</h3>
            <ul className="space-y-1.5">
              {active.legal_sources.map((s) => (
                <li key={s.reference_url} className="flex flex-wrap items-center gap-x-2 gap-y-0.5 text-sm">
                  <a href={s.reference_url} target="_blank" rel="noopener noreferrer" className="text-indigo-700 underline-offset-2 hover:underline" title={J.openSource}>{s.name}</a>
                  {s.articles && s.articles.length > 0 && <span className="text-xs text-slate-500">({s.articles.join(", ")})</span>}
                  <span className={cx("rounded-full px-2 py-0.5 text-[11px]", s.verified ? "bg-emerald-50 text-emerald-700" : "bg-slate-100 text-slate-500")}>
                    {s.verified ? J.verified(s.reviewed_by ?? "", s.verified_on ?? "") : J.unverified}
                  </span>
                </li>
              ))}
            </ul>
          </div>
        </div>
      )}

      {others.length > 0 && (
        <div className="mt-4 grid gap-3 md:grid-cols-2">
          {others.map((p) => (
            <div key={p.pack_id} className="rounded-lg border border-dashed border-slate-300 bg-slate-50 p-3">
              <div className="flex flex-wrap items-center gap-2">
                <span className="font-mono text-sm font-semibold text-slate-700">{p.pack_id}</span>
                <span className="text-xs text-slate-600">{p.country_name} · {J.version(p.version)}</span>
                <span className={cx("rounded-full px-2 py-0.5 text-[11px] font-semibold", PACK_TONE[p.status])}>{J.statuses[p.status]}</span>
                <span className="rounded-full bg-white px-2 py-0.5 text-[11px] font-semibold text-slate-500 ring-1 ring-slate-200">{J.comingSoon}</span>
              </div>
              <p className="mt-1 text-xs text-slate-600">{summary(p)}</p>
              <p className="mt-1 text-[11px] text-slate-500">{J.notActivatable}</p>
            </div>
          ))}
        </div>
      )}

      <div className="mt-4 rounded-lg border border-indigo-100 bg-indigo-50/50 p-3 text-sm">
        <h3 className="font-semibold text-indigo-900">{J.contributeTitle}</h3>
        <ol className="mt-1 list-decimal space-y-0.5 pl-5 text-xs text-slate-700">
          {J.contributeSteps.map((step) => <li key={step}>{step}</li>)}
        </ol>
        <p className="mt-2 text-xs text-slate-700">{J.contributeCta}</p>
        <p className="mt-1 text-[11px] text-slate-500">{J.disclaimer}</p>
      </div>
    </Card>
  );
}

function CheckBadge({ label, c }: { label: string; c: PackCheck }) {
  const { t } = useI18n();
  const passed = c.status === "passed";
  return (
    <div className={cx("rounded-md border px-3 py-2 text-xs", passed ? "border-emerald-200 bg-emerald-50/50" : "border-amber-200 bg-amber-50/50")}>
      <div className="font-semibold text-slate-700">
        {label}: <span className={passed ? "text-emerald-700" : "text-amber-700"}>{t.jurisdiction.checks[c.status]}</span>
      </div>
      {c.by && <div className="text-slate-600">{c.by}{c.on ? ` · ${c.on}` : ""}</div>}
      {c.notes && <div className="mt-0.5 text-slate-500">{c.notes}</div>}
    </div>
  );
}

function McpIntegration({ report }: { report: Report }) {
  const { me, refreshMe } = useMe();
  const { t: tr } = useI18n();
  const M = tr.settings.mcp;
  const t = me?.tenant;
  const [url, setUrl] = useState("");
  const [busy, setBusy] = useState(false);

  async function save(body: { mcpEndpointUrl?: string; autoTopUpEnabled: boolean }, ok: string) {
    setBusy(true);
    try {
      await api.saveSettings(body);
      setUrl("");
      await refreshMe();
      report(true, ok);
    } catch (e) {
      report(false, errorText(e));
    } finally {
      setBusy(false);
    }
  }
  if (!t) return null;
  return (
    <Card title={M.title}>
      <p className="text-sm text-slate-600">{M.intro}</p>
      <div className="mt-3 flex flex-wrap items-center gap-2 text-sm">
        <span className="text-slate-600">{M.current}</span>
        {t.mcpConfigured
          ? <span className="rounded-md bg-emerald-50 px-2 py-0.5 font-mono text-xs text-emerald-800">{t.mcpEndpointMasked}</span>
          : <span className="rounded-md bg-slate-100 px-2 py-0.5 text-xs text-slate-700">{M.demo}</span>}
        {t.mcpConfigured && (
          <button type="button" disabled={busy} onClick={() => save({ mcpEndpointUrl: "", autoTopUpEnabled: t.autoTopUpEnabled }, M.disconnected)}
            className="text-xs text-rose-700 hover:underline">{M.disconnect}</button>
        )}
      </div>
      <div className="mt-3 flex gap-2">
        <input value={url} onChange={(e) => setUrl(e.target.value)} placeholder="https://integraciones.tu-empresa.co/mcp" className={inputCls} aria-label={M.urlLabel} />
        <button type="button" disabled={busy || !url.trim()} onClick={() => save({ mcpEndpointUrl: url.trim(), autoTopUpEnabled: t.autoTopUpEnabled }, M.saved)}
          className="inline-flex items-center gap-2 whitespace-nowrap rounded-lg bg-slate-900 px-4 text-sm font-semibold text-white disabled:opacity-50">
          {busy && <Spinner />} {t.mcpConfigured ? M.replace : M.connect}
        </button>
      </div>
      <p className="mt-1 text-xs text-slate-500">{M.urlNote}</p>
      <label className="mt-4 flex items-center gap-2 text-sm">
        <input type="checkbox" checked={t.autoTopUpEnabled} disabled={busy}
          onChange={(e) => save({ autoTopUpEnabled: e.target.checked }, M.prefSaved)} />
        {M.autoTopUp}
      </label>
      <details className="mt-4 rounded-lg border border-slate-200 bg-slate-50 p-3 text-sm">
        <summary className="cursor-pointer font-medium text-slate-700">{M.advanced}</summary>
        <div className="mt-3 space-y-2 text-xs text-slate-600">
          <p>{M.advancedIntro}</p>
          <ul className="list-disc pl-5 font-mono">
            <li>consultar_estado_cartera(customerId)</li>
            <li>verificar_garantia_inmueble(customerId, componente)</li>
            <li>calcular_ajuste_tarifa(customerId, periodo, montoCOP, motivo)</li>
            <li>calcular_dias_habiles_co(fechaRadicacion, diasHabiles, tipoPeticion)</li>
          </ul>
          <p>{M.advancedNote}</p>
        </div>
      </details>
    </Card>
  );
}

function AuditLog({ tick }: { tick: number }) {
  const { t } = useI18n();
  const Au = t.settings.audit;
  const [items, setItems] = useState<AuditEntry[]>([]);
  const [loaded, setLoaded] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  useEffect(() => {
    api.audit().then((r) => { setItems(r.items); setErr(null); }, (e) => setErr(errorText(e))).finally(() => setLoaded(true));
  }, [tick]);
  return (
    <Card title={Au.title} actions={<span className="text-xs text-slate-500">{Au.hint}</span>}>
      {err && <Alert>{err}</Alert>}
      <div className="-mx-4 -mb-4 overflow-x-auto">
        <table className="w-full min-w-[720px] text-sm">
          <thead className="bg-slate-50 text-left text-xs uppercase tracking-wide text-slate-600">
            <tr><th className="px-4 py-2">{Au.cols.date}</th><th className="px-4 py-2">{Au.cols.action}</th><th className="px-4 py-2">{Au.cols.user}</th><th className="px-4 py-2">{Au.cols.resource}</th><th className="px-4 py-2">{Au.cols.source}</th></tr>
          </thead>
          <tbody className="divide-y divide-slate-100">
            {!loaded && [0, 1, 2].map((k) => (
              <tr key={k}><td colSpan={5} className="px-4 py-2.5"><Skeleton className="h-4 w-full" /></td></tr>
            ))}
            {items.map((a) => (
              <tr key={a.id}>
                <td className="whitespace-nowrap px-4 py-2 text-slate-600">{fmtDateTime(a.timestamp)}</td>
                <td className="px-4 py-2 font-medium text-slate-800">
                  {Au.actions[a.action] ?? a.action}
                  {a.reason && <span className="block text-xs font-normal text-slate-500">{a.reason}</span>}
                </td>
                <td className="px-4 py-2 font-mono text-xs">{a.actorMaskedEmail || a.actorUserId}</td>
                <td className="max-w-[14rem] truncate px-4 py-2 font-mono text-[11px] text-slate-500" title={a.targetResourceId}>{a.targetResourceId}</td>
                <td className="px-4 py-2 text-xs text-slate-500">{a.ipOrSource}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </Card>
  );
}

function DangerZone({ report }: { report: Report }) {
  const { me, refreshMe } = useMe();
  const { t: tr } = useI18n();
  const Z = tr.settings.danger;
  const router = useRouter();
  const [modal, setModal] = useState<"cancel" | "delete" | null>(null);
  const [confirm, setConfirm] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const t = me?.tenant;
  if (!t) return null;
  const canceled = t.accountStatus === "CANCELED";
  const digits = (s: string) => s.replace(/\D/g, "");
  const matches = confirm.trim() === "DELETE" || (!!t.nitOrTaxId && digits(confirm).length >= 6 && digits(confirm) === digits(t.nitOrTaxId));

  async function cancelService() {
    setBusy(true);
    setErr(null);
    try {
      const r = await api.cancelService();
      await refreshMe();
      setModal(null);
      report(true, Z.canceledMsg(r.apiKeysRevoked));
    } catch (e) {
      setErr(errorText(e));
    } finally {
      setBusy(false);
    }
  }

  async function deleteAccount() {
    setBusy(true);
    setErr(null);
    try {
      await api.deleteAccount(confirm.trim());
      window.sessionStorage.setItem("pqr.accountDeleted", "1");
      await authApi.signOut().catch(() => session.clear());
      router.replace("/");
    } catch (e) {
      setErr(errorText(e));
      setBusy(false);
    }
  }

  return (
    <section className="rounded-xl border border-rose-200 bg-white shadow-sm">
      <div className="border-b border-rose-100 px-4 py-2.5">
        <h2 className="text-sm font-semibold text-rose-700">{Z.title}</h2>
      </div>
      <div className="divide-y divide-slate-100">
        <div className="flex flex-wrap items-center justify-between gap-3 p-4">
          <div className="max-w-2xl">
            <p className="font-medium text-slate-900">{Z.cancelTitle}</p>
            <p className="text-sm text-slate-600">{Z.cancelBody}</p>
          </div>
          <button type="button" disabled={canceled} onClick={() => { setErr(null); setModal("cancel"); }}
            className="rounded-lg border border-rose-300 px-4 py-2 text-sm font-semibold text-rose-700 hover:bg-rose-50 disabled:opacity-50">
            {canceled ? Z.canceled : Z.cancelTitle}
          </button>
        </div>
        <div className="flex flex-wrap items-center justify-between gap-3 p-4">
          <div className="max-w-2xl">
            <p className="font-medium text-slate-900">{Z.deleteTitle}</p>
            <p className="text-sm text-slate-600">{Z.deleteBody}</p>
          </div>
          <button type="button" onClick={() => { setErr(null); setConfirm(""); setModal("delete"); }}
            className="rounded-lg bg-rose-600 px-4 py-2 text-sm font-semibold text-white hover:bg-rose-700">
            {Z.deleteAccount}
          </button>
        </div>
      </div>

      <Modal open={modal === "cancel"} onClose={() => !busy && setModal(null)} title={Z.cancelModal}>
        <ul className="list-disc space-y-1 pl-5 text-sm text-slate-600">
          {Z.cancelBullets.map((b) => <li key={b}>{b}</li>)}
        </ul>
        {err && <div className="mt-3"><Alert>{err}</Alert></div>}
        <div className="mt-5 flex justify-end gap-2">
          <button type="button" onClick={() => setModal(null)} disabled={busy} className="rounded-md border border-slate-300 px-3 py-2 text-sm">{Z.keep}</button>
          <button type="button" onClick={cancelService} disabled={busy} className="inline-flex items-center gap-2 rounded-md bg-rose-600 px-4 py-2 text-sm font-semibold text-white disabled:opacity-60">
            {busy && <Spinner />} {Z.cancelTitle}
          </button>
        </div>
      </Modal>

      <Modal open={modal === "delete"} onClose={() => !busy && setModal(null)} title={Z.deleteModal} dismissible={!busy}>
        <div className="space-y-3">
          <Alert tone="warning">
            {Z.deleteWarnA}<b>{t.companyName}</b>{Z.deleteWarnB}
          </Alert>
          <Field label={Z.confirmLabel(t.nitOrTaxId ?? "—")}>
            <input autoFocus value={confirm} onChange={(e) => setConfirm(e.target.value)} className={inputCls} autoComplete="off" aria-label={Z.confirmAria} />
          </Field>
          {err && <Alert>{err}</Alert>}
          <div className="flex justify-end gap-2">
            <button type="button" onClick={() => setModal(null)} disabled={busy} className="rounded-md border border-slate-300 px-3 py-2 text-sm">{tr.common.cancel}</button>
            <button type="button" onClick={deleteAccount} disabled={!matches || busy}
              className="inline-flex items-center gap-2 rounded-md bg-rose-600 px-4 py-2 text-sm font-semibold text-white disabled:opacity-40">
              {busy ? <><Spinner /> {Z.deleting}</> : Z.deleteAll}
            </button>
          </div>
        </div>
      </Modal>
    </section>
  );
}
