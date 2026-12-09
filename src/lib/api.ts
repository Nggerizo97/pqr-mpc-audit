// Console API client. In local mode the dashboard talks to the Go local server
// (backend-go/cmd/local-server) with an HMAC dev session token. No AWS
// credentials ever reach the browser: in AWS the same calls go through
// AppSync with Cognito JWTs (see amplify/data/resource.ts).
import type {
  ApiKey, BillingEntry, CreditPack, DepartmentArea, McpTraceLog, PqrCase, SentEmail, Tenant,
} from "./types";

export const API_BASE = (process.env.NEXT_PUBLIC_API_BASE_URL ?? "http://localhost:8080").replace(/\/$/, "");

const TOKEN_KEY = "pqr.session";
const APIKEY_KEY = "pqr.playgroundKey";

export interface Session {
  token: string;
  user: string;
  companyName: string;
}

export const session = {
  get(): Session | null {
    if (typeof window === "undefined") return null;
    try {
      return JSON.parse(window.localStorage.getItem(TOKEN_KEY) ?? "null");
    } catch {
      return null;
    }
  },
  set(s: Session) {
    window.localStorage.setItem(TOKEN_KEY, JSON.stringify(s));
    window.dispatchEvent(new Event("pqr-session"));
  },
  clear() {
    window.localStorage.removeItem(TOKEN_KEY);
    window.sessionStorage.removeItem(APIKEY_KEY);
    window.dispatchEvent(new Event("pqr-session"));
  },
  // Raw API keys are shown once; we keep the latest one only for this browser
  // tab (sessionStorage) so the Webhook Playground can use it.
  setPlaygroundKey(k: string) {
    window.sessionStorage.setItem(APIKEY_KEY, k);
  },
  playgroundKey(): string {
    return typeof window === "undefined" ? "" : window.sessionStorage.getItem(APIKEY_KEY) ?? "";
  },
};

export class ApiError extends Error {
  constructor(public status: number, public code: string, message: string, public body?: unknown) {
    super(message);
  }
}

async function call<T>(method: string, path: string, body?: unknown, auth = true): Promise<T> {
  const headers: Record<string, string> = { "Content-Type": "application/json" };
  const s = session.get();
  if (auth && s) headers.Authorization = `Bearer ${s.token}`;
  const res = await fetch(`${API_BASE}${path}`, {
    method,
    headers,
    body: body === undefined ? undefined : JSON.stringify(body),
    cache: "no-store",
  });
  const text = await res.text();
  const json = text ? JSON.parse(text) : {};
  if (!res.ok) {
    if (res.status === 401 && auth) session.clear();
    throw new ApiError(res.status, json?.error?.code ?? "error", json?.error?.message ?? res.statusText, json);
  }
  return json as T;
}

interface AuthResponse {
  token: string;
  user: string;
  tenant?: Tenant;
  demoApiKey?: string;
  provisioned?: { tenant: Tenant; rawApiKey: string };
}

export const api = {
  demoLogin: () => call<AuthResponse>("POST", "/v1/dev/login", {}, false),
  signup: (companyName: string, nitOrTaxId: string, email: string) =>
    call<AuthResponse>("POST", "/v1/dev/signup", { companyName, nitOrTaxId, email }, false),

  me: () => call<{ tenant: Tenant; areas: DepartmentArea[]; user: string }>("GET", "/v1/console/me"),
  listCases: () => call<{ items: PqrCase[] }>("GET", "/v1/console/pqr"),
  getCase: (id: string) => call<{ case: PqrCase; traces: McpTraceLog[] }>("GET", `/v1/console/pqr/${id}`),
  saveDraft: (id: string, draftResponse: string) =>
    call<{ case: PqrCase }>("PUT", `/v1/console/pqr/${id}/draft`, { draftResponse }),
  approve: (id: string, finalResponse: string) =>
    call<{ case: PqrCase; emails: SentEmail[]; errors: string[] }>("POST", `/v1/pqr/${id}/approve`, { finalResponse }),

  ledger: () => call<{ items: BillingEntry[] }>("GET", "/v1/console/ledger"),
  packs: () => call<{ packs: CreditPack[] }>("GET", "/v1/billing/packs", undefined, false),
  checkout: (pack: string) =>
    call<{ applied: boolean; balanceAfter: number; entry?: BillingEntry }>("POST", "/v1/billing/checkout", { pack }),

  listKeys: () => call<{ items: ApiKey[] }>("GET", "/v1/console/apikeys"),
  createKey: (label: string) => call<{ apiKey: ApiKey; rawApiKey: string }>("POST", "/v1/console/apikeys", { label }),
  revokeKey: (id: string) => call<{ revoked: boolean }>("POST", `/v1/console/apikeys/${id}/revoke`, {}),

  saveArea: (a: Partial<DepartmentArea>) =>
    a.id
      ? call<{ area: DepartmentArea }>("PUT", `/v1/console/areas/${a.id}`, strip(a))
      : call<{ area: DepartmentArea }>("POST", "/v1/console/areas", strip(a)),
  deleteArea: (id: string) => call<{ deleted: boolean }>("DELETE", `/v1/console/areas/${id}`),
  saveSettings: (mcpEndpointUrl: string, autoTopUpEnabled: boolean) =>
    call<{ tenant: Tenant }>("PUT", "/v1/console/settings", { mcpEndpointUrl, autoTopUpEnabled }),
};

function strip(a: Partial<DepartmentArea>) {
  return {
    name: a.name, kind: a.kind, specialistName: a.specialistName,
    specialistEmail: a.specialistEmail, slaBusinessDays: Number(a.slaBusinessDays),
  };
}

/** Raw webhook call exactly as a client company's system would make it. */
export async function ingestWebhook(apiKey: string, payload: unknown) {
  const started = performance.now();
  const res = await fetch(`${API_BASE}/v1/pqr/ingest`, {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-API-Key": apiKey },
    body: JSON.stringify(payload),
  });
  const text = await res.text();
  let body: unknown = text;
  try {
    body = JSON.parse(text);
  } catch {}
  return { status: res.status, body, latencyMs: Math.round(performance.now() - started) };
}
