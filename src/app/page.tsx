"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { api, ApiError, session } from "@/lib/api";
import { useSession } from "@/components/AppShell";

const features = [
  { t: "Headless webhook ingestion", d: "Keep your forms and inbox. Forward each PQR to POST /v1/pqr/ingest with an X-API-Key — your customers never log in here." },
  { t: "Multi-area routing + legal SLA", d: "Classifies Petición / Queja / Reclamo / Recurso, splits work across departments (e.g. 75% Cartera / 25% Mantenimiento) and computes deadlines in Colombian business days." },
  { t: "Autonomous MCP investigation", d: "A Go worker calls your operational tools over the Model Context Protocol — concurrently — and assembles a dossier before a specialist opens the ticket." },
  { t: "Human-in-the-loop close-out", d: "Specialists review the evidence, edit the draft and click Approve & Close. Amazon SES emails the remitter and the area specialists with an audit trail." },
  { t: "Security by design", d: "Magic-byte MIME checks, PDF active-content scanner, Bedrock Guardrails (Prompt Attack = HIGH), XML isolation of untrusted text and tenant-bound MCP calls." },
  { t: "Freemium + pay-as-you-go", d: "5 free trial credits. Each PQR atomically spends one credit; at zero the webhook answers HTTP 402 until you top up." },
];

