"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import { AppShell, Card } from "@/components/AppShell";
import { Alert, Spinner } from "@/components/ui";
import { API_BASE, AUTH_MODE, api, authApi, errorText, putToInbox } from "@/lib/api";
import { download, mimeFor, sampleBlank, sampleDocx, sampleMeme, sampleTxt, sampleXlsx } from "@/lib/samples";
import type { StepState, UploadStatus } from "@/lib/types";
import { templates } from "@/lib/templates";
import { cx } from "@/lib/format";

export default function PlaygroundPage() {
  return (
    <AppShell adminOnly>
      <TestConsole />
    </AppShell>
  );
}

function TestConsole() {
  const [tab, setTab] = useState<"webhook" | "documents">("webhook");
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-semibold text-slate-900">Consola de pruebas</h1>
          <p className="text-sm text-slate-500">Prueba ambos canales de radicación exactamente como los usarán tus sistemas. Cada PQR aceptada consume un crédito.</p>
        </div>
        <div className="inline-flex rounded-lg bg-slate-100 p-1 text-sm font-medium" role="tablist">
          {([["webhook", "Simulador de Webhook"], ["documents", "Carga de documentos"]] as const).map(([k, l]) => (
            <button key={k} role="tab" aria-selected={tab === k} onClick={() => setTab(k)}
              className={cx("rounded-md px-3 py-1.5", tab === k ? "bg-white text-slate-900 shadow-sm" : "text-slate-500 hover:text-slate-700")}>{l}</button>
          ))}
        </div>
      </div>
      {tab === "webhook" ? <Playground /> : <DocumentUpload />}
    </div>
  );
}

interface Shot {
  at: string;
  template: string;
  status: number;
  latencyMs: number;
  body: unknown;
}

