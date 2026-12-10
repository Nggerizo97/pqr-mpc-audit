"use client";

import { useCallback, useEffect, useState } from "react";
import { useRouter } from "next/navigation";
import { AppShell, Card, Modal, useMe } from "@/components/AppShell";
import { Alert, Field, inputCls, Spinner } from "@/components/ui";
import { api, authApi, errorText, session } from "@/lib/api";
import type { ApiKey, AuditAction, AuditEntry, DepartmentArea, Role, UserView } from "@/lib/types";
import { cx, fmtDateTime, maskKey } from "@/lib/format";

export default function SettingsPage() {
  return (
    <AppShell adminOnly>
      <Settings />
    </AppShell>
  );
}

type Report = (ok: boolean, t: string) => void;

function Settings() {
  const [msg, setMsg] = useState<{ ok: boolean; t: string } | null>(null);
  const [auditTick, setAuditTick] = useState(0);
  const report: Report = (ok, t) => {
    setMsg({ ok, t });
    setAuditTick((n) => n + 1);
  };
  return (
    <div className="space-y-4">
      <div>
        <h1 className="text-xl font-semibold text-slate-900">Workspace settings</h1>
        <p className="text-sm text-slate-500">Visible to administrators only. Every change is recorded in the activity log.</p>
      </div>
      {msg && <Alert tone={msg.ok ? "success" : "error"} onClose={() => setMsg(null)}>{msg.t}</Alert>}
      <ApiKeys report={report} />
      <Team report={report} />
      <Departments report={report} />
      <McpIntegration report={report} />
      <AuditLog tick={auditTick} />
      <DangerZone report={report} />
    </div>
  );
}

