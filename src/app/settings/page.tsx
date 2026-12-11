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
        <h1 className="text-xl font-semibold text-slate-900">Configuración del espacio de trabajo</h1>
        <p className="text-sm text-slate-500">Solo visible para administradores. Cada cambio queda registrado en la bitácora de auditoría.</p>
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
    setRevealed(null); // la clave completa sale de memoria; en adelante solo se muestra su prefijo
    report(true, "API Key creada. A partir de ahora solo se mostrará su prefijo.");
  }

  return (
    <Card title="Seguridad / API Keys" actions={<span className="text-xs text-slate-500">Usadas por tus sistemas para radicar PQR vía webhook</span>}>
      <div className="mb-3 flex gap-2">
        <input value={label} onChange={(e) => setLabel(e.target.value)} placeholder="Nombre de la clave (ej. Formulario web, CRM, Zendesk)" className={inputCls} />
        <button onClick={mint} disabled={busy} className="inline-flex items-center gap-2 whitespace-nowrap rounded-lg bg-slate-900 px-4 text-sm font-semibold text-white disabled:opacity-60">
          {busy && <Spinner />} Crear clave
        </button>
      </div>
      <div className="-mx-4 -mb-4 overflow-x-auto">
        <table className="w-full min-w-[560px] text-sm">
          <thead className="bg-slate-50 text-left text-xs uppercase tracking-wide text-slate-500">
            <tr><th className="px-4 py-2">Clave</th><th className="px-4 py-2">Nombre</th><th className="px-4 py-2">Último uso</th><th className="px-4 py-2">Estado</th><th /></tr>
          </thead>
          <tbody className="divide-y divide-slate-100">
            {keys.length === 0 && <tr><td colSpan={5} className="px-4 py-4 text-sm text-slate-500">Aún no hay claves creadas. Genera una para conectar tus canales de radicación.</td></tr>}
            {keys.map((k) => (
              <tr key={k.id}>
                <td className="px-4 py-2 font-mono text-xs">{maskKey(k.keyPrefix)}</td>
                <td className="px-4 py-2">{k.label}</td>
                <td className="px-4 py-2 text-slate-500">{k.lastUsedAt ? fmtDateTime(k.lastUsedAt) : "Nunca"}</td>
                <td className="px-4 py-2">{k.isActive ? <span className="text-emerald-700">Activa</span> : <span className="text-slate-400">Revocada</span>}</td>
                <td className="px-4 py-2 text-right">
                  {k.isActive && (
                    <button onClick={async () => {
                      if (!window.confirm(`¿Revocar "${k.label}"? Los sistemas que la usen dejarán de radicar de inmediato.`)) return;
                      try { await api.revokeKey(k.id); await load(); report(true, "API Key revocada."); } catch (e) { report(false, errorText(e)); }
                    }} className="text-xs text-rose-600 hover:underline">Revocar</button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      <Modal open={!!revealed} onClose={closeReveal} dismissible={false} title="Guarda tu nueva API Key">
        {revealed && (
          <div className="space-y-3">
            <Alert tone="warning">Esta es la única vez que se muestra la clave completa. Guárdala ahora en tu gestor de secretos.</Alert>
            <div className="flex gap-2">
              <code className="flex-1 select-all overflow-x-auto whitespace-nowrap rounded-lg border border-slate-200 bg-slate-50 px-3 py-2 font-mono text-xs">{revealed.raw}</code>
              <button onClick={async () => { await navigator.clipboard.writeText(revealed.raw); setCopied(true); }}
                className="rounded-lg bg-indigo-600 px-3 text-xs font-semibold text-white">{copied ? "Copiada" : "Copiar"}</button>
            </div>
            <button onClick={closeReveal} className="w-full rounded-lg bg-slate-900 py-2 text-sm font-semibold text-white">Ya la guardé en un lugar seguro</button>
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
      report(true, "Integrante agregado. Comparte la contraseña temporal por un canal seguro; definirá su contraseña permanente en su primer inicio de sesión.");
    } catch (err) {
      report(false, errorText(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Card title="Equipo y permisos" actions={<span className="text-xs text-slate-500">Cuentas de acceso individual al portal</span>}>
      <div className="mb-4">
        <Alert tone="info" title="¿Cómo funciona el acceso del equipo?">
          <p>
            Al agregar a un integrante, se aprovisiona directamente su cuenta de inicio de sesión en el portal (no necesita registrarse por separado;
            definirá su contraseña permanente al ingresar por primera vez).
          </p>
          <ul className="mt-1.5 list-disc space-y-0.5 pl-4 text-xs">
            <li><b>Administrador:</b> acceso total a todos los casos, configuración de áreas, equipo, API Keys, integraciones y facturación.</li>
            <li><b>Especialista de área:</b> solo ve, revisa y responde las PQR asignadas a su departamento.</li>
          </ul>
        </Alert>
      </div>
      <div className="-mx-4 overflow-x-auto">
        <table className="w-full min-w-[640px] text-sm">
          <thead className="bg-slate-50 text-left text-xs uppercase tracking-wide text-slate-500">
            <tr><th className="px-4 py-2">Nombre</th><th className="px-4 py-2">Correo</th><th className="px-4 py-2">Rol</th><th className="px-4 py-2">Último ingreso</th><th /></tr>
          </thead>
          <tbody className="divide-y divide-slate-100">
            {users.map((u) => (
              <tr key={u.id} className={cx(!u.isActive && "opacity-50")}>
                <td className="px-4 py-2">{u.fullNameMasked} <span className="font-mono text-[11px] text-slate-400">{u.shortId}</span></td>
                <td className="px-4 py-2 font-mono text-xs">{u.emailMasked}</td>
                <td className="px-4 py-2">
                  <span className={cx("rounded px-1.5 py-0.5 text-[11px] font-semibold", u.role === "ADMIN" ? "bg-indigo-100 text-indigo-700" : "bg-teal-100 text-teal-700")}>
                    {u.role === "ADMIN" ? "Administrador" : `Especialista de área · ${u.areaName ?? "—"}`}
                  </span>
                </td>
                <td className="px-4 py-2 text-slate-500">{u.lastLoginAt ? fmtDateTime(u.lastLoginAt) : "Nunca"}</td>
                <td className="px-4 py-2 text-right">
                  {u.isActive && u.id !== me?.user.id ? (
                    <button onClick={async () => {
                      if (!window.confirm("¿Desactivar este usuario? Perderá el acceso al portal de inmediato.")) return;
                      try { await api.deactivate(u.id); await load(); report(true, "Usuario desactivado."); } catch (e) { report(false, errorText(e)); }
                    }} className="text-xs text-rose-600 hover:underline">Desactivar</button>
                  ) : !u.isActive ? <span className="text-xs text-slate-400">Desactivado</span> : <span className="text-xs text-slate-400">Tú</span>}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <form onSubmit={invite} className="mt-4 grid gap-3 rounded-lg border border-dashed border-slate-300 bg-slate-50 p-3 md:grid-cols-6">
        <div className="md:col-span-2"><Field label="Nombre completo"><input required placeholder="Ej. Camilo Torres" className={inputCls} value={form.fullName} onChange={(e) => setForm({ ...form, fullName: e.target.value })} /></Field></div>
        <div className="md:col-span-2"><Field label="Correo corporativo"><input required type="email" placeholder="camilo@empresa.co" className={inputCls} value={form.email} onChange={(e) => setForm({ ...form, email: e.target.value })} /></Field></div>
        <div className="md:col-span-2"><Field label="Rol">
          <select className={inputCls} value={form.role} onChange={(e) => setForm({ ...form, role: e.target.value as Role })}>
            <option value="SPECIALIST">Especialista de área (solo su departamento)</option>
            <option value="ADMIN">Administrador (acceso total)</option>
          </select></Field></div>
        {form.role === "SPECIALIST" && (
          <div className="md:col-span-3"><Field label="Área asignada">
            <select className={inputCls} value={form.areaId || areas[0]?.id || ""} onChange={(e) => setForm({ ...form, areaId: e.target.value })}>
              {areas.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}
            </select></Field></div>
        )}
        <div className={form.role === "SPECIALIST" ? "md:col-span-3" : "md:col-span-6"}>
          <Field label="Contraseña temporal" hint="Mínimo 10 caracteres. El portal le pedirá cambiarla al iniciar sesión por primera vez.">
            <input required type="password" minLength={10} autoComplete="new-password" className={inputCls} value={form.temporaryPassword}
              onChange={(e) => setForm({ ...form, temporaryPassword: e.target.value })} />
          </Field>
        </div>
        <div className="md:col-span-6">
          <button disabled={busy} className="inline-flex items-center gap-2 rounded-lg bg-indigo-600 px-4 py-2 text-sm font-semibold text-white disabled:opacity-60">
            {busy && <Spinner />} Agregar integrante
          </button>
        </div>
      </form>
    </Card>
  );
}

const DEPT_GRID = "grid gap-2 md:grid-cols-[1.35fr_1.15fr_1.1fr_1.6fr_0.75fr_6.5rem] md:items-center";

function Departments({ report }: { report: Report }) {
  const { areas, refreshMe } = useMe();
  return (
    <Card title="Áreas de enrutamiento y SLA interno" actions={<span className="text-xs text-slate-500">Destinos de clasificación IA y plazos objetivo</span>}>
      <div className="mb-3 rounded-lg border border-slate-200 bg-slate-50 px-3 py-2 text-xs text-slate-600">
        <b>Nota sobre correos:</b> el <b>Correo de alertas del área</b> es el buzón corporativo que recibe automáticamente copias de auditoría y alertas de objeciones por correo (SES).
        Las cuentas individuales para iniciar sesión en este portal se administran arriba en <b>Equipo y permisos</b>.
      </div>
      <div className={cx("hidden px-3 pb-1.5 text-[11px] font-semibold uppercase tracking-wide text-slate-500 md:grid", DEPT_GRID)}>
        <div>
          Nombre del área
          <span className="block font-normal normal-case tracking-normal text-slate-400">ej. Cumplimiento, Ventas</span>
        </div>
        <div>
          Categoría de clasificación IA
          <span className="block font-normal normal-case tracking-normal text-slate-400">cómo el agente enruta cada PQR</span>
        </div>
        <div>
          Responsable del área
          <span className="block font-normal normal-case tracking-normal text-slate-400">nombre de contacto</span>
        </div>
        <div>
          Correo de alertas del área
          <span className="block font-normal normal-case tracking-normal text-slate-400">buzón SES (auditoría y objeciones; blanco = conservar)</span>
        </div>
        <div>
          SLA interno (días hábiles)
          <span className="block font-normal normal-case tracking-normal text-slate-400">plazo objetivo Ley 1755</span>
        </div>
        <div className="text-right">Acciones</div>
      </div>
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
      report(true, area ? "Área actualizada." : "Área agregada.");
    } catch (e) {
      report(false, errorText(e));
    }
  }

  return (
    <div className={cx("rounded-lg border p-3", DEPT_GRID, area ? "border-slate-200" : "border-dashed border-slate-300 bg-slate-50")}>
      <div>
        <span className="mb-1 block text-[11px] font-medium text-slate-500 md:hidden">Nombre del área</span>
        <input className={inputCls} placeholder="Ej. Cumplimiento, Ventas" aria-label="Nombre del área" value={a.name} onChange={(e) => set({ name: e.target.value })} />
      </div>
      <div>
        <span className="mb-1 block text-[11px] font-medium text-slate-500 md:hidden">Categoría de clasificación IA</span>
        <select className={inputCls} aria-label="Categoría de clasificación IA" value={a.kind} onChange={(e) => set({ kind: e.target.value })}>
          <option value="BILLING">Facturación / Ventas</option>
          <option value="MAINTENANCE">Mantenimiento / Operaciones</option>
          <option value="LEGAL">Jurídica / Cumplimiento</option>
          <option value="GENERAL">General</option>
        </select>
      </div>
      <div>
        <span className="mb-1 block text-[11px] font-medium text-slate-500 md:hidden">Responsable del área</span>
        <input className={inputCls} placeholder="Nombre de contacto" aria-label="Responsable del área" value={a.specialistName} onChange={(e) => set({ specialistName: e.target.value })} />
      </div>
      <div>
        <span className="mb-1 block text-[11px] font-medium text-slate-500 md:hidden">Correo de alertas del área</span>
        <input className={inputCls} type="email" aria-label="Correo de alertas del área"
          placeholder={area ? `${area.specialistEmailMasked} (dejar en blanco para conservar)` : "alertas-area@empresa.co"}
          value={a.specialistEmail} onChange={(e) => set({ specialistEmail: e.target.value })} />
      </div>
      <div>
        <span className="mb-1 block text-[11px] font-medium text-slate-500 md:hidden">SLA interno (días hábiles)</span>
        <input className={inputCls} type="number" min={1} max={30} title="SLA interno (días hábiles, plazo objetivo bajo Ley 1755)" aria-label="SLA interno en días hábiles"
          value={a.slaBusinessDays} onChange={(e) => set({ slaBusinessDays: Number(e.target.value) })} />
      </div>
      <div className="flex justify-end gap-1">
        <button disabled={!dirty} onClick={save} className="rounded-md bg-indigo-600 px-3 py-2 text-sm font-semibold text-white disabled:opacity-40">{area ? "Guardar" : "Agregar"}</button>
        {area && (
          <button onClick={async () => {
            if (!window.confirm(`¿Eliminar el área "${area.name}"?`)) return;
            try { await api.deleteArea(area.id); await onSaved(); report(true, "Área eliminada."); } catch (e) { report(false, errorText(e)); }
          }} className="rounded-md px-2 text-sm text-rose-600 hover:bg-rose-50" aria-label="Eliminar área">✕</button>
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
    <Card title="Integración con sistemas internos (MCP)">
      <p className="text-sm text-slate-600">
        Conecta tus sistemas de facturación, garantías o ERP para que cada PQR se investigue automáticamente antes de que la abra un especialista.
      </p>
      <div className="mt-3 flex flex-wrap items-center gap-2 text-sm">
        <span className="text-slate-500">Conexión actual:</span>
        {t.mcpConfigured
          ? <span className="rounded-md bg-emerald-50 px-2 py-0.5 font-mono text-xs text-emerald-800">🔒 {t.mcpEndpointMasked}</span>
          : <span className="rounded-md bg-slate-100 px-2 py-0.5 text-xs text-slate-700">Datos de demostración integrados (sin servidor externo)</span>}
        {t.mcpConfigured && (
          <button disabled={busy} onClick={() => save({ mcpEndpointUrl: "", autoTopUpEnabled: t.autoTopUpEnabled }, "Servidor desconectado. Usando datos de demostración integrados.")}
            className="text-xs text-rose-600 hover:underline">Desconectar</button>
        )}
      </div>
      <div className="mt-3 flex gap-2">
        <input value={url} onChange={(e) => setUrl(e.target.value)} placeholder="https://integraciones.tu-empresa.co/mcp" className={inputCls} aria-label="URL del servidor MCP" />
        <button disabled={busy || !url.trim()} onClick={() => save({ mcpEndpointUrl: url.trim(), autoTopUpEnabled: t.autoTopUpEnabled }, "URL de integración guardada y cifrada.")}
          className="inline-flex items-center gap-2 whitespace-nowrap rounded-lg bg-slate-900 px-4 text-sm font-semibold text-white disabled:opacity-50">
          {busy && <Spinner />} {t.mcpConfigured ? "Reemplazar" : "Conectar"}
        </button>
      </div>
      <p className="mt-1 text-xs text-slate-500">La URL se cifra en reposo con KMS y solo se muestra enmascarada. Requiere HTTPS.</p>
      <label className="mt-4 flex items-center gap-2 text-sm">
        <input type="checkbox" checked={t.autoTopUpEnabled} disabled={busy}
          onChange={(e) => save({ autoTopUpEnabled: e.target.checked }, "Preferencia guardada.")} />
        Notificarme para recargar créditos automáticamente cuando el saldo esté bajo
      </label>
      <details className="mt-4 rounded-lg border border-slate-200 bg-slate-50 p-3 text-sm">
        <summary className="cursor-pointer font-medium text-slate-700">Referencia técnica avanzada</summary>
        <div className="mt-3 space-y-2 text-xs text-slate-600">
          <p>Tu servidor debe implementar el Model Context Protocol (JSON-RPC 2.0 sobre HTTPS) y exponer estas herramientas de solo lectura:</p>
          <ul className="list-disc pl-5 font-mono">
            <li>consultar_estado_cartera(customerId)</li>
            <li>verificar_garantia_inmueble(customerId, componente)</li>
            <li>calcular_ajuste_tarifa(customerId, periodo, montoCOP, motivo)</li>
            <li>calcular_dias_habiles_co(fechaRadicacion, diasHabiles, tipoPeticion)</li>
          </ul>
          <p>Cada llamado identifica tu espacio de trabajo mediante un encabezado de enlace firmado por nuestros servidores (nunca por la IA). Las direcciones privadas o de red interna están bloqueadas.</p>
        </div>
      </details>
    </Card>
  );
}

const actionLabel: Record<AuditAction, string> = {
  USER_LOGIN: "Inicio de sesión", WORKSPACE_CREATED: "Espacio de trabajo creado", USER_INVITED: "Integrante agregado", USER_DEACTIVATED: "Integrante desactivado",
  API_KEY_MINTED: "API Key creada", API_KEY_REVOKED: "API Key revocada", MCP_URL_UPDATED: "URL de integración actualizada",
  AREA_CHANGED: "Área modificada", PQR_APPROVED: "PQR aprobada y enviada", CREDITS_TOPPED_UP: "Recarga de créditos",
  SERVICE_CANCELED: "Servicio cancelado", ACCOUNT_DELETED: "Cuenta eliminada", PASSWORD_RESET: "Contraseña restablecida",
  CLARIFICATION_REQUESTED: "Aclaración solicitada", CLARIFICATION_RECEIVED: "Aclaración recibida", CASE_WITHDRAWN: "Cerrada por desistimiento",
  CITIZEN_CONFIRMED: "Peticionario confirmó (caso cerrado)", CITIZEN_OBJECTED: "Peticionario presentó objeción",
  SECOND_REVIEW_COMPLETED: "2.ª revisión emitida (caso cerrado)", CONFORMITY_EXPIRED: "Cerrada por término vencido (5 días hábiles)",
};

function AuditLog({ tick }: { tick: number }) {
  const [items, setItems] = useState<AuditEntry[]>([]);
  const [err, setErr] = useState<string | null>(null);
  useEffect(() => {
    api.audit().then((r) => { setItems(r.items); setErr(null); }, (e) => setErr(errorText(e)));
  }, [tick]);
  return (
    <Card title="Bitácora de actividad y auditoría" actions={<span className="text-xs text-slate-500">Solo anexado (inmutable) · últimos 200 eventos</span>}>
      {err && <Alert>{err}</Alert>}
      <div className="-mx-4 -mb-4 overflow-x-auto">
        <table className="w-full min-w-[720px] text-sm">
          <thead className="bg-slate-50 text-left text-xs uppercase tracking-wide text-slate-500">
            <tr><th className="px-4 py-2">Fecha y hora</th><th className="px-4 py-2">Acción</th><th className="px-4 py-2">Usuario</th><th className="px-4 py-2">Recurso</th><th className="px-4 py-2">Origen</th></tr>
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
      report(true, `Servicio cancelado. Se revocaron ${r.apiKeysRevoked} API Key(s); tu historial permanece disponible en modo solo lectura.`);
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
        <h2 className="text-sm font-semibold text-rose-700">Zona de peligro</h2>
      </div>
      <div className="divide-y divide-slate-100">
        <div className="flex flex-wrap items-center justify-between gap-3 p-4">
          <div className="max-w-2xl">
            <p className="font-medium text-slate-900">Cancelar servicio</p>
            <p className="text-sm text-slate-600">
              Detiene de inmediato la recepción de nuevas PQR: se revocan todas las API Keys y se desactiva la recarga automática. Los casos,
              el libro contable y la bitácora de auditoría siguen disponibles en modo solo lectura para cumplimiento legal.
            </p>
          </div>
          <button disabled={canceled} onClick={() => { setErr(null); setModal("cancel"); }}
            className="rounded-lg border border-rose-300 px-4 py-2 text-sm font-semibold text-rose-700 hover:bg-rose-50 disabled:opacity-50">
            {canceled ? "Servicio cancelado" : "Cancelar servicio"}
          </button>
        </div>
        <div className="flex flex-wrap items-center justify-between gap-3 p-4">
          <div className="max-w-2xl">
            <p className="font-medium text-slate-900">Eliminar cuenta y depurar datos</p>
            <p className="text-sm text-slate-600">
              Elimina permanentemente todos los usuarios y accesos, casos, trazas MCP, áreas, API Keys y archivos almacenados.
              Los totales contables y la bitácora de seguridad se conservan solo de forma anonimizada (Habeas Data, Ley 1581 de 2012). Se guarda
              únicamente una huella irreversible del NIT y del correo del administrador para evitar pruebas gratuitas repetidas. Esta acción no se puede deshacer.
            </p>
          </div>
          <button onClick={() => { setErr(null); setConfirm(""); setModal("delete"); }}
            className="rounded-lg bg-rose-600 px-4 py-2 text-sm font-semibold text-white hover:bg-rose-700">
            Eliminar cuenta
          </button>
        </div>
      </div>

      <Modal open={modal === "cancel"} onClose={() => !busy && setModal(null)} title="¿Cancelar el servicio?">
        <ul className="list-disc space-y-1 pl-5 text-sm text-slate-600">
          <li>Tus sistemas dejarán de radicar PQR: todas las API Keys se revocarán ahora.</li>
          <li>No se permitirán nuevos casos, cargas de documentos, aprobaciones ni compras de créditos.</li>
          <li>Tú y tu equipo conservarán acceso de solo lectura a los casos, al libro contable y a la bitácora de auditoría.</li>
        </ul>
        {err && <div className="mt-3"><Alert>{err}</Alert></div>}
        <div className="mt-5 flex justify-end gap-2">
          <button onClick={() => setModal(null)} disabled={busy} className="rounded-md border border-slate-300 px-3 py-2 text-sm">Mantener servicio</button>
          <button onClick={cancelService} disabled={busy} className="inline-flex items-center gap-2 rounded-md bg-rose-600 px-4 py-2 text-sm font-semibold text-white disabled:opacity-60">
            {busy && <Spinner />} Cancelar servicio
          </button>
        </div>
      </Modal>

      <Modal open={modal === "delete"} onClose={() => !busy && setModal(null)} title="¿Eliminar la cuenta permanentemente?" dismissible={!busy}>
        <div className="space-y-3">
          <Alert tone="warning">
            Esta acción elimina de forma permanente <b>{t.companyName}</b>: todos los usuarios, casos, archivos y configuraciones. Solo se conservan
            totales contables anonimizados, registros de auditoría y una huella irreversible del NIT y correo (para evitar pruebas gratuitas repetidas). No se puede deshacer.
          </Alert>
          <Field label={`Escribe el NIT de la empresa (${t.nitOrTaxId ?? "—"}) o la palabra DELETE para confirmar`}>
            <input autoFocus value={confirm} onChange={(e) => setConfirm(e.target.value)} className={inputCls} autoComplete="off" aria-label="Confirmación" />
          </Field>
          {err && <Alert>{err}</Alert>}
          <div className="flex justify-end gap-2">
            <button onClick={() => setModal(null)} disabled={busy} className="rounded-md border border-slate-300 px-3 py-2 text-sm">Cancelar</button>
            <button onClick={deleteAccount} disabled={!matches || busy}
              className="inline-flex items-center gap-2 rounded-md bg-rose-600 px-4 py-2 text-sm font-semibold text-white disabled:opacity-40">
              {busy ? <><Spinner /> Eliminando…</> : "Eliminar todo"}
            </button>
          </div>
        </div>
      </Modal>
    </section>
  );
}
