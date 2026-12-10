"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useRef, useState } from "react";
import { ApiError, AUTH_MODE, authApi, errorText, type SignUpInput } from "@/lib/api";
import { useSession } from "@/components/AppShell";
import { Alert, Field, inputCls, Logo, Spinner } from "@/components/ui";
import { cx } from "@/lib/format";

const outcomes = [
  { t: "Zero missed legal deadlines", d: "Every PQR gets its legal due date in Colombian business days, holidays included, with alerts before it is at risk." },
  { t: "Automatic multi-department routing", d: "Billing, maintenance and legal each receive their share of a complaint the moment it arrives." },
  { t: "Investigation before anyone opens the ticket", d: "Account balances, warranties and adjustments are checked against your systems and summarised for the specialist." },
  { t: "Instant, immutable audit trail", d: "Who approved what, and when, is recorded automatically and archived with every response." },
];

const steps = [
  { n: "1", t: "Keep your current intake", d: "Your web forms, email and CRM forward each request. Residents and customers change nothing." },
  { n: "2", t: "We classify, route and investigate", d: "Petición, queja, reclamo or recurso; the right departments; the legal deadline; and a draft answer." },
  { n: "3", t: "Your team approves and responds", d: "A specialist reviews and approves. The customer and every department involved are notified." },
];

const trust = [
  { t: "Personal data encrypted", d: "Names and emails are encrypted at rest and masked on screen, aligned with Habeas Data (Ley 1581)." },
  { t: "Malicious files blocked", d: "Dangerous attachments are rejected before anyone, or any AI, reads them." },
  { t: "Role-based access", d: "Admins manage the workspace; specialists only see the cases routed to their department." },
];

const plans = [
  { name: "Free trial", price: "$0", unit: "5 PQRs included", cta: true },
  { name: "Starter", price: "$25", unit: "50 PQRs · $0.50 each" },
  { name: "Growth", price: "$80", unit: "200 PQRs · $0.40 each" },
  { name: "Scale", price: "$300", unit: "1,000 PQRs · $0.30 each" },
];

type Tab = "signin" | "signup" | "reset";

