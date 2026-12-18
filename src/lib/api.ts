// Console API client. The same Go handlers serve local mode (HMAC session
// tokens after an email + password sign-in) and AWS (Cognito ID tokens).
// No AWS credentials, raw API keys or unmasked PII ever reach the browser.
import type {
  PurgeReport,
  UploadStatus,
  ApiKey, AuditEntry, BillingEntry, ContactReveal, CreditPack, DepartmentArea, Me, McpTraceLog, Notification, PqrCase, PublicCase, Role, UserView,
  JurisdictionCatalog, KpiMetric, KpiView, KpiWindow,
} from "./types";

export const API_BASE = (process.env.NEXT_PUBLIC_API_BASE_URL ?? "http://localhost:8080").replace(/\/$/, "");
/** The build rejects bad values; this also stops a bad value from being fetched as a relative path. */
const API_BASE_OK = /^https?:\/\/[^/\s]+/i.test(API_BASE);
export const AUTH_MODE: "local" | "cognito" = process.env.NEXT_PUBLIC_AUTH_MODE === "cognito" ? "cognito" : "local";

const SESSION_KEY = "pqr.session.v2";

/** kind "token": bearer issued by our backend (local mode or sandbox); "cognito": Amplify-managed tokens. */
export interface Session {
  kind: "token" | "cognito";
  token?: string;
  role: Role;
  companyName: string;
  emailMasked: string;
}

// Tab-scoped storage: sessions do not outlive the browser tab.
export const session = {
  get(): Session | null {
    if (typeof window === "undefined") return null;
    try {
      return JSON.parse(window.sessionStorage.getItem(SESSION_KEY) ?? "null");
    } catch {
      return null;
    }
  },
  set(s: Session) {
    window.sessionStorage.setItem(SESSION_KEY, JSON.stringify(s));
    window.dispatchEvent(new Event("pqr-session"));
  },
  clear() {
    window.sessionStorage.removeItem(SESSION_KEY);
    window.dispatchEvent(new Event("pqr-session"));
  },
};

export class ApiError extends Error {
  constructor(public status: number, public code: string, message: string, public body?: unknown) {
    super(message);
  }
}

/** Thrown when the backend cannot be reached at all (network/CORS/server down). */
export class NetworkError extends Error {
  constructor() {
    super(`No pudimos conectarnos con el servicio PQR Audit (${API_BASE}). Verifica tu conexión o inténtalo nuevamente en unos segundos.`);
  }
}

async function bearer(): Promise<string | undefined> {
  const s = session.get();
  if (!s) return undefined;
  if (s.kind === "cognito") {
    const { cognitoIdToken } = await import("./cognito");
    return cognitoIdToken();
  }
  return s.token;
}

// Coalesce concurrent identical GET requests across mounted components.
const inFlightGets = new Map<string, Promise<unknown>>();

async function call<T>(method: string, path: string, body?: unknown, auth = true, token?: string): Promise<T> {
  if (method === "GET" && body === undefined) {
    const key = `${auth ? "1" : "0"}:${token ?? ""}:${path}`;
    const existing = inFlightGets.get(key) as Promise<T> | undefined;
    if (existing) return existing;
    const req = performCall<T>(method, path, body, auth, token).finally(() => {
      inFlightGets.delete(key);
    });
    inFlightGets.set(key, req);
    return req;
  }
  return performCall<T>(method, path, body, auth, token);
}

async function performCall<T>(method: string, path: string, body?: unknown, auth = true, token?: string): Promise<T> {
  const headers: Record<string, string> = { "Content-Type": "application/json" };
  const t = token ?? (auth ? await bearer() : undefined);
  if (t) headers.Authorization = `Bearer ${t}`;
  if (!API_BASE_OK) {
    throw new ApiError(0, "misconfigured", "Este sitio aún no está conectado al servicio PQR Audit (dirección de API no válida). Contacta al equipo de soporte.");
  }
  let res: Response;
  try {
    res = await fetch(`${API_BASE}${path}`, {
      method, headers, body: body === undefined ? undefined : JSON.stringify(body), cache: "no-store",
    });
  } catch {
    throw new NetworkError();
  }
  const text = await res.text();
  let json: { error?: { code?: string; message?: string } } & Record<string, unknown> = {};
  try {
    json = text ? JSON.parse(text) : {};
  } catch {
    throw new ApiError(res.status, "bad_response", `Respuesta inesperada del servidor (HTTP ${res.status}).`);
  }
  if (!res.ok) {
    if (res.status === 401 && auth) {
      const wasCognito = session.get()?.kind === "cognito";
      session.clear();
      if (wasCognito) void import("./cognito").then((m) => m.cognitoSignOut()).catch(() => {}); // end both sessions
    }
    throw new ApiError(res.status, json?.error?.code ?? "error", json?.error?.message ?? res.statusText, json);
  }
  return json as T;
}