function Playground() {
  const [tpl, setTpl] = useState(templates[0].id);
  const [payload, setPayload] = useState(() => JSON.stringify(templates[0].build(), null, 2));
  // En AWS el webhook de radicación tiene su propia Function URL (distinta a console-api).
  const [ingestUrl, setIngestUrl] = useState<string | null>(null);
  useEffect(() => {
    let live = true;
    authApi.config().then((c) => { if (live && c.ingestUrl) setIngestUrl(c.ingestUrl); }).catch(() => {});
    return () => { live = false; };
  }, []);
  const endpoint = ingestUrl ?? (AUTH_MODE === "cognito" ? null : `${API_BASE}/v1/pqr/ingest`);
  const [busy, setBusy] = useState(false);
  const [history, setHistory] = useState<Shot[]>([]);
  const [err, setErr] = useState<string | null>(null);

  const isAnonymous = (() => {
    try {
      const parsed = JSON.parse(payload) as { isAnonymous?: boolean; remitterEmail?: string };
      return parsed.isAnonymous === true || !parsed.remitterEmail;
    } catch {
      return false;
    }
  })();

  function toggleAnonymous(checked: boolean) {
    setErr(null);
    try {
      const obj = JSON.parse(payload) as Record<string, unknown>;
      if (checked) {
        obj.isAnonymous = true;
        delete obj.remitterName;
        delete obj.remitterEmail;
      } else {
        delete obj.isAnonymous;
        if (!obj.remitterName) obj.remitterName = "Ana María Gómez";
        if (!obj.remitterEmail) obj.remitterEmail = "ana.gomez@example.co";
      }
      setPayload(JSON.stringify(obj, null, 2));
    } catch {
      setErr("Corrige el formato JSON antes de cambiar el modo de radicación anónima.");
    }
  }

  function pick(id: string) {
    setTpl(id);
    setPayload(JSON.stringify(templates.find((x) => x.id === id)!.build(), null, 2));
  }

  async function fire() {
    setErr(null);
    let body: unknown;
    try {
      body = JSON.parse(payload);
    } catch {
      setErr("El cuerpo de la solicitud no es un JSON válido.");
      return;
    }
    setBusy(true);
    try {
      const r = await api.simulate(body);
      setHistory((h) => [{ at: new Date().toLocaleTimeString("es-CO"), template: tpl, ...r }, ...h].slice(0, 20));
      window.dispatchEvent(new Event("pqr-credits"));
    } catch (e) {
      setErr(errorText(e));
    } finally {
      setBusy(false);
    }
  }

  const curl = `curl -X POST ${endpoint ?? "<cargando endpoint…>"} \\
  -H "Content-Type: application/json" \\
  -H "X-API-Key: $PQR_API_KEY" \\
  --data @pqr.json`;

  return (
    <div className="grid gap-4 lg:grid-cols-[1fr_1fr]">
      <div className="space-y-4">
        <Card title="Simulador de Webhook">
          <p className="text-sm text-slate-600">
            Envía PQR realistas por exactamente el mismo flujo del webhook en producción, autenticado con tu sesión de administrador.
          </p>
          <div className="mt-3 grid gap-2 sm:grid-cols-2">
            {templates.map((t) => (
              <button key={t.id} onClick={() => pick(t.id)}
                className={cx("rounded-lg border p-3 text-left text-sm transition",
                  tpl === t.id ? "border-indigo-500 bg-indigo-50 ring-2 ring-indigo-100" : "border-slate-200 hover:border-slate-300",
                  t.tone === "attack" && tpl !== t.id && "border-rose-200 bg-rose-50/40")}>
                <p className="font-medium text-slate-900">{t.title}</p>
                <p className="mt-1 text-xs text-slate-500">{t.hint}</p>
              </button>
            ))}
          </div>
        </Card>

        <Card title="Conecta tus propios sistemas">
          <ol className="list-decimal space-y-1 pl-5 text-sm text-slate-600">
            <li>Crea una clave en <Link href="/settings" className="text-indigo-600 underline">Configuración → Seguridad / API Keys</Link> y guárdala en tu gestor de secretos.</li>
            <li>Reenvía cada PQR entrante en formato JSON al endpoint de radicación:</li>
          </ol>
          <dl className="mt-3 space-y-1 text-xs text-slate-600">
            <div><dt className="inline font-semibold">Endpoint (POST): </dt>
              <dd className="inline break-all font-mono text-slate-900">{endpoint ?? "cargando…"}</dd></div>
            <div><dt className="inline font-semibold">Encabezados: </dt>
              <dd className="inline font-mono">Content-Type: application/json · X-API-Key: &lt;tu clave&gt;</dd></div>
            <div><dt className="inline font-semibold">Cuerpo (Body): </dt>
              <dd className="inline">el JSON del panel de Solicitud es un ejemplo válido.</dd></div>
          </dl>
          <pre className="mt-3 overflow-x-auto rounded-lg bg-slate-950 p-3 text-[11px] leading-relaxed text-slate-200">{curl}</pre>
          <p className="mt-2 text-xs text-slate-500">
            Solo <code>subject</code> y <code>body</code> son obligatorios. Envía <code>&quot;isAnonymous&quot;: true</code> (o sin <code>remitterEmail</code>) para una
            radicación anónima (Art. 15 Ley 1755): la respuesta incluye un <code>lookupPin</code> para que el ciudadano haga seguimiento en <code>/consulta</code>.
          </p>
          <p className="mt-2 text-xs text-slate-500">
            Respuestas: <b>202</b> aceptada · <b>401</b> clave inválida · <b>402</b> sin créditos · <b>413</b> supera 5 MB · <b>422</b> adjunto inseguro.
            Las claves se muestran una sola vez al crearlas.
          </p>
        </Card>
      </div>

      <div className="space-y-4">
        <Card title="Solicitud JSON" actions={
          <button onClick={fire} disabled={busy} className="inline-flex items-center gap-2 rounded-md bg-indigo-600 px-4 py-1.5 text-sm font-semibold text-white hover:bg-indigo-700 disabled:opacity-60">
            {busy ? <><Spinner /> Enviando…</> : "Enviar PQR de prueba ▶"}
          </button>
        }>
          <label className="mb-3 flex items-center justify-between gap-3 rounded-lg border border-violet-200 bg-violet-50/70 px-3 py-2 text-sm text-violet-950">
            <span>
              <span className="font-semibold">Radicación anónima — Art. 15 Ley 1755</span>
              <span className="block text-xs text-violet-800">Omite nombre y correo; genera radicado + PIN de consulta pública sin enviar correo por SES.</span>
            </span>
            <input type="checkbox" checked={isAnonymous} onChange={(e) => toggleAnonymous(e.target.checked)}
              className="h-4 w-4 shrink-0 accent-violet-600" />
          </label>
          <textarea value={payload} onChange={(e) => setPayload(e.target.value)} spellCheck={false} aria-label="Cuerpo JSON de la solicitud"
            className="h-80 w-full rounded-lg border border-slate-300 p-3 font-mono text-[11px] leading-relaxed outline-none focus:border-indigo-500" />
          {err && <div className="mt-2"><Alert>{err}</Alert></div>}
        </Card>

        <Card title="Respuestas">
          {history.length === 0 && <p className="text-sm text-slate-500">Aún no se han enviado solicitudes de prueba.</p>}
          <ul className="space-y-2">
            {history.map((h, i) => {
              const b = h.body as { caseId?: string; radicadoNumber?: string; lookupPin?: string; lookupUrl?: string; result?: { caseId?: string } };
              const caseId = b?.caseId ?? b?.result?.caseId;
              return (
                <li key={i} className="rounded-lg border border-slate-200 p-3">
                  <div className="mb-2 flex items-center gap-2 text-xs">
                    <span className={cx("rounded px-1.5 py-0.5 font-mono font-semibold",
                      h.status < 300 ? "bg-emerald-100 text-emerald-800" : h.status === 402 ? "bg-amber-100 text-amber-800" : "bg-rose-100 text-rose-800")}>
                      HTTP {h.status}
                    </span>
                    <span className="text-slate-500">{h.at} · {h.latencyMs} ms · {h.template}</span>
                    {caseId && <Link href="/dashboard" className="ml-auto text-indigo-600 hover:underline">Abrir en la bandeja →</Link>}
                    {h.status === 402 && <Link href="/billing" className="ml-auto font-medium text-amber-700 hover:underline">Comprar créditos →</Link>}
                  </div>
                  {b?.lookupPin && (
                    <div className="mb-2 rounded-md border border-violet-200 bg-violet-50 px-3 py-2 text-xs text-violet-950">
                      <p className="font-semibold">PIN de consulta ciudadana generado (Radicación anónima — Art. 15 Ley 1755)</p>
                      <p className="mt-0.5">
                        Radicado: <span className="font-mono font-semibold">{b.radicadoNumber}</span> · PIN:{" "}
                        <span className="font-mono font-bold tracking-widest">{b.lookupPin}</span> ·{" "}
                        <Link href={`/consulta?radicado=${encodeURIComponent(b.radicadoNumber ?? "")}`} className="font-medium underline">Abrir portal de consulta</Link>.
                        Muestra ambos datos al peticionario en tu canal de radicación.
                      </p>
                    </div>
                  )}
                  <pre className="max-h-48 overflow-auto rounded bg-slate-50 p-2 text-[11px]">{JSON.stringify(h.body, null, 2)}</pre>
                </li>
              );
            })}
          </ul>
        </Card>
      </div>
    </div>
  );
}