function ApiKeys({ report }: { report: Report }) {
  const [keys, setKeys] = useState<ApiKey[]>([]);
  const [label, setLabel] = useState("");
  const [busy, setBusy] = useState(false);
  const [revealed, setRevealed] = useState<{ raw: string; prefix: string } | null>(null);
  const [copied, setCopied] = useState(false);

  const load = useCallback(() => api.listKeys().then((r) => setKeys(r.items)), []);
  useEffect(() => {
    load().catch((e) => report(false, errorText(e)));
  }, [load]); // eslint-disable-line react-hooks/exhaustive-deps

  async function mint() {
    setBusy(true);
    try {
      const r = await api.mintKey(label || "Integración");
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
    setRevealed(null); // the raw key leaves memory; only the prefix is ever shown again
    report(true, "API key created. Only its prefix is shown from now on.");
  }

  return (
    <Card title="API keys" actions={<span className="text-xs text-slate-500">Used by your systems to send PQRs</span>}>
      <div className="mb-3 flex gap-2">
        <input value={label} onChange={(e) => setLabel(e.target.value)} placeholder="Key name (e.g. Website form, Zendesk)" className={inputCls} />
        <button onClick={mint} disabled={busy} className="inline-flex items-center gap-2 whitespace-nowrap rounded-lg bg-slate-900 px-4 text-sm font-semibold text-white disabled:opacity-60">
          {busy && <Spinner />} Create key
        </button>
      </div>
      <div className="-mx-4 -mb-4 overflow-x-auto">
        <table className="w-full min-w-[560px] text-sm">
          <thead className="bg-slate-50 text-left text-xs uppercase tracking-wide text-slate-500">
            <tr><th className="px-4 py-2">Key</th><th className="px-4 py-2">Name</th><th className="px-4 py-2">Last used</th><th className="px-4 py-2">Status</th><th /></tr>
          </thead>
          <tbody className="divide-y divide-slate-100">
            {keys.length === 0 && <tr><td colSpan={5} className="px-4 py-4 text-sm text-slate-500">No keys yet. Create one to connect your intake channels.</td></tr>}
            {keys.map((k) => (
              <tr key={k.id}>
                <td className="px-4 py-2 font-mono text-xs">{maskKey(k.keyPrefix)}</td>
                <td className="px-4 py-2">{k.label}</td>
                <td className="px-4 py-2 text-slate-500">{k.lastUsedAt ? fmtDateTime(k.lastUsedAt) : "Never"}</td>
                <td className="px-4 py-2">{k.isActive ? <span className="text-emerald-700">Active</span> : <span className="text-slate-400">Revoked</span>}</td>
                <td className="px-4 py-2 text-right">
                  {k.isActive && (
                    <button onClick={async () => {
                      if (!window.confirm(`Revoke ${k.label}? Systems using it will stop working immediately.`)) return;
                      try { await api.revokeKey(k.id); await load(); report(true, "API key revoked."); } catch (e) { report(false, errorText(e)); }
                    }} className="text-xs text-rose-600 hover:underline">Revoke</button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      <Modal open={!!revealed} onClose={closeReveal} dismissible={false} title="Save your new API key">
        {revealed && (
          <div className="space-y-3">
            <Alert tone="warning">This is the only time the full key is shown. Store it in your secrets manager now.</Alert>
            <div className="flex gap-2">
              <code className="flex-1 select-all overflow-x-auto whitespace-nowrap rounded-lg border border-slate-200 bg-slate-50 px-3 py-2 font-mono text-xs">{revealed.raw}</code>
              <button onClick={async () => { await navigator.clipboard.writeText(revealed.raw); setCopied(true); }}
                className="rounded-lg bg-indigo-600 px-3 text-xs font-semibold text-white">{copied ? "Copied" : "Copy"}</button>
            </div>
            <button onClick={closeReveal} className="w-full rounded-lg bg-slate-900 py-2 text-sm font-semibold text-white">I&apos;ve stored it safely</button>
          </div>
        )}
      </Modal>
    </Card>
  );
}

function Team({ report }: { report: Report }) {
  const { areas, me } = useMe();
  const [users, setUsers] = useState<UserView[]>([]);
  const [busy, setBusy] = useState(false);
  const blank = { fullName: "", email: "", role: "SPECIALIST" as Role, areaId: "", temporaryPassword: "" };
  const [form, setForm] = useState(blank);
  const load = useCallback(() => api.team().then((r) => setUsers(r.items)), []);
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
      report(true, "Teammate added. Share the temporary password through a secure channel; they set their own at first sign-in.");
    } catch (err) {
      report(false, errorText(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Card title="Team & roles" actions={<span className="text-xs text-slate-500">Specialists only see PQRs routed to their department</span>}>
      <div className="-mx-4 overflow-x-auto">
        <table className="w-full min-w-[640px] text-sm">
          <thead className="bg-slate-50 text-left text-xs uppercase tracking-wide text-slate-500">
            <tr><th className="px-4 py-2">Name</th><th className="px-4 py-2">Email</th><th className="px-4 py-2">Role</th><th className="px-4 py-2">Last sign-in</th><th /></tr>
          </thead>
          <tbody className="divide-y divide-slate-100">
            {users.map((u) => (
              <tr key={u.id} className={cx(!u.isActive && "opacity-50")}>
                <td className="px-4 py-2">{u.fullNameMasked} <span className="font-mono text-[11px] text-slate-400">{u.shortId}</span></td>
                <td className="px-4 py-2 font-mono text-xs">{u.emailMasked}</td>
                <td className="px-4 py-2">
                  <span className={cx("rounded px-1.5 py-0.5 text-[11px] font-semibold", u.role === "ADMIN" ? "bg-indigo-100 text-indigo-700" : "bg-teal-100 text-teal-700")}>
                    {u.role === "ADMIN" ? "Admin" : `Specialist · ${u.areaName ?? "—"}`}
                  </span>
                </td>
                <td className="px-4 py-2 text-slate-500">{u.lastLoginAt ? fmtDateTime(u.lastLoginAt) : "Never"}</td>
                <td className="px-4 py-2 text-right">
                  {u.isActive && u.id !== me?.user.id ? (
                    <button onClick={async () => {
                      if (!window.confirm("Deactivate this user? They lose access immediately.")) return;
                      try { await api.deactivate(u.id); await load(); report(true, "User deactivated."); } catch (e) { report(false, errorText(e)); }
                    }} className="text-xs text-rose-600 hover:underline">Deactivate</button>
                  ) : !u.isActive ? <span className="text-xs text-slate-400">Deactivated</span> : <span className="text-xs text-slate-400">You</span>}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <form onSubmit={invite} className="mt-4 grid gap-3 rounded-lg border border-dashed border-slate-300 bg-slate-50 p-3 md:grid-cols-6">
        <div className="md:col-span-2"><Field label="Full name"><input required className={inputCls} value={form.fullName} onChange={(e) => setForm({ ...form, fullName: e.target.value })} /></Field></div>
        <div className="md:col-span-2"><Field label="Work email"><input required type="email" className={inputCls} value={form.email} onChange={(e) => setForm({ ...form, email: e.target.value })} /></Field></div>
        <div className="md:col-span-2"><Field label="Role">
          <select className={inputCls} value={form.role} onChange={(e) => setForm({ ...form, role: e.target.value as Role })}>
            <option value="SPECIALIST">Specialist (one department)</option><option value="ADMIN">Administrator</option>
          </select></Field></div>
        {form.role === "SPECIALIST" && (
          <div className="md:col-span-3"><Field label="Department">
            <select className={inputCls} value={form.areaId || areas[0]?.id || ""} onChange={(e) => setForm({ ...form, areaId: e.target.value })}>
              {areas.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}
            </select></Field></div>
        )}
        <div className={form.role === "SPECIALIST" ? "md:col-span-3" : "md:col-span-6"}>
          <Field label="Temporary password" hint="10+ characters. They will be asked to change it at first sign-in.">
            <input required type="password" minLength={10} autoComplete="new-password" className={inputCls} value={form.temporaryPassword}
              onChange={(e) => setForm({ ...form, temporaryPassword: e.target.value })} />
          </Field>
        </div>
        <div className="md:col-span-6">
          <button disabled={busy} className="inline-flex items-center gap-2 rounded-lg bg-indigo-600 px-4 py-2 text-sm font-semibold text-white disabled:opacity-60">
            {busy && <Spinner />} Add teammate
          </button>
        </div>
      </form>
    </Card>
  );
}

function Departments({ report }: { report: Report }) {
  const { areas, refreshMe } = useMe();
  return (
    <Card title="Departments" actions={<span className="text-xs text-slate-500">Routing targets and their internal SLA</span>}>
      <div className="space-y-2">
        {areas.map((a) => <AreaRow key={a.id} area={a} onSaved={refreshMe} report={report} />)}
        <AreaRow onSaved={refreshMe} report={report} />
      </div>
    </Card>
  );
}

function AreaRow({ area, onSaved, report }: { area?: DepartmentArea; onSaved: () => Promise<void>; report: Report }) {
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
      report(true, area ? "Department updated." : "Department added.");
    } catch (e) {
      report(false, errorText(e));
    }
  }

  return (
    <div className={cx("grid gap-2 rounded-lg border p-3 md:grid-cols-[1.4fr_0.9fr_1.2fr_1.5fr_0.6fr_auto]", area ? "border-slate-200" : "border-dashed border-slate-300 bg-slate-50")}>
      <input className={inputCls} placeholder="Department name" aria-label="Department name" value={a.name} onChange={(e) => set({ name: e.target.value })} />
      <select className={inputCls} aria-label="Type" value={a.kind} onChange={(e) => set({ kind: e.target.value })}>
        <option value="BILLING">Billing</option><option value="MAINTENANCE">Maintenance</option><option value="LEGAL">Legal</option><option value="GENERAL">General</option>
      </select>
      <input className={inputCls} placeholder="Contact name" aria-label="Contact name" value={a.specialistName} onChange={(e) => set({ specialistName: e.target.value })} />
      <input className={inputCls} type="email" aria-label="Notification email"
        placeholder={area ? `${area.specialistEmailMasked} (leave blank to keep)` : "notifications@empresa.co"}
        value={a.specialistEmail} onChange={(e) => set({ specialistEmail: e.target.value })} />
      <input className={inputCls} type="number" min={1} max={30} title="Internal SLA (business days)" aria-label="Internal SLA in business days"
        value={a.slaBusinessDays} onChange={(e) => set({ slaBusinessDays: Number(e.target.value) })} />
      <div className="flex gap-1">
        <button disabled={!dirty} onClick={save} className="rounded-md bg-indigo-600 px-3 text-sm font-semibold text-white disabled:opacity-40">{area ? "Save" : "Add"}</button>
        {area && (
          <button onClick={async () => {
            if (!window.confirm(`Delete ${area.name}?`)) return;
            try { await api.deleteArea(area.id); await onSaved(); report(true, "Department deleted."); } catch (e) { report(false, errorText(e)); }
          }} className="rounded-md px-2 text-sm text-rose-600 hover:bg-rose-50" aria-label="Delete">✕</button>
        )}
      </div>
    </div>
  );
}

function McpIntegration({ report }: { report: Report }) {
  const { me, refreshMe } = useMe();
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
    <Card title="Back-office integration">
      <p className="text-sm text-slate-600">
        Connect your billing, warranty and property systems so every PQR is investigated automatically before a specialist opens it.
      </p>
      <div className="mt-3 flex flex-wrap items-center gap-2 text-sm">
        <span className="text-slate-500">Current connection:</span>
        {t.mcpConfigured
          ? <span className="rounded-md bg-emerald-50 px-2 py-0.5 font-mono text-xs text-emerald-800">🔒 {t.mcpEndpointMasked}</span>
          : <span className="rounded-md bg-slate-100 px-2 py-0.5 text-xs text-slate-700">Built-in demo data (no system connected)</span>}
        {t.mcpConfigured && (
          <button disabled={busy} onClick={() => save({ mcpEndpointUrl: "", autoTopUpEnabled: t.autoTopUpEnabled }, "Disconnected. Using built-in demo data.")}
            className="text-xs text-rose-600 hover:underline">Disconnect</button>
        )}
      </div>
      <div className="mt-3 flex gap-2">
        <input value={url} onChange={(e) => setUrl(e.target.value)} placeholder="https://integrations.your-company.co/mcp" className={inputCls} aria-label="Integration URL" />
        <button disabled={busy || !url.trim()} onClick={() => save({ mcpEndpointUrl: url.trim(), autoTopUpEnabled: t.autoTopUpEnabled }, "Integration URL saved and encrypted.")}
          className="inline-flex items-center gap-2 whitespace-nowrap rounded-lg bg-slate-900 px-4 text-sm font-semibold text-white disabled:opacity-50">
          {busy && <Spinner />} {t.mcpConfigured ? "Replace" : "Connect"}
        </button>
      </div>
      <p className="mt-1 text-xs text-slate-500">The URL is encrypted at rest and only shown masked. HTTPS is required.</p>
      <label className="mt-4 flex items-center gap-2 text-sm">
        <input type="checkbox" checked={t.autoTopUpEnabled} disabled={busy}
          onChange={(e) => save({ autoTopUpEnabled: e.target.checked }, "Preference saved.")} />
        Notify me to top up automatically when credits run low
      </label>
      <details className="mt-4 rounded-lg border border-slate-200 bg-slate-50 p-3 text-sm">
        <summary className="cursor-pointer font-medium text-slate-700">Advanced technical reference</summary>
        <div className="mt-3 space-y-2 text-xs text-slate-600">
          <p>Your integration endpoint must speak the Model Context Protocol (JSON-RPC 2.0 over HTTPS) and expose these read-only tools:</p>
          <ul className="list-disc pl-5 font-mono">
            <li>consultar_estado_cartera(customerId)</li>
            <li>verificar_garantia_inmueble(customerId, componente)</li>
            <li>calcular_ajuste_tarifa(customerId, periodo, montoCOP, motivo)</li>
            <li>calcular_dias_habiles_co(fechaRadicacion, diasHabiles)</li>
          </ul>
          <p>Each call identifies your workspace with a tenant-binding header set by our servers (never by the AI). Requests to private or internal network addresses are blocked.</p>
        </div>
      </details>
    </Card>
  );
}

const actionLabel: Record<AuditAction, string> = {
  USER_LOGIN: "Signed in", WORKSPACE_CREATED: "Workspace created", USER_INVITED: "Teammate added", USER_DEACTIVATED: "Teammate deactivated",
  API_KEY_MINTED: "API key created", API_KEY_REVOKED: "API key revoked", MCP_URL_UPDATED: "Integration URL changed",
  AREA_CHANGED: "Department changed", PQR_APPROVED: "PQR approved & sent", CREDITS_TOPPED_UP: "Credits purchased",
  SERVICE_CANCELED: "Service canceled", ACCOUNT_DELETED: "Account deleted", PASSWORD_RESET: "Password reset",
  CLARIFICATION_REQUESTED: "Clarification requested", CLARIFICATION_RECEIVED: "Clarification received", CASE_WITHDRAWN: "Closed as withdrawn",
  CITIZEN_CONFIRMED: "Petitioner confirmed (case closed)", CITIZEN_OBJECTED: "Petitioner objected",
  SECOND_REVIEW_COMPLETED: "Second review issued (case closed)", CONFORMITY_EXPIRED: "Closed: no objection in 5 business days",
};

function AuditLog({ tick }: { tick: number }) {
  const [items, setItems] = useState<AuditEntry[]>([]);
  const [err, setErr] = useState<string | null>(null);
  useEffect(() => {
    api.audit().then((r) => { setItems(r.items); setErr(null); }, (e) => setErr(errorText(e)));
  }, [tick]);
  return (
    <Card title="Activity & audit log" actions={<span className="text-xs text-slate-500">Append-only · last 200 events</span>}>
      {err && <Alert>{err}</Alert>}
      <div className="-mx-4 -mb-4 overflow-x-auto">
        <table className="w-full min-w-[720px] text-sm">
          <thead className="bg-slate-50 text-left text-xs uppercase tracking-wide text-slate-500">
            <tr><th className="px-4 py-2">When</th><th className="px-4 py-2">Action</th><th className="px-4 py-2">Actor</th><th className="px-4 py-2">Resource</th><th className="px-4 py-2">Source</th></tr>
          </thead>
          <tbody className="divide-y divide-slate-100">
            {items.map((a) => (
              <tr key={a.id}>
                <td className="whitespace-nowrap px-4 py-2 text-slate-600">{fmtDateTime(a.timestamp)}</td>
                <td className="px-4 py-2 font-medium text-slate-800">{actionLabel[a.action] ?? a.action}</td>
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
      report(true, `Service canceled. ${r.apiKeysRevoked} API key(s) revoked; your history stays available read-only.`);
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
        <h2 className="text-sm font-semibold text-rose-700">Danger zone</h2>
      </div>
      <div className="divide-y divide-slate-100">
        <div className="flex flex-wrap items-center justify-between gap-3 p-4">
          <div className="max-w-2xl">
            <p className="font-medium text-slate-900">Cancel service</p>
            <p className="text-sm text-slate-600">
              Stops new PQRs immediately: every API key is revoked and auto top-up is turned off. Cases, the billing ledger and the
              audit log stay available read-only for legal compliance.
            </p>
          </div>
          <button disabled={canceled} onClick={() => { setErr(null); setModal("cancel"); }}
            className="rounded-lg border border-rose-300 px-4 py-2 text-sm font-semibold text-rose-700 hover:bg-rose-50 disabled:opacity-50">
            {canceled ? "Service canceled" : "Cancel service"}
          </button>
        </div>
        <div className="flex flex-wrap items-center justify-between gap-3 p-4">
          <div className="max-w-2xl">
            <p className="font-medium text-slate-900">Delete account and purge data</p>
            <p className="text-sm text-slate-600">
              Permanently deletes all users and sign-ins, cases, investigation traces, departments, API keys and stored files.
              Billing totals and the security log are kept only in anonymized form (Habeas Data, Ley 1581 de 2012). A one-way fingerprint of
              the NIT and admin email is kept only to prevent repeat free trials; it cannot be turned back into either. This cannot be undone.
            </p>
          </div>
          <button onClick={() => { setErr(null); setConfirm(""); setModal("delete"); }}
            className="rounded-lg bg-rose-600 px-4 py-2 text-sm font-semibold text-white hover:bg-rose-700">
            Delete account
          </button>
        </div>
      </div>

      <Modal open={modal === "cancel"} onClose={() => !busy && setModal(null)} title="Cancel the service?">
        <ul className="list-disc space-y-1 pl-5 text-sm text-slate-600">
          <li>Your systems stop sending PQRs: all API keys are revoked now.</li>
          <li>No new cases, uploads, approvals or purchases.</li>
          <li>You and your team keep read-only access to cases, the ledger and the audit log.</li>
        </ul>
        {err && <div className="mt-3"><Alert>{err}</Alert></div>}
        <div className="mt-5 flex justify-end gap-2">
          <button onClick={() => setModal(null)} disabled={busy} className="rounded-md border border-slate-300 px-3 py-2 text-sm">Keep service</button>
          <button onClick={cancelService} disabled={busy} className="inline-flex items-center gap-2 rounded-md bg-rose-600 px-4 py-2 text-sm font-semibold text-white disabled:opacity-60">
            {busy && <Spinner />} Cancel service
          </button>
        </div>
      </Modal>

      <Modal open={modal === "delete"} onClose={() => !busy && setModal(null)} title="Delete account permanently?" dismissible={!busy}>
        <div className="space-y-3">
          <Alert tone="warning">
            This permanently deletes <b>{t.companyName}</b>: every user, case, file and setting. Only anonymized billing totals, security
            log entries and a one-way fingerprint of the NIT and email (so the free trial cannot be claimed again) are kept. It cannot be undone.
          </Alert>
          <Field label={`Type the company NIT (${t.nitOrTaxId ?? "—"}) or DELETE to confirm`}>
            <input autoFocus value={confirm} onChange={(e) => setConfirm(e.target.value)} className={inputCls} autoComplete="off" aria-label="Confirmation" />
          </Field>
          {err && <Alert>{err}</Alert>}
          <div className="flex justify-end gap-2">
            <button onClick={() => setModal(null)} disabled={busy} className="rounded-md border border-slate-300 px-3 py-2 text-sm">Cancel</button>
            <button onClick={deleteAccount} disabled={!matches || busy}
              className="inline-flex items-center gap-2 rounded-md bg-rose-600 px-4 py-2 text-sm font-semibold text-white disabled:opacity-40">
              {busy ? <><Spinner /> Deleting…</> : "Delete everything"}
            </button>
          </div>
        </div>
      </Modal>
    </section>
  );
}