export default function Landing() {
  const router = useRouter();
  const s = useSession();
  const formRef = useRef<HTMLDivElement>(null);
  const [tab, setTab] = useState<Tab>("signup");
  const [busy, setBusy] = useState<string | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [errCode, setErrCode] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [resetStep, setResetStep] = useState<"request" | "confirm">("request");
  const [reset, setReset] = useState({ email: "", code: "", newPassword: "", confirm: "" });
  const [sandboxErr, setSandboxErr] = useState<string | null>(null);
  const [deletedNotice, setDeletedNotice] = useState(false);
  // The sandbox is offered only when the backend says it is on (SANDBOX_ENABLED at deploy time).
  const [sandboxOn, setSandboxOn] = useState(false);
  useEffect(() => {
    let live = true;
    authApi.config().then((c) => { if (live) setSandboxOn(c.sandboxEnabled === true); }).catch(() => {});
    return () => { live = false; };
  }, []);
  useEffect(() => {
    if (window.sessionStorage.getItem("pqr.accountDeleted") === "1") {
      window.sessionStorage.removeItem("pqr.accountDeleted");
      setDeletedNotice(true); // eslint-disable-line react-hooks/set-state-in-effect
    }
  }, []);
  const [needsNewPassword, setNeedsNewPassword] = useState(false);
  const [signin, setSignin] = useState({ email: "", password: "", newPassword: "" });
  const [signup, setSignup] = useState<SignUpInput>({ companyName: "", nitOrTaxId: "", fullName: "", email: "", password: "" });

  const openForm = (t: Tab) => {
    setTab(t);
    setErr(null);
    setErrCode(null);
    formRef.current?.scrollIntoView({ behavior: "smooth", block: "center" });
  };

  async function run(kind: string, fn: () => Promise<unknown>) {
    setBusy(kind);
    setErr(null);
    setErrCode(null);
    try {
      await fn();
    } catch (e) {
      setErr(errorText(e));
      setErrCode(e instanceof ApiError ? e.code : null);
    } finally {
      setBusy(null);
    }
  }

  const doSignUp = (e: React.FormEvent) => {
    e.preventDefault();
    run("signup", async () => {
      const r = await authApi.signUp(signup);
      if ("needsNewPassword" in r) throw new Error("Please sign in to finish setting up your account.");
      // Read once by the dashboard's welcome banner.
      window.sessionStorage.setItem("pqr.welcome", (r.tenant.creditsBalance ?? 0) > 0 ? "trial" : "no-trial");
      router.push("/dashboard");
    });
  };

  const doSignIn = (e: React.FormEvent) => {
    e.preventDefault();
    run("signin", async () => {
      const r = await authApi.signIn(signin.email, signin.password, needsNewPassword ? signin.newPassword : undefined);
      if ("needsNewPassword" in r) {
        setNeedsNewPassword(true);
        return;
      }
      router.push("/dashboard");
    });
  };

  const startReset = (email: string) => {
    setReset({ email, code: "", newPassword: "", confirm: "" });
    setResetStep("request");
    setNotice(null);
    openForm("reset");
  };

  const doForgot = (e: React.FormEvent) => {
    e.preventDefault();
    run("forgot", async () => {
      await authApi.forgotPassword(reset.email);
      setResetStep("confirm");
    });
  };

  const doReset = (e: React.FormEvent) => {
    e.preventDefault();
    run("reset", async () => {
      if (reset.newPassword !== reset.confirm) throw new Error("The two passwords don't match.");
      await authApi.resetPassword(reset.email, reset.code, reset.newPassword);
      setSignin({ email: reset.email, password: "", newPassword: "" });
      setNeedsNewPassword(false);
      setTab("signin");
      setNotice("Password updated. Sign in with your new password.");
    });
  };

  const sandbox = async (role: "ADMIN" | "SPECIALIST") => {
    setBusy("sandbox-" + role);
    setSandboxErr(null);
    try {
      await authApi.sandbox(role);
      router.push("/dashboard");
    } catch (e) {
      setSandboxErr(errorText(e));
    } finally {
      setBusy(null);
    }
  };

  return (
    <div className="min-h-screen bg-white">
      <header className="sticky top-0 z-30 border-b border-slate-100 bg-white/90 backdrop-blur">
        <div className="mx-auto flex max-w-6xl items-center justify-between px-4 py-3">
          <Logo />
          <nav className="hidden items-center gap-6 text-sm text-slate-600 md:flex">
            <a href="#how" className="hover:text-slate-900">How it works</a>
            <a href="#security" className="hover:text-slate-900">Security</a>
            <a href="#pricing" className="hover:text-slate-900">Pricing</a>
          </nav>
          <div className="flex items-center gap-2">
            {s ? (
              <Link href="/dashboard" className="rounded-lg bg-slate-900 px-4 py-2 text-sm font-semibold text-white">Open dashboard</Link>
            ) : (
              <>
                <button onClick={() => openForm("signin")} className="rounded-lg px-3 py-2 text-sm font-medium text-slate-700 hover:bg-slate-100">Sign in</button>
                <button onClick={() => openForm("signup")} className="rounded-lg bg-indigo-600 px-4 py-2 text-sm font-semibold text-white shadow-sm hover:bg-indigo-700">Start free trial</button>
              </>
            )}
          </div>
        </div>
      </header>

      {deletedNotice && (
        <div className="mx-auto max-w-6xl px-4 pt-4">
          <Alert tone="success" title="Your account was deleted" onClose={() => setDeletedNotice(false)}>
            All users, cases, files and settings were permanently removed. Billing totals and the security log were kept only in anonymized form.
          </Alert>
        </div>
      )}
      <section className="relative overflow-hidden bg-gradient-to-b from-indigo-50/70 via-white to-white">
        <div className="mx-auto grid max-w-6xl items-start gap-12 px-4 pb-20 pt-14 lg:grid-cols-[1.15fr_1fr]">
          <div>
            <p className="mb-4 inline-flex items-center gap-2 rounded-full border border-indigo-100 bg-white px-3 py-1 text-xs font-medium text-indigo-700">
              For property managers, HOAs and service operators in Colombia & Latam
            </p>
            <h1 className="text-4xl font-bold leading-tight tracking-tight text-slate-900 sm:text-5xl">
              Answer every PQR on time, <span className="text-indigo-600">without adding headcount.</span>
            </h1>
            <p className="mt-5 max-w-xl text-lg leading-relaxed text-slate-600">
              PQR Audit receives your peticiones, quejas y reclamos, routes them to the right departments, investigates them
              and drafts the response, so your team only reviews and approves, always inside the legal deadline.
            </p>
            <ul className="mt-8 grid gap-4 sm:grid-cols-2">
              {outcomes.map((o) => (
                <li key={o.t} className="flex gap-3">
                  <span className="mt-0.5 grid h-6 w-6 shrink-0 place-items-center rounded-full bg-emerald-100 text-xs font-bold text-emerald-700">✓</span>
                  <div>
                    <p className="font-semibold text-slate-900">{o.t}</p>
                    <p className="mt-0.5 text-sm text-slate-600">{o.d}</p>
                  </div>
                </li>
              ))}
            </ul>
            <div className="mt-9 flex flex-wrap items-center gap-3">
              <button onClick={() => openForm("signup")} className="rounded-lg bg-indigo-600 px-5 py-3 font-semibold text-white shadow-lg shadow-indigo-200 hover:bg-indigo-700">
                Start free · 5 PQR credits
              </button>
              {sandboxOn && (
                <button onClick={() => sandbox("ADMIN")} disabled={!!busy}
                  className="inline-flex items-center gap-2 rounded-lg border border-slate-300 bg-white px-5 py-3 font-semibold text-slate-700 hover:bg-slate-50 disabled:opacity-60">
                  {busy === "sandbox-ADMIN" && <Spinner />} Launch Interactive Sandbox
                </button>
              )}
            </div>
            <p className="mt-3 text-sm text-slate-500">
              No credit card required
              {sandboxOn && (
                <>
                  {" · "}
                  <button onClick={() => sandbox("SPECIALIST")} disabled={!!busy} className="font-medium text-indigo-600 hover:underline disabled:opacity-60">
                    {busy === "sandbox-SPECIALIST" ? "Opening…" : "explore the sandbox as a department specialist"}
                  </button>
                </>
              )}
            </p>
            {sandboxErr && (
              <div className="mt-4 max-w-xl"><Alert title="The sandbox could not be opened" onClose={() => setSandboxErr(null)}>{sandboxErr}</Alert></div>
            )}
          </div>

          <div ref={formRef} className="scroll-mt-24 rounded-2xl border border-slate-200 bg-white p-6 shadow-xl shadow-slate-200/60">
            <div className="mb-5 grid grid-cols-2 rounded-lg bg-slate-100 p-1 text-sm font-medium" role="tablist">
              {(["signin", "signup"] as Tab[]).map((t) => (
                <button key={t} role="tab" aria-selected={tab === t || (t === "signin" && tab === "reset")} onClick={() => { setTab(t); setErr(null); setErrCode(null); }}
                  className={cx("rounded-md py-2", tab === t || (t === "signin" && tab === "reset") ? "bg-white text-slate-900 shadow-sm" : "text-slate-500 hover:text-slate-700")}>
                  {t === "signin" ? "Sign in" : "Create company workspace"}
                </button>
              ))}
            </div>

            {notice && !err && (
              <div className="mb-4 rounded-lg border border-emerald-200 bg-emerald-50 px-3 py-2 text-sm text-emerald-800" role="status">{notice}</div>
            )}
            {err && (
              <div className="mb-4">
                <Alert title={tab === "signin" ? "Could not sign you in" : tab === "reset" ? "Could not reset your password" : "Could not create your workspace"}
                  onClose={() => { setErr(null); setErrCode(null); }}>
                  {err}
                  {tab === "signup" && (errCode === "nit_taken" || errCode === "email_taken") && (
                    <span className="mt-2 flex flex-wrap gap-3">
                      <button type="button" className="font-semibold underline" onClick={() => { setSignin({ ...signin, email: signup.email }); openForm("signin"); }}>Sign in</button>
                      <button type="button" className="font-semibold underline" onClick={() => startReset(signup.email)}>Reset my password</button>
                    </span>
                  )}
                </Alert>
              </div>
            )}

            {tab === "reset" ? (
              resetStep === "request" ? (
                <form onSubmit={doForgot} className="space-y-3">
                  <p className="text-sm text-slate-600">Enter your work email and we will send you a 6-digit code to choose a new password.</p>
                  <Field label="Work email">
                    <input required type="email" className={inputCls} autoComplete="email" value={reset.email}
                      onChange={(e) => setReset({ ...reset, email: e.target.value })} />
                  </Field>
                  <button disabled={!!busy} className="flex w-full items-center justify-center gap-2 rounded-lg bg-slate-900 py-2.5 font-semibold text-white hover:bg-slate-800 disabled:opacity-70">
                    {busy === "forgot" ? <><Spinner /> Sending code…</> : "Send reset code"}
                  </button>
                  <p className="text-center text-xs text-slate-500">
                    <button type="button" onClick={() => openForm("signin")} className="font-medium text-indigo-600 hover:underline">Back to sign in</button>
                  </p>
                </form>
              ) : (
                <form onSubmit={doReset} className="space-y-3">
                  <p className="text-sm text-slate-600">
                    If <span className="font-medium text-slate-900">{reset.email}</span> has an account, a 6-digit code is on its way. Check your spam folder too.
                    {AUTH_MODE !== "cognito" && <span className="block text-xs text-slate-500">Local mode: the email is written to local-data/outbox.jsonl.</span>}
                  </p>
                  <Field label="Code from the email">
                    <input required inputMode="numeric" autoComplete="one-time-code" pattern="[0-9]{6}" maxLength={6} className={inputCls} value={reset.code}
                      onChange={(e) => setReset({ ...reset, code: e.target.value.replace(/\D/g, "") })} />
                  </Field>
                  <Field label="New password" hint="At least 10 characters, mixing upper and lower case, numbers and symbols.">
                    <input required type="password" minLength={10} className={inputCls} autoComplete="new-password" value={reset.newPassword}
                      onChange={(e) => setReset({ ...reset, newPassword: e.target.value })} />
                  </Field>
                  <Field label="Repeat new password">
                    <input required type="password" minLength={10} className={inputCls} autoComplete="new-password" value={reset.confirm}
                      onChange={(e) => setReset({ ...reset, confirm: e.target.value })} />
                  </Field>
                  <button disabled={!!busy} className="flex w-full items-center justify-center gap-2 rounded-lg bg-slate-900 py-2.5 font-semibold text-white hover:bg-slate-800 disabled:opacity-70">
                    {busy === "reset" ? <><Spinner /> Saving…</> : "Set new password"}
                  </button>
                  <p className="flex justify-center gap-4 text-xs text-slate-500">
                    <button type="button" disabled={!!busy} onClick={() => run("forgot", () => authApi.forgotPassword(reset.email))} className="font-medium text-indigo-600 hover:underline">Send a new code</button>
                    <button type="button" onClick={() => openForm("signin")} className="font-medium text-indigo-600 hover:underline">Back to sign in</button>
                  </p>
                </form>
              )
            ) : tab === "signup" ? (
              <form onSubmit={doSignUp} className="space-y-3">
                <Field label="Company name">
                  <input required className={inputCls} placeholder="Administración Conjunto Altos del Río" value={signup.companyName}
                    onChange={(e) => setSignup({ ...signup, companyName: e.target.value })} />
                </Field>
                <Field label="NIT / Tax ID">
                  <input required className={inputCls} placeholder="900.555.123-4" value={signup.nitOrTaxId}
                    onChange={(e) => setSignup({ ...signup, nitOrTaxId: e.target.value })} />
                </Field>
                <div className="grid gap-3 sm:grid-cols-2">
                  <Field label="Your full name">
                    <input required className={inputCls} placeholder="Laura Méndez" autoComplete="name" value={signup.fullName}
                      onChange={(e) => setSignup({ ...signup, fullName: e.target.value })} />
                  </Field>
                  <Field label="Work email">
                    <input required type="email" className={inputCls} placeholder="laura@empresa.co" autoComplete="email" value={signup.email}
                      onChange={(e) => setSignup({ ...signup, email: e.target.value })} />
                  </Field>
                </div>
                <Field label="Password" hint="At least 10 characters, mixing letters, numbers or symbols.">
                  <input required type="password" minLength={10} className={inputCls} autoComplete="new-password" value={signup.password}
                    onChange={(e) => setSignup({ ...signup, password: e.target.value })} />
                </Field>
                <button disabled={!!busy} className="flex w-full items-center justify-center gap-2 rounded-lg bg-indigo-600 py-2.5 font-semibold text-white hover:bg-indigo-700 disabled:opacity-70">
                  {busy === "signup" ? <><Spinner /> Creating your workspace…</> : "Create workspace"}
                </button>
                <p className="text-center text-xs text-slate-500">You become the workspace administrator. 5 free PQR credits included.</p>
              </form>
            ) : (
              <form onSubmit={doSignIn} className="space-y-3">
                <Field label="Work email">
                  <input required type="email" className={inputCls} autoComplete="email" value={signin.email}
                    onChange={(e) => setSignin({ ...signin, email: e.target.value })} />
                </Field>
                <Field label={needsNewPassword ? "Temporary password" : "Password"}
                  hint={needsNewPassword ? undefined : <button type="button" onClick={() => startReset(signin.email)} className="font-medium text-indigo-600 hover:underline">Forgot password?</button>}>
                  <input required type="password" className={inputCls} autoComplete="current-password" value={signin.password}
                    onChange={(e) => setSignin({ ...signin, password: e.target.value })} />
                </Field>
                {needsNewPassword && (
                  <Field label="Choose a new password" hint="Your administrator invited you with a temporary password.">
                    <input required type="password" minLength={10} className={inputCls} autoComplete="new-password" value={signin.newPassword}
                      onChange={(e) => setSignin({ ...signin, newPassword: e.target.value })} />
                  </Field>
                )}
                <button disabled={!!busy} className="flex w-full items-center justify-center gap-2 rounded-lg bg-slate-900 py-2.5 font-semibold text-white hover:bg-slate-800 disabled:opacity-70">
                  {busy === "signin" ? <><Spinner /> Signing in…</> : needsNewPassword ? "Set password & sign in" : "Sign in"}
                </button>
                <p className="text-center text-xs text-slate-500">
                  New company? <button type="button" onClick={() => setTab("signup")} className="font-medium text-indigo-600 hover:underline">Create a workspace</button>
                </p>
              </form>
            )}
          </div>
        </div>
      </section>

      <section id="how" className="border-t border-slate-100 py-20">
        <div className="mx-auto max-w-6xl px-4">
          <h2 className="text-center text-3xl font-bold tracking-tight text-slate-900">From inbox to approved response in minutes</h2>
          <p className="mx-auto mt-3 max-w-2xl text-center text-slate-600">No migration, no new portal for your customers.</p>
          <div className="mt-12 grid gap-6 md:grid-cols-3">
            {steps.map((s) => (
              <div key={s.n} className="rounded-2xl border border-slate-200 bg-white p-6">
                <span className="grid h-9 w-9 place-items-center rounded-full bg-indigo-600 text-sm font-bold text-white">{s.n}</span>
                <h3 className="mt-4 font-semibold text-slate-900">{s.t}</h3>
                <p className="mt-2 text-sm text-slate-600">{s.d}</p>
              </div>
            ))}
          </div>
        </div>
      </section>

      <section id="security" className="bg-slate-50 py-20">
        <div className="mx-auto max-w-6xl px-4">
          <h2 className="text-center text-3xl font-bold tracking-tight text-slate-900">Built for regulated customer service</h2>
          <div className="mt-12 grid gap-6 md:grid-cols-3">
            {trust.map((t) => (
              <div key={t.t} className="rounded-2xl border border-slate-200 bg-white p-6">
                <h3 className="font-semibold text-slate-900">{t.t}</h3>
                <p className="mt-2 text-sm text-slate-600">{t.d}</p>
              </div>
            ))}
          </div>
        </div>
      </section>

      <section id="pricing" className="py-20">
        <div className="mx-auto max-w-6xl px-4">
          <h2 className="text-center text-3xl font-bold tracking-tight text-slate-900">Pay only for the PQRs you process</h2>
          <p className="mx-auto mt-3 max-w-xl text-center text-slate-600">Credits never expire. No seats, no monthly minimum.</p>
          <div className="mt-12 grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
            {plans.map((p) => (
              <div key={p.name} className={cx("rounded-2xl border p-6", p.cta ? "border-indigo-300 bg-indigo-50/50 ring-1 ring-indigo-200" : "border-slate-200")}>
                <p className="font-semibold text-slate-900">{p.name}</p>
                <p className="mt-2 text-3xl font-bold text-slate-900">{p.price}</p>
                <p className="mt-1 text-sm text-slate-600">{p.unit}</p>
                {p.cta && (
                  <button onClick={() => openForm("signup")} className="mt-4 w-full rounded-lg bg-indigo-600 py-2 text-sm font-semibold text-white hover:bg-indigo-700">Start free</button>
                )}
              </div>
            ))}
          </div>
        </div>
      </section>

      <footer className="border-t border-slate-200 py-8">
        <div className="mx-auto flex max-w-6xl flex-wrap items-center justify-between gap-3 px-4 text-sm text-slate-500">
          <Logo className="text-sm" />
          <p>© 2026 PQR Audit · Made for Latin American customer service teams</p>
          <a href="https://github.com/Nggerizo97/pqr-mpc-audit" className="text-slate-400 hover:text-slate-600">Open source · MIT</a>
        </div>
      </footer>
    </div>
  );
}