const MAX_BYTES = 5 * 1024 * 1024;
const ACCEPT = ".pdf,.docx,.xlsx,.txt,.csv";

const stepLabels: Record<UploadStatus["steps"][number]["key"], string> = {
  uploaded: "Cargado en S3",
  extracted: "Extraído y saneado",
  ingested: "Radicado en webhook",
  investigated: "Investigación MCP",
};

const reasonText: Record<string, string> = {
  EXECUTABLE_CONTENT: "El archivo es un ejecutable disfrazado de documento.",
  OFFICE_MACROS: "No se aceptan documentos de Office con macros habilitadas.",
  PDF_ACTIVE_CONTENT: "El PDF contiene contenido activo (JavaScript o acciones automáticas).",
  PDF_TOO_MANY_PAGES: "El PDF supera el límite máximo permitido de 50 páginas.",
  ZIP_BOMB_SUSPECTED: "El documento se expande a un tamaño inseguro (posible bomba de descompresión).",
  XML_ENTITY_DECLARATION: "El documento contiene declaraciones de entidades XML (posible ataque XXE).",
  UNSUPPORTED_FORMAT: "Formato no soportado. Usa PDF, Word (.docx), Excel (.xlsx) o texto UTF-8.",
  TEXT_NOT_UTF8: "Los archivos de texto deben estar codificados en UTF-8.",
  NO_EXTRACTABLE_TEXT: "No se encontró texto legible. El archivo se eliminó de inmediato y no se consumió crédito.",
  TEXT_TOO_SHORT: "El archivo está en blanco o casi vacío (menos de 20 caracteres). Se eliminó de inmediato y no se consumió crédito.",
  EMPTY_FILE: "El archivo está vacío. Se eliminó de inmediato y no se consumió crédito.",
  IRRELEVANT_DOCUMENT: "No corresponde a una PQR (archivo equivocado, meme o spam). Quedó fuera de las bandejas y en cuarentena; el crédito se retuvo como protección antispam.",
  SECURITY_BLOCKED: "El contenido fue bloqueado por el guardrail de seguridad de IA.",
  SCANNED_PDF_OCR_UNAVAILABLE: "Los PDF escaneados requieren OCR, disponible únicamente en el despliegue en AWS.",
  MISSING_REQUIRED_FIELDS: "El documento debe incluir asunto y descripción. (El correo del remitente es opcional: sin correo se radica como anónima con PIN de consulta.)",
  NO_CREDITS: "No tienes créditos disponibles. Recarga en Facturación para continuar procesando documentos.",
  FILE_TOO_LARGE: "El tamaño máximo por archivo es de 5 MB.",
  MALFORMED_DOCUMENT: "El documento está dañado o no es un archivo de Office válido.",
};

