"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useRef, useState } from "react";
import { ApiError, AUTH_MODE, authApi, errorText, type SignUpInput } from "@/lib/api";
import { useSession } from "@/components/AppShell";
import { Alert, Field, inputCls, Logo, Spinner } from "@/components/ui";
import { SiteFooter } from "@/components/Footer";
import { cx } from "@/lib/format";
import { LanguageToggle, useI18n } from "@/components/LanguageProvider";

type Tab = "signin" | "signup" | "reset";

export default function Landing() {
  const router = useRouter();
  const s = useSession();
  const { t } = useI18n();
  const L = t.landing, A = t.auth;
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
  // El entorno sandbox solo se ofrece cuando el backend confirma que SANDBOX_ENABLED está activo.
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
  const [acceptLegal, setAcceptLegal] = useState(false);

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
    if (!acceptLegal) {
      setErr(A.errConsent);
      return;
    }
    run("signup", async () => {
      const r = await authApi.signUp(signup);
      if ("needsNewPassword" in r) throw new Error(A.errFinishSetup);
      // Leído una sola vez por el banner de bienvenida del panel principal.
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
      if (reset.newPassword !== reset.confirm) throw new Error(A.errMismatch);
      await authApi.resetPassword(reset.email, reset.code, reset.newPassword);
      setSignin({ email: reset.email, password: "", newPassword: "" });
      setNeedsNewPassword(false);
      setTab("signin");
      setNotice(A.passwordUpdated);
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
            <a href="#como-funciona" className="hover:text-slate-900">{L.navHow}</a>
            <a href="#seguridad" className="hover:text-slate-900">{L.navSecurity}</a>
            <a href="#precios" className="hover:text-slate-900">{L.navPricing}</a>
            <Link href="/consulta" className="hover:text-slate-900">{L.navLookup}</Link>
          </nav>
          <div className="flex items-center gap-2">
            <LanguageToggle />
            {s ? (
              <Link href="/dashboard" className="rounded-lg bg-slate-900 px-4 py-2 text-sm font-semibold text-white">{L.goInbox}</Link>
            ) : (
              <>
                <button type="button" onClick={() => openForm("signin")} className="rounded-lg px-3 py-2 text-sm font-medium text-slate-700 hover:bg-slate-100">{L.signIn}</button>
                <button type="button" onClick={() => openForm("signup")} className="rounded-lg bg-indigo-600 px-4 py-2 text-sm font-semibold text-white shadow-sm hover:bg-indigo-700">{L.freeTrial}</button>
              </>
            )}
          </div>
        </div>
      </header>

      {deletedNotice && (
        <div className="mx-auto max-w-6xl px-4 pt-4">
          <Alert tone="success" title={L.deletedTitle} onClose={() => setDeletedNotice(false)}>
            {L.deletedBody}
          </Alert>
        </div>
      )}
      <section className="relative overflow-hidden bg-gradient-to-b from-indigo-50/70 via-white to-white">
        <div className="mx-auto grid max-w-6xl items-start gap-12 px-4 pb-20 pt-14 lg:grid-cols-[1.15fr_1fr]">
          <div>
            <p className="mb-4 inline-flex items-center gap-2 rounded-full border border-indigo-100 bg-white px-3 py-1 text-xs font-medium text-indigo-700">
              {L.eyebrow}
            </p>
            <h1 className="text-4xl font-bold leading-tight tracking-tight text-slate-900 sm:text-5xl">
              {L.heroA}<span className="text-indigo-600">{L.heroB}</span>
            </h1>
            <p className="mt-5 max-w-xl text-lg leading-relaxed text-slate-600">
              {L.heroBody}
            </p>
            <ul className="mt-8 grid gap-4 sm:grid-cols-2">
              {L.outcomes.map((o) => (
                <li key={o.t} className="flex gap-3">
                  <span aria-hidden="true" className="mt-0.5 grid h-6 w-6 shrink-0 place-items-center rounded-full bg-emerald-100 text-xs font-bold text-emerald-700">✓</span>
                  <div>
                    <p className="font-semibold text-slate-900">{o.t}</p>
                    <p className="mt-0.5 text-sm text-slate-600">{o.d}</p>
                  </div>
                </li>
              ))}
            </ul>
            <div className="mt-9 flex flex-wrap items-center gap-3">
              <button type="button" onClick={() => openForm("signup")} className="rounded-lg bg-indigo-600 px-5 py-3 font-semibold text-white shadow-lg shadow-indigo-200 hover:bg-indigo-700">
                {L.startFree}
              </button>
              {sandboxOn && (
                <button type="button" onClick={() => sandbox("ADMIN")} disabled={!!busy}
                  className="inline-flex items-center gap-2 rounded-lg border border-slate-300 bg-white px-5 py-3 font-semibold text-slate-700 hover:bg-slate-50 disabled:opacity-60">
                  {busy === "sandbox-ADMIN" && <Spinner />} {L.openSandbox}
                </button>
              )}
            </div>
            <p className="mt-3 text-sm text-slate-500">
              {L.noCard}
              {sandboxOn && (
                <>
                  {" · "}
                  <button type="button" onClick={() => sandbox("SPECIALIST")} disabled={!!busy} className="font-medium text-indigo-600 hover:underline disabled:opacity-60">
                    {busy === "sandbox-SPECIALIST" ? L.opening : L.sandboxSpecialist}
                  </button>
                </>
              )}
            </p>
            {sandboxErr && (
              <div className="mt-4 max-w-xl"><Alert title={L.sandboxError} onClose={() => setSandboxErr(null)}>{sandboxErr}</Alert></div>
            )}
          </div>

          <div ref={formRef} className="scroll-mt-24 rounded-2xl border border-slate-200 bg-white p-6 shadow-xl shadow-slate-200/60">
            <div className="mb-5 grid grid-cols-2 rounded-lg bg-slate-100 p-1 text-sm font-medium" role="tablist">
              {(["signin", "signup"] as Tab[]).map((tb) => (
                <button key={tb} type="button" role="tab" aria-selected={tab === tb || (tb === "signin" && tab === "reset")} onClick={() => { setTab(tb); setErr(null); setErrCode(null); }}
                  className={cx("rounded-md py-2", tab === tb || (tb === "signin" && tab === "reset") ? "bg-white text-slate-900 shadow-sm" : "text-slate-600 hover:text-slate-800")}>
                  {tb === "signin" ? A.tabSignIn : A.tabSignUp}
                </button>
              ))}
            </div>

            {notice && !err && (
              <div className="mb-4 rounded-lg border border-emerald-200 bg-emerald-50 px-3 py-2 text-sm text-emerald-800" role="status">{notice}</div>
            )}
            {err && (
              <div className="mb-4">
                <Alert title={tab === "signin" ? A.errSignIn : tab === "reset" ? A.errReset : A.errSignUp}
                  onClose={() => { setErr(null); setErrCode(null); }}>
                  {err}
                  {tab === "signup" && (errCode === "nit_taken" || errCode === "email_taken") && (
                    <span className="mt-2 flex flex-wrap gap-3">
                      <button type="button" className="font-semibold underline" onClick={() => { setSignin({ ...signin, email: signup.email }); openForm("signin"); }}>{A.tabSignIn}</button>
                      <button type="button" className="font-semibold underline" onClick={() => startReset(signup.email)}>{A.resetPassword}</button>
                    </span>
                  )}
                </Alert>
              </div>
            )}

            {tab === "reset" ? (
              resetStep === "request" ? (
                <form onSubmit={doForgot} className="space-y-3">
                  <p className="text-sm text-slate-600">{A.forgotIntro}</p>
                  <Field label={A.workEmail}>
                    <input required type="email" className={inputCls} autoComplete="email" value={reset.email}
                      onChange={(e) => setReset({ ...reset, email: e.target.value })} />
                  </Field>
                  <button disabled={!!busy} className="flex w-full items-center justify-center gap-2 rounded-lg bg-slate-900 py-2.5 font-semibold text-white hover:bg-slate-800 disabled:opacity-70">
                    {busy === "forgot" ? <><Spinner /> {A.sendingCode}</> : A.sendCode}
                  </button>
                  <p className="text-center text-xs text-slate-500">
                    <button type="button" onClick={() => openForm("signin")} className="font-medium text-indigo-600 hover:underline">{A.backToSignIn}</button>
                  </p>
                </form>
              ) : (
                <form onSubmit={doReset} className="space-y-3">
                  <p className="text-sm text-slate-600">
                    {A.codeSentA}<span className="font-medium text-slate-900">{reset.email}</span>{A.codeSentB}
                    {AUTH_MODE !== "cognito" && <span className="block text-xs text-slate-500">{A.localOutbox}</span>}
                  </p>
                  <Field label={A.code}>
                    <input required inputMode="numeric" autoComplete="one-time-code" pattern="[0-9]{6}" maxLength={6} className={inputCls} value={reset.code}
                      onChange={(e) => setReset({ ...reset, code: e.target.value.replace(/\D/g, "") })} />
                  </Field>
                  <Field label={A.newPassword} hint={A.newPasswordHint}>
                    <input required type="password" minLength={10} className={inputCls} autoComplete="new-password" value={reset.newPassword}
                      onChange={(e) => setReset({ ...reset, newPassword: e.target.value })} />
                  </Field>
                  <Field label={A.confirmPassword}>
                    <input required type="password" minLength={10} className={inputCls} autoComplete="new-password" value={reset.confirm}
                      onChange={(e) => setReset({ ...reset, confirm: e.target.value })} />
                  </Field>
                  <button disabled={!!busy} className="flex w-full items-center justify-center gap-2 rounded-lg bg-slate-900 py-2.5 font-semibold text-white hover:bg-slate-800 disabled:opacity-70">
                    {busy === "reset" ? <><Spinner /> {t.common.saving}</> : A.saveNewPassword}
                  </button>
                  <p className="flex justify-center gap-4 text-xs text-slate-500">
                    <button type="button" disabled={!!busy} onClick={() => run("forgot", () => authApi.forgotPassword(reset.email))} className="font-medium text-indigo-600 hover:underline">{A.resendCode}</button>
                    <button type="button" onClick={() => openForm("signin")} className="font-medium text-indigo-600 hover:underline">{A.backToSignIn}</button>
                  </p>
                </form>
              )
            ) : tab === "signup" ? (
              <form onSubmit={doSignUp} className="space-y-3">
                <Field label={A.companyName}>
                  <input required className={inputCls} placeholder={A.companyPh} value={signup.companyName}
                    onChange={(e) => setSignup({ ...signup, companyName: e.target.value })} />
                </Field>
                <Field label={A.nit}>
                  <input required className={inputCls} placeholder="900.555.123-4" value={signup.nitOrTaxId}
                    onChange={(e) => setSignup({ ...signup, nitOrTaxId: e.target.value })} />
                </Field>
                <div className="grid gap-3 sm:grid-cols-2">
                  <Field label={A.fullName}>
                    <input required className={inputCls} placeholder="Laura Méndez" autoComplete="name" value={signup.fullName}
                      onChange={(e) => setSignup({ ...signup, fullName: e.target.value })} />
                  </Field>
                  <Field label={A.workEmail}>
                    <input required type="email" className={inputCls} placeholder={A.emailPh} autoComplete="email" value={signup.email}
                      onChange={(e) => setSignup({ ...signup, email: e.target.value })} />
                  </Field>
                </div>
                <Field label={A.password} hint={A.passwordHint}>
                  <input required type="password" minLength={10} className={inputCls} autoComplete="new-password" value={signup.password}
                    onChange={(e) => setSignup({ ...signup, password: e.target.value })} />
                </Field>
                <label className="flex items-start gap-2.5 rounded-lg border border-slate-200 bg-slate-50/70 px-3 py-2 text-xs leading-relaxed text-slate-600">
                  <input
                    required
                    type="checkbox"
                    checked={acceptLegal}
                    onChange={(e) => setAcceptLegal(e.target.checked)}
                    className="mt-0.5 h-4 w-4 shrink-0 accent-indigo-600"
                  />
                  <span>
                    {A.consentA}
                    <Link href="/legal/privacy" className="font-medium text-indigo-700 underline underline-offset-2 hover:text-indigo-800">
                      {A.consentPrivacy}
                    </Link>
                    {A.consentB}
                    <Link href="/legal/terms" className="font-medium text-indigo-700 underline underline-offset-2 hover:text-indigo-800">
                      {A.consentTerms}
                    </Link>
                    {A.consentC}
                  </span>
                </label>
                <button type="submit" disabled={!!busy} className="flex w-full items-center justify-center gap-2 rounded-lg bg-indigo-600 py-2.5 font-semibold text-white hover:bg-indigo-700 disabled:opacity-70">
                  {busy === "signup" ? <><Spinner /> {A.creating}</> : A.create}
                </button>
                <p className="text-center text-xs text-slate-500">{A.adminNote}</p>
              </form>
            ) : (
              <form onSubmit={doSignIn} className="space-y-3">
                <Field label={A.workEmail}>
                  <input required type="email" className={inputCls} autoComplete="email" value={signin.email}
                    onChange={(e) => setSignin({ ...signin, email: e.target.value })} />
                </Field>
                <Field label={needsNewPassword ? A.tempPassword : A.password}
                  hint={needsNewPassword ? undefined : <button type="button" onClick={() => startReset(signin.email)} className="font-medium text-indigo-600 hover:underline">{A.forgot}</button>}>
                  <input required type="password" className={inputCls} autoComplete="current-password" value={signin.password}
                    onChange={(e) => setSignin({ ...signin, password: e.target.value })} />
                </Field>
                {needsNewPassword && (
                  <Field label={A.choosePermanent} hint={A.choosePermanentHint}>
                    <input required type="password" minLength={10} className={inputCls} autoComplete="new-password" value={signin.newPassword}
                      onChange={(e) => setSignin({ ...signin, newPassword: e.target.value })} />
                  </Field>
                )}
                <button disabled={!!busy} className="flex w-full items-center justify-center gap-2 rounded-lg bg-slate-900 py-2.5 font-semibold text-white hover:bg-slate-800 disabled:opacity-70">
                  {busy === "signin" ? <><Spinner /> {A.signingIn}</> : needsNewPassword ? A.savePasswordAndEnter : A.tabSignIn}
                </button>
                <p className="text-center text-xs text-slate-500">
                  {A.newCompany} <button type="button" onClick={() => setTab("signup")} className="font-medium text-indigo-600 hover:underline">{A.createWorkspace}</button>
                </p>
              </form>
            )}
          </div>
        </div>
      </section>

      <section id="como-funciona" className="border-t border-slate-100 py-20">
        <div className="mx-auto max-w-6xl px-4">
          <h2 className="text-center text-3xl font-bold tracking-tight text-slate-900">{L.howTitle}</h2>
          <p className="mx-auto mt-3 max-w-2xl text-center text-slate-600">{L.howSub}</p>
          <div className="mt-12 grid gap-6 md:grid-cols-3">
            {L.steps.map((s, i) => (
              <div key={s.t} className="rounded-2xl border border-slate-200 bg-white p-6">
                <span className="grid h-9 w-9 place-items-center rounded-full bg-indigo-600 text-sm font-bold text-white">{i + 1}</span>
                <h3 className="mt-4 font-semibold text-slate-900">{s.t}</h3>
                <p className="mt-2 text-sm text-slate-600">{s.d}</p>
              </div>
            ))}
          </div>
        </div>
      </section>

      <section id="seguridad" className="bg-slate-50 py-20">
        <div className="mx-auto max-w-6xl px-4">
          <h2 className="text-center text-3xl font-bold tracking-tight text-slate-900">{L.securityTitle}</h2>
          <div className="mt-12 grid gap-6 md:grid-cols-3">
            {L.trust.map((x) => (
              <div key={x.t} className="rounded-2xl border border-slate-200 bg-white p-6">
                <h3 className="font-semibold text-slate-900">{x.t}</h3>
                <p className="mt-2 text-sm text-slate-600">{x.d}</p>
              </div>
            ))}
          </div>
        </div>
      </section>

      <section id="precios" className="py-20">
        <div className="mx-auto max-w-6xl px-4">
          <h2 className="text-center text-3xl font-bold tracking-tight text-slate-900">{L.pricingTitle}</h2>
          <p className="mx-auto mt-3 max-w-xl text-center text-slate-600">{L.pricingSub}</p>
          <div className="mt-12 grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
            {L.plans.map((p) => (
              <div key={p.name} className={cx("rounded-2xl border p-6", p.cta ? "border-indigo-300 bg-indigo-50/50 ring-1 ring-indigo-200" : "border-slate-200")}>
                <p className="font-semibold text-slate-900">{p.name}</p>
                <p className="mt-2 text-3xl font-bold text-slate-900">{p.price}</p>
                <p className="mt-1 text-sm text-slate-600">{p.unit}</p>
                {p.cta && (
                  <button type="button" onClick={() => openForm("signup")} className="mt-4 w-full rounded-lg bg-indigo-600 py-2 text-sm font-semibold text-white hover:bg-indigo-700">{L.startFreeShort}</button>
                )}
              </div>
            ))}
          </div>
        </div>
      </section>

      <SiteFooter />
    </div>
  );
}
