"use client";

import { useCallback, useEffect, useState } from "react";
import { AppShell, Card, useTenant } from "@/components/AppShell";
import { api, ApiError, session } from "@/lib/api";
import type { ApiKey, DepartmentArea } from "@/lib/types";
import { cx, fmtDateTime } from "@/lib/format";

export default function SettingsPage() {
  return (
    <AppShell>
      <Settings />
    </AppShell>
  );
}

const input = "w-full rounded-md border border-slate-300 px-2.5 py-1.5 text-sm outline-none focus:border-indigo-500";

function Settings() {
  const { tenant, areas, refreshTenant } = useTenant();
  const [keys, setKeys] = useState<ApiKey[]>([]);
  // AppShell renders children only after mount, so browser storage is available here.
  const [welcome] = useState(() => window.sessionStorage.getItem("pqr.welcome") === "1");
  const [newKey, setNewKey] = useState<string | null>(() => (welcome ? session.playgroundKey() : null));
  const [label, setLabel] = useState("");
  const [msg, setMsg] = useState<{ ok: boolean; t: string } | null>(null);

  const loadKeys = useCallback(() => api.listKeys().then((r) => setKeys(r.items)), []);
  useEffect(() => {
    window.sessionStorage.removeItem("pqr.welcome");
    loadKeys().catch(() => {});
  }, [loadKeys]);

  const report = (ok: boolean, t: string) => setMsg({ ok, t });
  const errText = (e: unknown) => (e instanceof ApiError ? e.message : String(e));

  async function createKey() {
    try {
      const r = await api.createKey(label || "Integración");
      setNewKey(r.rawApiKey);
      session.setPlaygroundKey(r.rawApiKey);
      setLabel("");
      loadKeys();
    } catch (e) {
      report(false, errText(e));
    }
  }


  return (
    <div className="space-y-4">
      {welcome && (
        <div className="rounded-xl border border-emerald-200 bg-emerald-50 p-4 text-sm text-emerald-900">
          🎉 Workspace created with <b>5 trial credits</b>, three default departments and a test API key. Copy the key below — it will not be shown again.
        </div>
      )}
      {msg && <p className={cx("rounded-md px-3 py-2 text-sm", msg.ok ? "bg-emerald-50 text-emerald-800" : "bg-rose-50 text-rose-700")}>{msg.t}</p>}

      <Card title="Webhook API keys">
        {newKey && (
          <div className="mb-4 rounded-lg border border-amber-300 bg-amber-50 p-3">
            <p className="text-xs font-semibold text-amber-900">New secret key — copy it now, only its SHA-256 hash is stored:</p>
            <div className="mt-2 flex gap-2">
              <code className="flex-1 overflow-x-auto rounded bg-white px-2 py-1.5 font-mono text-xs">{newKey}</code>
              <button onClick={() => navigator.clipboard.writeText(newKey)} className="rounded-md bg-amber-600 px-3 text-xs font-semibold text-white">Copy</button>
            </div>
          </div>
        )}
        <div className="mb-3 flex gap-2">
          <input value={label} onChange={(e) => setLabel(e.target.value)} placeholder="Label (e.g. Formulario web, Zendesk)" className={input} />
          <button onClick={createKey} className="whitespace-nowrap rounded-md bg-slate-900 px-3 text-sm font-semibold text-white">Create key</button>
        </div>
        <div className="-mx-4 -mb-4 overflow-x-auto">
          <table className="w-full min-w-[560px] text-sm">
            <thead className="bg-slate-50 text-left text-xs uppercase tracking-wide text-slate-500">
              <tr><th className="px-4 py-2">Key</th><th className="px-4 py-2">Label</th><th className="px-4 py-2">Last used</th><th className="px-4 py-2">Status</th><th /></tr>
            </thead>
            <tbody className="divide-y divide-slate-100">
              {keys.map((k) => (
                <tr key={k.id}>
                  <td className="px-4 py-2 font-mono text-xs">{k.keyPrefix}••••••••</td>
                  <td className="px-4 py-2">{k.label}</td>
                  <td className="px-4 py-2 text-slate-500">{k.lastUsedAt ? fmtDateTime(k.lastUsedAt) : "never"}</td>
                  <td className="px-4 py-2">{k.isActive ? <span className="text-emerald-700">Active</span> : <span className="text-slate-400">Revoked</span>}</td>
                  <td className="px-4 py-2 text-right">
                    {k.isActive && (
                      <button onClick={async () => { await api.revokeKey(k.id); loadKeys(); }} className="text-xs text-rose-600 hover:underline">Revoke</button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </Card>

      {tenant && <McpSettings key={tenant.id} initialUrl={tenant.mcpEndpointUrl ?? ""} initialAuto={tenant.autoTopUpEnabled} onSaved={refreshTenant} report={report} />}

      <Card title="Departments & specialists (routing targets)">
        <div className="space-y-2">
          {areas.map((a) => <AreaRow key={a.id} area={a} onSaved={refreshTenant} onError={(t) => report(false, t)} />)}
          <AreaRow onSaved={refreshTenant} onError={(t) => report(false, t)} />
        </div>
      </Card>
    </div>
  );
}

function McpSettings({ initialUrl, initialAuto, onSaved, report }: {
  initialUrl: string; initialAuto: boolean; onSaved: () => Promise<void>; report: (ok: boolean, t: string) => void;
}) {
  const [mcpUrl, setMcpUrl] = useState(initialUrl);
  const [auto, setAuto] = useState(initialAuto);
  async function save() {
    try {
      await api.saveSettings(mcpUrl, auto);
      await onSaved();
      report(true, "Integration settings saved.");
    } catch (e) {
      report(false, e instanceof ApiError ? e.message : String(e));
    }
  }
  return (
    <Card title="MCP integration">
      <label className="block text-sm">
        <span className="mb-1 block font-medium text-slate-700">Your MCP server URL (JSON-RPC 2.0 over HTTPS)</span>
        <input value={mcpUrl} onChange={(e) => setMcpUrl(e.target.value)} placeholder="Leave empty to use the reference Real-Estate/HOA MCP server" className={input} />
      </label>
      <p className="mt-1 text-xs text-slate-500">
        Must expose <code>consultar_estado_cartera</code>, <code>verificar_garantia_inmueble</code>, <code>calcular_ajuste_tarifa</code>, <code>calcular_dias_habiles_co</code>.
        Requests carry <code>X-Tenant-Id</code>; private/metadata IP ranges are blocked (SSRF protection).
      </p>
      <label className="mt-3 flex items-center gap-2 text-sm">
        <input type="checkbox" checked={auto} onChange={(e) => setAuto(e.target.checked)} />
        Auto top-up preference (stored; requires a tokenized payment method with a real gateway)
      </label>
      <button onClick={save} className="mt-3 rounded-md bg-slate-900 px-3 py-1.5 text-sm font-semibold text-white">Save</button>
    </Card>
  );
}

function AreaRow({ area, onSaved, onError }: { area?: DepartmentArea; onSaved: () => void; onError: (t: string) => void }) {
  const blank: Partial<DepartmentArea> = { name: "", kind: "GENERAL", specialistName: "", specialistEmail: "", slaBusinessDays: 15 };
  const [a, setA] = useState<Partial<DepartmentArea>>(area ?? blank);
  const [dirty, setDirty] = useState(false);
  const set = (p: Partial<DepartmentArea>) => { setA({ ...a, ...p }); setDirty(true); };

  async function save() {
    try {
      await api.saveArea(a);
      setDirty(false);
      if (!area) setA(blank);
      onSaved();
    } catch (e) {
      onError(e instanceof ApiError ? e.message : String(e));
    }
  }

  return (
    <div className={cx("grid gap-2 rounded-lg border p-3 md:grid-cols-[1.4fr_0.9fr_1.2fr_1.4fr_0.6fr_auto]", area ? "border-slate-200" : "border-dashed border-slate-300 bg-slate-50")}>
      <input className={input} placeholder="Department name" value={a.name} onChange={(e) => set({ name: e.target.value })} />
      <select className={input} value={a.kind} onChange={(e) => set({ kind: e.target.value as DepartmentArea["kind"] })}>
        <option value="BILLING">Billing</option><option value="MAINTENANCE">Maintenance</option><option value="LEGAL">Legal</option><option value="GENERAL">General</option>
      </select>
      <input className={input} placeholder="Specialist" value={a.specialistName} onChange={(e) => set({ specialistName: e.target.value })} />
      <input className={input} placeholder="specialist@empresa.co" value={a.specialistEmail} onChange={(e) => set({ specialistEmail: e.target.value })} />
      <input className={input} type="number" min={1} max={30} title="Internal SLA (business days)" value={a.slaBusinessDays} onChange={(e) => set({ slaBusinessDays: Number(e.target.value) })} />
      <div className="flex gap-1">
        <button disabled={!dirty} onClick={save} className="rounded-md bg-indigo-600 px-3 text-sm font-semibold text-white disabled:opacity-40">{area ? "Save" : "Add"}</button>
        {area && (
          <button onClick={async () => { await api.deleteArea(area.id); onSaved(); }} className="rounded-md px-2 text-sm text-rose-600 hover:bg-rose-50" aria-label="Delete">✕</button>
        )}
      </div>
    </div>
  );
}