interface UploadItem {
  id?: string;
  name: string;
  size: number;
  status?: UploadStatus;
  error?: string;
  phase: "signing" | "uploading" | "tracking" | "finished";
}

function DocumentUpload() {
  const [items, setItems] = useState<UploadItem[]>([]);
  const [drag, setDrag] = useState(false);
  const [busy, setBusy] = useState<string | null>(null);
  const update = (name: string, patch: Partial<UploadItem>) =>
    setItems((xs) => xs.map((x) => (x.name === name && x.phase !== "finished" ? { ...x, ...patch } : x)));

  async function send(file: File) {
    const name = `${file.name} · ${new Date().toLocaleTimeString("es-CO")}`;
    setItems((xs) => [{ name, size: file.size, phase: "signing" as const }, ...xs].slice(0, 10));
    if (file.size === 0 || file.size > MAX_BYTES) {
      update(name, { phase: "finished", error: "El archivo debe pesar entre 1 byte y 5 MB." });
      return;
    }
    try {
      const grant = await api.uploadUrl(file.name, mimeFor(file.name, file.type), file.size);
      update(name, { id: grant.uploadId, phase: "uploading" });
      await putToInbox(grant.upload.url, grant.upload.headers, file);
      update(name, { phase: "tracking" });
      for (let i = 0; i < 90; i++) {
        const st = await api.uploadStatus(grant.uploadId).catch(() => null);
        if (st) update(name, { status: st });
        if (st && (st.stage === "INVESTIGATED" || st.stage === "REJECTED")) break;
        await new Promise((r) => setTimeout(r, 1000));
      }
      update(name, { phase: "finished" });
      window.dispatchEvent(new Event("pqr-credits"));
    } catch (e) {
      update(name, { phase: "finished", error: errorText(e) });
    }
  }

  function onFiles(list: FileList | null) {
    Array.from(list ?? []).slice(0, 5).forEach((f) => void send(f));
  }

  const samples = [
    { id: "docx", label: "Queja en Word", ext: ".docx", make: sampleDocx },
    { id: "xlsx", label: "Disputa de facturación en Excel", ext: ".xlsx", make: sampleXlsx },
    { id: "txt", label: "PQR en texto plano", ext: ".txt", make: async () => sampleTxt() },
    { id: "meme", label: "Archivo equivocado: meme reenviado", ext: ".txt", make: async () => sampleMeme() },
    { id: "blank", label: "Archivo en blanco / casi vacío", ext: ".txt", make: async () => sampleBlank() },
  ];

  return (
    <div className="grid gap-4 lg:grid-cols-[1fr_1fr]">
      <div className="space-y-4">
        <Card title="Cargar documentos PQR">
          <label
            onDragOver={(e) => { e.preventDefault(); setDrag(true); }}
            onDragLeave={() => setDrag(false)}
            onDrop={(e) => { e.preventDefault(); setDrag(false); onFiles(e.dataTransfer.files); }}
            className={cx("flex cursor-pointer flex-col items-center justify-center rounded-xl border-2 border-dashed px-6 py-10 text-center transition",
              drag ? "border-indigo-500 bg-indigo-50" : "border-slate-300 bg-slate-50 hover:border-slate-400")}>
            <input type="file" accept={ACCEPT} multiple className="sr-only" onChange={(e) => { onFiles(e.target.files); e.target.value = ""; }} />
            <span className="text-3xl" aria-hidden>📄</span>
            <span className="mt-2 font-medium text-slate-800">Arrastra un documento PQR aquí o haz clic para buscar</span>
            <span className="mt-1 text-xs text-slate-500">PDF, Word (.docx), Excel (.xlsx) o texto · hasta 5 MB</span>
          </label>
          <p className="mt-3 text-xs text-slate-500">
            Los archivos se envían directamente a un buzón cifrado mediante un enlace prefirmado de un solo uso que expira en 60 segundos.
            El formato se verifica por su contenido real (magic bytes), nunca por la extensión. Los archivos originales se eliminan tras el procesamiento y cualquier remanente expira en 24 horas.
          </p>
        </Card>

        <Card title="Documentos de ejemplo (1 clic)">
          <ul className="divide-y divide-slate-100">
            {samples.map((s) => (
              <li key={s.id} className="flex items-center justify-between gap-3 py-2.5">
                <div>
                  <p className="text-sm font-medium text-slate-900">{s.label} <span className="font-mono text-xs text-slate-400">{s.ext}</span></p>
                  <p className="text-xs text-slate-500">{s.id === "meme" ? "Prueba el triaje: tiene remitente pero no es una PQR, así que se descarta automáticamente." : s.id === "blank" ? "Prueba el triaje: se elimina al instante sin consumir créditos." : "Generado en tu navegador con contenido realista de PQR en Colombia."}</p>
                </div>
                <div className="flex shrink-0 gap-2">
                  <button onClick={async () => download(await s.make())} className="rounded-md border border-slate-300 px-2.5 py-1 text-xs hover:bg-slate-50">Descargar</button>
                  <button disabled={!!busy} onClick={async () => { setBusy(s.id); try { await send(await s.make()); } finally { setBusy(null); } }}
                    className="inline-flex items-center gap-1.5 rounded-md bg-indigo-600 px-2.5 py-1 text-xs font-semibold text-white disabled:opacity-60">
                    {busy === s.id && <Spinner className="h-3 w-3" />} Enviar
                  </button>
                </div>
              </li>
            ))}
          </ul>
        </Card>
      </div>

      <Card title="Estado del procesamiento">
        {items.length === 0 && <p className="text-sm text-slate-500">Aquí aparecerán los documentos cargados y su avance paso a paso.</p>}
        <ul className="space-y-3">
          {items.map((it) => <UploadRow key={it.name} item={it} />)}
        </ul>
      </Card>
    </div>
  );
}