const API_ERROR_ES: Record<string, string> = {
  invalid_credentials: "Correo electrónico o contraseña incorrectos.",
  unauthenticated: "Tu sesión expiró o no es válida. Inicia sesión nuevamente.",
  forbidden: "Esta sección solo está disponible para administradores del espacio de trabajo.",
  not_found: "No encontramos el recurso solicitado.",
  conflict: "El registro cambió mientras lo consultabas. Recarga la página e inténtalo de nuevo.",
  invalid_state: "Esta acción no está disponible para el estado actual del caso.",
  payment_required: "No tienes créditos disponibles. Recarga tu saldo en Facturación para seguir procesando PQR.",
  payload_too_large: "El archivo o la solicitud supera el límite máximo de 5 MB.",
  rate_limited: "Demasiados intentos. Espera unos minutos e inténtalo de nuevo.",
  too_many_attempts: "Demasiados intentos fallidos. Espera 15 minutos e inténtalo nuevamente.",
  email_taken: "Ya existe una cuenta registrada con ese correo electrónico. Inicia sesión en su lugar.",
  nit_taken: "Ya existe un espacio de trabajo para este NIT. Si lo creaste tú, inicia sesión; de lo contrario, solicita una invitación al administrador en Configuración → Equipo y permisos.",
  weak_password: "La contraseña debe tener al menos 10 caracteres y combinar letras, números o símbolos.",
  account_disabled: "Esta cuenta fue desactivada por el administrador del espacio de trabajo.",
  service_canceled: "El servicio de este espacio de trabajo fue cancelado; no se permiten nuevas operaciones.",
  service_unavailable: "Esta organización ya no recibe respuestas a través del portal.",
  sandbox_disabled: "El entorno de pruebas interactivo no está habilitado en este despliegue.",
  identity_unavailable: "No fue posible conectar con el proveedor de identidad en este momento. Inténtalo de nuevo.",
  window_closed: "El plazo de 5 días hábiles para confirmar u objetar esta respuesta ya finalizó y el caso quedó cerrado.",
  already_objected: "Tu objeción ya fue recibida y se encuentra en segunda revisión.",
  already_closed: "Este caso ya se encuentra cerrado.",
  already_sent: "Este correo ya fue entregado anteriormente.",
  second_review_required: "El peticionario presentó una objeción: debes emitir la respuesta complementaria motivada antes de cerrar el caso.",
  conformity_window_open: "La ventana de conformidad de 5 días hábiles sigue abierta; el caso se cerrará automáticamente al vencerse sin objeciones.",
  clarification_window_closed: "Ya venció el plazo legal de 10 días hábiles desde la radicación para solicitar aclaración (Ley 1755, art. 17).",
  respond_window_open: "El peticionario aún está dentro del plazo de un mes para enviar la información solicitada.",
  invalid_token: "El enlace de seguimiento no es válido o ha expirado.",
  rejected_security: "Un adjunto no superó la inspección de seguridad y el caso fue marcado como rechazado por seguridad.",
  invalid_api_key: "La clave API (X-API-Key) falta, es inválida o fue revocada.",
  unavailable: "El servicio de entrega de correos no está configurado en este entorno.",
  bad_request: "La solicitud no tiene un formato válido. Verifica los datos e inténtalo de nuevo.",
  internal: "Ocurrió un error interno del servidor. Inténtalo nuevamente en unos instantes.",
};

