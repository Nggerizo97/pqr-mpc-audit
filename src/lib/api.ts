// Console API client. The same Go handlers serve local mode (HMAC session
// tokens after an email + password sign-in) and AWS (Cognito ID tokens).
// No AWS credentials, raw API keys or unmasked PII ever reach the browser.
import type {
  PurgeReport,
  UploadStatus,
  ApiKey, AuditEntry, BillingEntry, CreditPack, DepartmentArea, Me, McpTraceLog, Notification, PqrCase, PublicCase, Role, UserView,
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
    super(`We couldn't reach the PQR Audit service (${API_BASE}). Check your connection or try again in a moment.`);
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

async function call<T>(method: string, path: string, body?: unknown, auth = true, token?: string): Promise<T> {
  const headers: Record<string, string> = { "Content-Type": "application/json" };
  const t = token ?? (auth ? await bearer() : undefined);
  if (t) headers.Authorization = `Bearer ${t}`;
  if (!API_BASE_OK) {
    throw new ApiError(0, "misconfigured", "This site is not connected to the PQR Audit service yet (invalid API address). Please contact support.");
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
    throw new ApiError(res.status, "bad_response", `Unexpected response from the server (HTTP ${res.status}).`);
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

export const errorText = (e: unknown) =>
  e instanceof ApiError || e instanceof NetworkError ? e.message : e instanceof Error ? e.message : String(e);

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
  listCases: () => call<{ items: PqrCase[] }>("GET", "/v1/console/pqr"),
  getCase: (id: string) => call<{ case: PqrCase; traces: McpTraceLog[] }>("GET", `/v1/console/pqr/${id}`),
  saveDraft: (id: string, draftResponse: string) => call<{ case: PqrCase }>("PUT", `/v1/console/pqr/${id}/draft`, { draftResponse }),
  requestClarification: (id: string, message: string) => call<{ case: PqrCase }>("POST", `/v1/console/pqr/${id}/clarification`, { message }),
  clarificationReceived: (id: string, information: string) =>
    call<{ case: PqrCase }>("POST", `/v1/console/pqr/${id}/clarification/received`, { information }),
  withdraw: (id: string) => call<{ case: PqrCase }>("POST", `/v1/console/pqr/${id}/withdraw`, {}),
  resendNotice: (id: string, kind: string) => call<{ case: PqrCase }>("POST", `/v1/console/pqr/${id}/notices/${kind}/resend`, {}),
  resendCloseEmails: (id: string) => call<{ case: PqrCase }>("POST", `/v1/console/pqr/${id}/notify/resend`, {}),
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
    throw new ApiError(0, "invalid_upload_url", "Refusing to upload to a malformed storage URL.");
  }
  const isLocalHttp = parsed.protocol === "http:" && (parsed.hostname === "localhost" || parsed.hostname === "127.0.0.1");
  if (parsed.protocol !== "https:" && !isLocalHttp) {
    throw new ApiError(0, "invalid_upload_url", "Refusing to upload over an unencrypted storage URL.");
  }
  let res: Response;
  try {
    res = await fetch(parsed.toString(), { method: "PUT", headers, body: file });
  } catch {
    throw new NetworkError();
  }
  if (!res.ok) throw new ApiError(res.status, "upload_failed", `The storage service refused the upload (HTTP ${res.status}).`);
}