export default function Landing() {
  const router = useRouter();
  const s = useSession();
  const [busy, setBusy] = useState<string | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [form, setForm] = useState({ companyName: "", nitOrTaxId: "", email: "" });

  async function demo() {
    setBusy("demo");
    setErr(null);
    try {
      const r = await api.demoLogin();
      session.set({ token: r.token, user: r.user, companyName: r.tenant?.companyName ?? "Demo" });
      if (r.demoApiKey) session.setPlaygroundKey(r.demoApiKey);
      router.push("/dashboard");
    } catch (e) {
      setErr(e instanceof ApiError ? e.message : "Backend not reachable. Start it with: npm run dev:api");
    } finally {
      setBusy(null);
    }
  }

  async function signup(e: React.FormEvent) {
    e.preventDefault();
    setBusy("signup");
    setErr(null);
    try {
      const r = await api.signup(form.companyName, form.nitOrTaxId, form.email);
      session.set({ token: r.token, user: r.user, companyName: r.provisioned?.tenant.companyName ?? form.companyName });
      if (r.provisioned?.rawApiKey) session.setPlaygroundKey(r.provisioned.rawApiKey);
      window.sessionStorage.setItem("pqr.welcome", "1");
      router.push("/settings");
    } catch (e) {
      setErr(e instanceof ApiError ? e.message : "Backend not reachable. Start it with: npm run dev:api");
    } finally {
      setBusy(null);
    }
  }

  return (
    <div className="min-h-screen bg-gradient-to-b from-indigo-50 via-white to-white">
      <header className="mx-auto flex max-w-6xl items-center justify-between px-4 py-5">
        <div className="flex items-center gap-2 font-semibold">
          <span className="grid h-8 w-8 place-items-center rounded-lg bg-indigo-600 text-xs font-bold text-white">PQR</span>
          pqr-mcp-audit
        </div>
        {s ? (
          <Link href="/dashboard" className="rounded-md bg-slate-900 px-3 py-1.5 text-sm text-white">Open dashboard →</Link>
        ) : (
          <a href="https://github.com/Nggerizo97/pqr-mpc-audit" className="text-sm text-slate-600 hover:text-slate-900">GitHub · MIT</a>
        )}
      </header>

      <section className="mx-auto grid max-w-6xl gap-10 px-4 pb-16 pt-8 lg:grid-cols-[1.3fr_1fr]">
        <div>
          <p className="mb-3 inline-block rounded-full bg-indigo-100 px-3 py-1 text-xs font-medium text-indigo-700">
            Built on AWS Amplify Gen 2 · Go Lambdas · Amazon Bedrock · MCP
          </p>
          <h1 className="text-4xl font-bold tracking-tight text-slate-900 sm:text-5xl">
            Resolve every PQR before the legal deadline — <span className="text-indigo-600">without changing your intake.</span>
          </h1>
          <p className="mt-5 max-w-2xl text-lg text-slate-600">
            A headless engine for property managers, HOAs (<i>propiedad horizontal</i>) and service operators in Latin America.
            It classifies, routes, investigates and drafts responses to Peticiones, Quejas y Reclamos while tracking
            <i> días hábiles</i> to avoid fines and <i>silencio administrativo positivo</i>.
          </p>
          <div className="mt-8 flex flex-wrap gap-3">
            <button onClick={demo} disabled={!!busy} className="rounded-lg bg-indigo-600 px-5 py-3 font-semibold text-white shadow-lg shadow-indigo-200 hover:bg-indigo-700 disabled:opacity-60">
              {busy === "demo" ? "Signing in…" : "⚡ 1-Click Judge Demo Login"}
            </button>
            <a href="#signup" className="rounded-lg border border-slate-300 bg-white px-5 py-3 font-semibold text-slate-700 hover:bg-slate-50">
              Start free trial (5 credits)
            </a>
          </div>
          {err && <p className="mt-4 rounded-md bg-rose-50 px-3 py-2 text-sm text-rose-700">{err}</p>}
          <pre className="mt-8 overflow-x-auto rounded-xl bg-slate-950 p-4 text-xs leading-relaxed text-slate-200">{`curl -X POST $API/v1/pqr/ingest \\
  -H "X-API-Key: sk_test_…" -H "Content-Type: application/json" \\
  -d '{"remitterName":"Ana Gómez","remitterEmail":"ana@example.co",
       "customerRef":"APT-1204","subject":"Doble cobro y filtración",
       "body":"Me cobraron dos veces la administración de octubre…"}'

→ 202 {"radicadoNumber":"PQR-2026-00042","status":"RECEIVED","creditsRemaining":4}`}</pre>
        </div>

        <form id="signup" onSubmit={signup} className="h-fit rounded-2xl border border-slate-200 bg-white p-6 shadow-sm">
          <h2 className="text-lg font-semibold">Create your company workspace</h2>
          <p className="mb-4 mt-1 text-sm text-slate-500">5 free PQR credits, 3 default departments and a test API key.</p>
          {[
            { k: "companyName", l: "Company name", p: "Administración Conjunto Altos del Río" },
            { k: "nitOrTaxId", l: "NIT / Tax ID", p: "900.555.123-4" },
            { k: "email", l: "Work email", p: "admin@empresa.co", type: "email" },
          ].map((f) => (
            <label key={f.k} className="mb-3 block text-sm">
              <span className="mb-1 block font-medium text-slate-700">{f.l}</span>
              <input required type={f.type ?? "text"} placeholder={f.p} value={form[f.k as keyof typeof form]}
                onChange={(e) => setForm({ ...form, [f.k]: e.target.value })}
                className="w-full rounded-md border border-slate-300 px-3 py-2 outline-none focus:border-indigo-500 focus:ring-2 focus:ring-indigo-100" />
            </label>
          ))}
          <button disabled={!!busy} className="mt-2 w-full rounded-lg bg-slate-900 py-2.5 font-semibold text-white hover:bg-slate-800 disabled:opacity-60">
            {busy === "signup" ? "Provisioning…" : "Create workspace"}
          </button>
          <p className="mt-3 text-xs text-slate-400">Local mode: sign-up runs the same provisioning as the Cognito PostConfirmation trigger.</p>
        </form>
      </section>

      <section className="mx-auto grid max-w-6xl gap-4 px-4 pb-20 sm:grid-cols-2 lg:grid-cols-3">
        {features.map((f) => (
          <div key={f.t} className="rounded-xl border border-slate-200 bg-white p-5">
            <h3 className="font-semibold text-slate-900">{f.t}</h3>
            <p className="mt-2 text-sm text-slate-600">{f.d}</p>
          </div>
        ))}
      </section>
      <footer className="border-t border-slate-200 py-6 text-center text-xs text-slate-400">MIT License · AWS Amplify your Ideas · #commercial-potential</footer>
    </div>
  );
}