const VALIDATION_TEXT_ES: [RegExp, string][] = [
  [/final response is too short/i, "La respuesta final es demasiado corta (mínimo 20 caracteres)."],
  [/supplemental response must address/i, "La respuesta complementaria debe atender la objeción y no puede ser idéntica a la respuesta anterior."],
  [/write the motivated supplemental response/i, "Escribe la respuesta complementaria motivada (mínimo 40 caracteres)."],
  [/tell us what you disagree with/i, "Indica los motivos de tu objeción o qué quedó sin resolver (mínimo 15 caracteres)."],
  [/describe what information the petitioner must provide/i, "Describe qué información debe completar el peticionario (mínimo 20 caracteres)."],
  [/paste the information the petitioner sent/i, "Pega la información enviada por el peticionario (mínimo 5 caracteres)."],
  [/company name is required/i, "El nombre de la empresa es obligatorio."],
  [/valid nit/i, "Ingresa un NIT válido (entre 6 y 15 dígitos)."],
  [/administrator's full name/i, "Ingresa el nombre completo del administrador."],
  [/valid work email/i, "Ingresa un correo corporativo válido."],
  [/department name is required/i, "El nombre del área es obligatorio."],
  [/specialist email is required/i, "El correo de alertas del área es obligatorio."],
  [/specialist email must be valid/i, "Ingresa un correo electrónico válido para el área."],
  [/internal sla must be between/i, "El SLA interno debe estar entre 1 y 30 días hábiles."],
  [/full name and a valid email are required/i, "El nombre completo y un correo electrónico válido son obligatorios."],
  [/choose the department this specialist belongs to/i, "Selecciona el departamento al que pertenece el especialista."],
  [/cannot deactivate your own account/i, "No puedes desactivar tu propia cuenta."],
  [/mcp server url/i, "La URL de integración MCP debe usar HTTPS y apuntar a un destino público válido."],
  [/subject is required/i, "El asunto de la PQR es obligatorio."],
  [/body must contain at least/i, "La descripción de la PQR debe tener al menos 10 caracteres."],
  [/remitteremail must be a valid email/i, "El correo del remitente debe ser válido (o dejarse vacío para radicación anónima)."],
  [/remitterphone must be in e\.164/i, "El teléfono del remitente debe estar en formato internacional E.164 con indicativo de país (ej. +573001234567)."],
  [/provide a reason/i, "Indica un motivo justificado (mínimo 5 caracteres) para revelar el contacto."],
  [/confirmation does not match/i, "La confirmación no coincide con el NIT de la empresa ni con DELETE."],
];

export const errorText = (e: unknown): string => {
  if (e instanceof ApiError) {
    if (e.code === "validation_error") {
      for (const [re, es] of VALIDATION_TEXT_ES) {
        if (re.test(e.message)) return es;
      }
      return e.message || "Verifica los campos obligatorios e inténtalo de nuevo.";
    }
    if (e.code === "forbidden" && /bounced or failed/i.test(e.message)) {
      return "El contacto solo puede revelarse cuando una notificación ha rebotado o fallado (o por un administrador con motivo justificado).";
    }
    if (e.code === "invalid_state" && /no encrypted petitioner contact/i.test(e.message)) {
      return "Este caso no tiene datos de contacto cifrados del peticionario para revelar.";
    }
    return API_ERROR_ES[e.code] ?? e.message;
  }
  if (e instanceof NetworkError) return e.message;
  return e instanceof Error ? e.message : String(e);
};

type AuthResponse = Me & { token?: string; created?: boolean; signInRequired?: boolean };

function remember(r: AuthResponse, kind: Session["kind"]) {
  session.set({
    kind, token: r.token, role: r.user.role, companyName: r.tenant.companyName, emailMasked: r.user.emailMasked,
  });
}

export interface SignUpInput {
  companyName: string;
  nitOrTaxId: string;
  fullName: string;
  email: string;
  password: string;
}

export const authApi = {
  config: () => call<{ mode: string; sandboxEnabled: boolean; ingestUrl?: string }>("GET", "/v1/auth/config", undefined, false),

  async signUp(input: SignUpInput) {
    const r = await call<AuthResponse>("POST", "/v1/auth/signup", input, false);
    if (r.signInRequired) return authApi.signIn(input.email, input.password);
    remember(r, "token");
    return r;
  },

  /** Returns {needsNewPassword:true} when an invited Cognito user must set a password. */
  /** Sends a password reset code by email (Cognito in AWS, the outbox locally). */
  async forgotPassword(email: string): Promise<void> {
    if (AUTH_MODE === "cognito") {
      const { cognitoForgotPassword } = await import("./cognito");
      return cognitoForgotPassword(email.trim());
    }
    await call("POST", "/v1/auth/password/forgot", { email: email.trim() }, false);
  },
  async resetPassword(email: string, code: string, newPassword: string): Promise<void> {
    if (AUTH_MODE === "cognito") {
      const { cognitoConfirmReset } = await import("./cognito");
      return cognitoConfirmReset(email.trim(), code.trim(), newPassword);
    }
    await call("POST", "/v1/auth/password/reset", { email: email.trim(), code: code.trim(), newPassword }, false);
  },
  async signIn(email: string, password: string, newPassword?: string): Promise<AuthResponse | { needsNewPassword: true }> {
    if (AUTH_MODE === "cognito") {
      const { cognitoSignIn } = await import("./cognito");
      const step = await cognitoSignIn(email, password, newPassword);
      if (step === "NEW_PASSWORD_REQUIRED") return { needsNewPassword: true };
      const { cognitoIdToken } = await import("./cognito");
      const r = await call<AuthResponse>("POST", "/v1/auth/session", {}, false, await cognitoIdToken());
      remember(r, "cognito");
      return r;
    }
    const r = await call<AuthResponse>("POST", "/v1/auth/login", { email, password }, false);
    remember(r, "token");
    return r;
  },

  async sandbox(role: Role) {
    const r = await call<AuthResponse>("POST", "/v1/auth/sandbox", { role }, false);
    remember(r, "token");
    return r;
  },

  async signOut() {
    const s = session.get();
    session.clear();
    if (s?.kind === "cognito") {
      const { cognitoSignOut } = await import("./cognito");
      await cognitoSignOut();
    }
  },
};

export const api = {
  me: () => call<Me>("GET", "/v1/console/me"),
  listCases: (opts?: { limit?: number; offset?: number }) => {
    const q = new URLSearchParams();
    q.set("limit", String(opts?.limit ?? 200));
    if (opts?.offset) q.set("offset", String(opts.offset));
    return call<{ items: PqrCase[]; total?: number; hasMore?: boolean }>("GET", `/v1/console/pqr?${q}`);
  },
  getCase: (id: string) => call<{ case: PqrCase; traces: McpTraceLog[] }>("GET", `/v1/console/pqr/${id}`),
  saveDraft: (id: string, draftResponse: string) => call<{ case: PqrCase }>("PUT", `/v1/console/pqr/${id}/draft`, { draftResponse }),
  requestClarification: (id: string, message: string) => call<{ case: PqrCase }>("POST", `/v1/console/pqr/${id}/clarification`, { message }),
  clarificationReceived: (id: string, information: string) =>
    call<{ case: PqrCase }>("POST", `/v1/console/pqr/${id}/clarification/received`, { information }),
  withdraw: (id: string) => call<{ case: PqrCase }>("POST", `/v1/console/pqr/${id}/withdraw`, {}),
  resendNotice: (id: string, kind: string) => call<{ case: PqrCase }>("POST", `/v1/console/pqr/${id}/notices/${kind}/resend`, {}),
  resendCloseEmails: (id: string) => call<{ case: PqrCase }>("POST", `/v1/console/pqr/${id}/notify/resend`, {}),
  /** Audited break-glass PII reveal (never cached or persisted in browser storage). */
  revealContact: (id: string, reason?: string) =>
    call<ContactReveal>("POST", `/v1/console/cases/${encodeURIComponent(id)}/reveal-contact`, reason?.trim() ? { reason: reason.trim() } : {}),
  approve: (id: string, finalResponse: string) =>
    call<{ case: PqrCase; notification: Notification }>("POST", `/v1/pqr/${id}/approve`, { finalResponse }),
  /** Second-level review of an objection: issues the motivated supplemental response and closes the case. */
  secondReview: (id: string, response: string) => call<{ case: PqrCase }>("POST", `/v1/console/pqr/${id}/second-review`, { response }),
  /** Closes only where the state machine allows it (expired conformity window). */
  finalize: (id: string) => call<{ case: PqrCase }>("POST", `/v1/console/pqr/${id}/finalize`, {}),

  ledger: () => call<{ items: BillingEntry[] }>("GET", "/v1/console/ledger"),
  packs: () => call<{ packs: CreditPack[] }>("GET", "/v1/billing/packs", undefined, false),
  checkout: (pack: string) => call<{ applied: boolean; balanceAfter: number }>("POST", "/v1/billing/checkout", { pack }),

  listKeys: () => call<{ items: ApiKey[] }>("GET", "/v1/console/apikeys"),
  mintKey: (label: string) => call<{ apiKey: ApiKey; rawApiKey: string }>("POST", "/v1/console/apikeys", { label }),
  revokeKey: (id: string) => call<{ revoked: boolean }>("POST", `/v1/console/apikeys/${id}/revoke`, {}),

  areas: () => call<{ items: DepartmentArea[] }>("GET", "/v1/console/areas"),
  saveArea: (id: string | undefined, a: { name: string; kind: string; specialistName: string; specialistEmail: string; slaBusinessDays: number }) =>
    id ? call<{ area: DepartmentArea }>("PUT", `/v1/console/areas/${id}`, a) : call<{ area: DepartmentArea }>("POST", "/v1/console/areas", a),
  deleteArea: (id: string) => call<{ deleted: boolean }>("DELETE", `/v1/console/areas/${id}`),
  saveAreaKpis: (id: string, activeKpis: KpiMetric[]) => call<{ area: DepartmentArea }>("PUT", `/v1/console/areas/${id}/kpis`, { activeKpis }),
  /** Served from a per-tenant snapshot (refreshed every few minutes); refresh forces a rebuild at most every 30 s. */
  kpis: (window: KpiWindow, refresh = false) =>
    call<KpiView>("GET", `/v1/console/kpis?window=${encodeURIComponent(window)}${refresh ? "&refresh=1" : ""}`),
  jurisdictions: () => call<JurisdictionCatalog>("GET", "/v1/console/jurisdictions"),
  saveSettings: (body: { mcpEndpointUrl?: string; autoTopUpEnabled: boolean }) => call<{ tenant: Me["tenant"] }>("PUT", "/v1/console/settings", body),

  team: () => call<{ items: UserView[] }>("GET", "/v1/console/team"),
  invite: (body: { fullName: string; email: string; areaId: string; role: Role; temporaryPassword: string }) =>
    call<{ user: UserView }>("POST", "/v1/console/team", body),
  deactivate: (id: string) => call<{ deactivated: boolean }>("POST", `/v1/console/team/${id}/deactivate`, {}),
  audit: () => call<{ items: AuditEntry[] }>("GET", "/v1/console/audit"),

  /** Stops the service: account becomes read-only and every API key is revoked. */
  cancelService: () => call<{ tenant: Me["tenant"]; apiKeysRevoked: number }>("POST", "/v1/console/billing/cancel", {}),
  /** Permanently purges the workspace. confirm = the company's NIT or "DELETE". */
  deleteAccount: (confirm: string) => call<{ deleted: boolean; report: PurgeReport }>("DELETE", "/v1/console/account", { confirm }),

  /** Document inbox: presigned 60 s PUT bound to tenants/{tenantId}/inbox/{uuid}. */
  uploadUrl: (filename: string, contentType: string, contentLength: number) =>
    call<{ uploadId: string; upload: { url: string; method: string; headers: Record<string, string> }; expiresInSeconds: number }>(
      "POST", "/v1/pqr/upload-url", { filename, contentType, contentLength }),
  /** 422 means the document was rejected; its body still carries the pipeline status. */
  uploadStatus: (id: string) =>
    call<UploadStatus>("GET", `/v1/pqr/uploads/${id}`).catch((e: unknown) => {
      if (e instanceof ApiError && e.status === 422 && e.body) return e.body as UploadStatus;
      throw e;
    }),

  /** Playground: runs the real webhook pipeline authenticated by the admin session (no API key in the browser). */
  async simulate(payload: unknown) {
    const started = performance.now();
    try {
      const body = await call<Record<string, unknown>>("POST", "/v1/console/playground/simulate", payload);
      return { status: 202, body, latencyMs: Math.round(performance.now() - started) };
    } catch (e) {
      if (e instanceof ApiError) return { status: e.status, body: e.body ?? { error: e.message }, latencyMs: Math.round(performance.now() - started) };
      throw e;
    }
  },
};

/** Unauthenticated petitioner portal (/consulta). */
export const publicApi = {
  lookup: (radicado: string, cred: { pin?: string; token?: string }) => {
    const q = new URLSearchParams({ radicado: radicado.trim() });
    if (cred.token) q.set("token", cred.token);
    else if (cred.pin) q.set("pin", cred.pin.trim());
    return call<{ case: PublicCase }>("GET", `/public/cases/lookup?${q}`, undefined, false);
  },
  feedback: (radicado: string, token: string, action: "CONFIRM" | "OBJECT", reason?: string) =>
    call<{ case: PublicCase }>("POST", `/public/cases/${encodeURIComponent(radicado.trim())}/feedback`, { token, action, reason: reason ?? "" }, false),
};

/** PUT the raw file straight to the (presigned) S3 inbox URL with the signed headers. */
export async function putToInbox(url: string, headers: Record<string, string>, file: File) {
  let parsed: URL;
  try {
    parsed = new URL(url);
  } catch {
    throw new ApiError(0, "invalid_upload_url", "No se puede subir el archivo a una URL de almacenamiento con formato inválido.");
  }
  const isLocalHttp = parsed.protocol === "http:" && (parsed.hostname === "localhost" || parsed.hostname === "127.0.0.1");
  if (parsed.protocol !== "https:" && !isLocalHttp) {
    throw new ApiError(0, "invalid_upload_url", "No se permite subir archivos a una dirección sin cifrado HTTPS.");
  }
  let res: Response;
  try {
    res = await fetch(parsed.toString(), { method: "PUT", headers, body: file });
  } catch {
    throw new NetworkError();
  }
  if (!res.ok) throw new ApiError(res.status, "upload_failed", `El servicio de almacenamiento rechazó la carga (HTTP ${res.status}).`);
}