function UploadRow({ item }: { item: UploadItem }) {
  const st = item.status;
  const fallback: StepState[] = item.error ? ["failed", "pending", "pending", "pending"]
    : item.phase === "signing" || item.phase === "uploading" ? ["active", "pending", "pending", "pending"] : ["done", "active", "pending", "pending"];
  const steps = st?.steps ?? (["uploaded", "extracted", "ingested", "investigated"] as const).map((key, i) => ({ key, state: fallback[i] }));
  return (
    <li className="rounded-lg border border-slate-200 p-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="truncate text-sm font-medium text-slate-900">{item.name}</p>
        <span className="text-xs text-slate-500">{(item.size / 1024).toFixed(1)} KB{st?.format ? ` · ${st.format.toUpperCase()}` : ""}</span>
      </div>
      <ol className="mt-3 grid grid-cols-2 gap-2 sm:grid-cols-4" aria-label="Estado del flujo">
        {steps.map((s) => (
          <li key={s.key} className={cx("flex items-center gap-1.5 rounded-md px-2 py-1.5 text-[11px] font-medium",
            s.state === "done" ? "bg-emerald-50 text-emerald-800" : s.state === "active" ? "bg-indigo-50 text-indigo-700"
              : s.state === "failed" ? "bg-rose-50 text-rose-700" : "bg-slate-50 text-slate-400")}>
            <span aria-hidden>{s.state === "done" ? "✓" : s.state === "failed" ? "✕" : s.state === "active" ? "…" : "○"}</span>
            {stepLabels[s.key]}
          </li>
        ))}
      </ol>
      {item.error && <div className="mt-2"><Alert>{item.error}</Alert></div>}
      {st?.stage === "REJECTED" && (
        <div className="mt-2"><Alert title="Documento rechazado">{reasonText[st.reason ?? ""] ?? st.reason}</Alert></div>
      )}
      {st?.caseId && (
        <p className="mt-2 text-xs text-slate-600">
          Caso {st.radicadoNumber ?? ""} · {st.caseStatus === "REJECTED_SECURITY" ? "bloqueado por controles de seguridad" : st.caseStatus === "REJECTED_IRRELEVANT" ? "descartado automáticamente (no es PQR)" : st.stage === "INVESTIGATED" ? "lista para revisión" : "en investigación"} ·{" "}
          <Link href="/dashboard" className="font-medium text-indigo-600 hover:underline">Abrir en la bandeja →</Link>
        </p>
      )}
    </li>
  );
}
