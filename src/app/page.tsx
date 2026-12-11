"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useRef, useState } from "react";
import { ApiError, AUTH_MODE, authApi, errorText, type SignUpInput } from "@/lib/api";
import { useSession } from "@/components/AppShell";
import { Alert, Field, inputCls, Logo, Spinner } from "@/components/ui";
import { cx } from "@/lib/format";

const outcomes = [
  { t: "Cero términos legales vencidos", d: "Cada PQR recibe su fecha límite en días hábiles en Colombia, incluidos festivos nacionales, con alertas tempranas." },
  { t: "Enrutamiento automático multiárea", d: "Facturación, mantenimiento y jurídica reciben su porcentaje de atención desde el momento de la radicación." },
  { t: "Investigación lista antes de abrir el caso", d: "Se consultan saldos, garantías y ajustes en tus sistemas internos y se presenta un resumen para el especialista." },
  { t: "Bitácora inmutable de auditoría", d: "Quién aprobó qué respuesta y en qué momento queda registrado automáticamente y archivado con cada trámite." },
];

const steps = [
  { n: "1", t: "Conserva tus canales actuales", d: "Tus formularios web, correos y CRM reenvían cada solicitud. Tus usuarios y residentes no tienen que cambiar nada." },
  { n: "2", t: "Clasificamos, enrutamos e investigamos", d: "Petición, queja, reclamo o recurso; las áreas responsables; el término legal (Ley 1755) y un borrador de respuesta." },
  { n: "3", t: "Tu equipo aprueba y responde", d: "Un especialista revisa y aprueba la respuesta oficial. Se notifica al peticionario y a cada área involucrada." },
];

const trust = [
  { t: "Datos personales cifrados", d: "Nombres y correos se cifran en reposo y aparecen enmascarados en pantalla, alineados con Habeas Data (Ley 1581)." },
  { t: "Archivos maliciosos bloqueados", d: "Los adjuntos peligrosos o con contenido activo se rechazan antes de que una persona o la IA los lea." },
  { t: "Control de acceso por roles", d: "Los administradores gestionan el espacio de trabajo; los especialistas solo ven los casos asignados a su área." },
];

const plans = [
  { name: "Prueba gratuita", price: "$0", unit: "5 PQR incluidas", cta: true },
  { name: "Starter", price: "$25 USD", unit: "50 PQR · $0,50 USD c/u" },
  { name: "Growth", price: "$80 USD", unit: "200 PQR · $0,40 USD c/u" },
  { name: "Scale", price: "$300 USD", unit: "1.000 PQR · $0,30 USD c/u" },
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
      if ("needsNewPassword" in r) throw new Error("Inicia sesión para terminar de configurar tu cuenta.");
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
      if (reset.newPassword !== reset.confirm) throw new Error("Las dos contraseñas no coinciden.");
      await authApi.resetPassword(reset.email, reset.code, reset.newPassword);
      setSignin({ email: reset.email, password: "", newPassword: "" });
      setNeedsNewPassword(false);
      setTab("signin");
      setNotice("Contraseña actualizada. Inicia sesión con tu nueva contraseña.");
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
            <a href="#como-funciona" className="hover:text-slate-900">Cómo funciona</a>
            <a href="#seguridad" className="hover:text-slate-900">Seguridad</a>
            <a href="#precios" className="hover:text-slate-900">Precios</a>
            <Link href="/consulta" className="hover:text-slate-900">Consulta ciudadana</Link>
          </nav>
          <div className="flex items-center gap-2">
            {s ? (
              <Link href="/dashboard" className="rounded-lg bg-slate-900 px-4 py-2 text-sm font-semibold text-white">Ir a la bandeja</Link>
            ) : (
              <>
                <button onClick={() => openForm("signin")} className="rounded-lg px-3 py-2 text-sm font-medium text-slate-700 hover:bg-slate-100">Iniciar sesión</button>
                <button onClick={() => openForm("signup")} className="rounded-lg bg-indigo-600 px-4 py-2 text-sm font-semibold text-white shadow-sm hover:bg-indigo-700">Prueba gratuita</button>
              </>
            )}
          </div>
        </div>
      </header>

      {deletedNotice && (
        <div className="mx-auto max-w-6xl px-4 pt-4">
          <Alert tone="success" title="Tu cuenta fue eliminada" onClose={() => setDeletedNotice(false)}>
            Todos los usuarios, casos, archivos y configuraciones fueron eliminados de forma permanente. Los totales contables y la bitácora de seguridad se conservan únicamente en forma anonimizada.
          </Alert>
        </div>
      )}
      <section className="relative overflow-hidden bg-gradient-to-b from-indigo-50/70 via-white to-white">
        <div className="mx-auto grid max-w-6xl items-start gap-12 px-4 pb-20 pt-14 lg:grid-cols-[1.15fr_1fr]">
          <div>
            <p className="mb-4 inline-flex items-center gap-2 rounded-full border border-indigo-100 bg-white px-3 py-1 text-xs font-medium text-indigo-700">
              Para equipos de servicio al cliente, cumplimiento y propiedad horizontal en Colombia
            </p>
            <h1 className="text-4xl font-bold leading-tight tracking-tight text-slate-900 sm:text-5xl">
              Responde cada PQR a tiempo, <span className="text-indigo-600">sin aumentar tu operación.</span>
            </h1>
            <p className="mt-5 max-w-xl text-lg leading-relaxed text-slate-600">
              PQR Audit recibe tus peticiones, quejas, reclamos y recursos, los enruta a las áreas correctas, consulta tus sistemas
              y redacta el borrador de respuesta para que tu equipo solo revise y apruebe dentro del término legal.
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
                Comenzar gratis · 5 créditos PQR
              </button>
              {sandboxOn && (
                <button onClick={() => sandbox("ADMIN")} disabled={!!busy}
                  className="inline-flex items-center gap-2 rounded-lg border border-slate-300 bg-white px-5 py-3 font-semibold text-slate-700 hover:bg-slate-50 disabled:opacity-60">
                  {busy === "sandbox-ADMIN" && <Spinner />} Abrir entorno de pruebas
                </button>
              )}
            </div>
            <p className="mt-3 text-sm text-slate-500">
              Sin tarjeta de crédito
              {sandboxOn && (
                <>
                  {" · "}
                  <button onClick={() => sandbox("SPECIALIST")} disabled={!!busy} className="font-medium text-indigo-600 hover:underline disabled:opacity-60">
                    {busy === "sandbox-SPECIALIST" ? "Abriendo…" : "explorar el entorno como especialista de área"}
                  </button>
                </>
              )}
            </p>
            {sandboxErr && (
              <div className="mt-4 max-w-xl"><Alert title="No se pudo abrir el entorno de pruebas" onClose={() => setSandboxErr(null)}>{sandboxErr}</Alert></div>
            )}
          </div>

          <div ref={formRef} className="scroll-mt-24 rounded-2xl border border-slate-200 bg-white p-6 shadow-xl shadow-slate-200/60">
            <div className="mb-5 grid grid-cols-2 rounded-lg bg-slate-100 p-1 text-sm font-medium" role="tablist">
              {(["signin", "signup"] as Tab[]).map((t) => (
                <button key={t} role="tab" aria-selected={tab === t || (t === "signin" && tab === "reset")} onClick={() => { setTab(t); setErr(null); setErrCode(null); }}
                  className={cx("rounded-md py-2", tab === t || (t === "signin" && tab === "reset") ? "bg-white text-slate-900 shadow-sm" : "text-slate-500 hover:text-slate-700")}>
                  {t === "signin" ? "Iniciar sesión" : "Crear espacio de empresa"}
                </button>
              ))}
            </div>

            {notice && !err && (
              <div className="mb-4 rounded-lg border border-emerald-200 bg-emerald-50 px-3 py-2 text-sm text-emerald-800" role="status">{notice}</div>
            )}
            {err && (
              <div className="mb-4">
                <Alert title={tab === "signin" ? "No pudimos iniciar sesión" : tab === "reset" ? "No pudimos restablecer tu contraseña" : "No pudimos crear el espacio de trabajo"}
                  onClose={() => { setErr(null); setErrCode(null); }}>
                  {err}
                  {tab === "signup" && (errCode === "nit_taken" || errCode === "email_taken") && (
                    <span className="mt-2 flex flex-wrap gap-3">
                      <button type="button" className="font-semibold underline" onClick={() => { setSignin({ ...signin, email: signup.email }); openForm("signin"); }}>Iniciar sesión</button>
                      <button type="button" className="font-semibold underline" onClick={() => startReset(signup.email)}>Restablecer contraseña</button>
                    </span>
                  )}
                </Alert>
              </div>
            )}

            {tab === "reset" ? (
              resetStep === "request" ? (
                <form onSubmit={doForgot} className="space-y-3">
                  <p className="text-sm text-slate-600">Ingresa tu correo corporativo y te enviaremos un código de 6 dígitos para definir una nueva contraseña.</p>
                  <Field label="Correo corporativo">
                    <input required type="email" className={inputCls} autoComplete="email" value={reset.email}
                      onChange={(e) => setReset({ ...reset, email: e.target.value })} />
                  </Field>
                  <button disabled={!!busy} className="flex w-full items-center justify-center gap-2 rounded-lg bg-slate-900 py-2.5 font-semibold text-white hover:bg-slate-800 disabled:opacity-70">
                    {busy === "forgot" ? <><Spinner /> Enviando código…</> : "Enviar código de recuperación"}
                  </button>
                  <p className="text-center text-xs text-slate-500">
                    <button type="button" onClick={() => openForm("signin")} className="font-medium text-indigo-600 hover:underline">Volver a iniciar sesión</button>
                  </p>
                </form>
              ) : (
                <form onSubmit={doReset} className="space-y-3">
                  <p className="text-sm text-slate-600">
                    Si <span className="font-medium text-slate-900">{reset.email}</span> tiene una cuenta registrada, recibirá un código de 6 dígitos. Revisa también tu carpeta de correo no deseado.
                    {AUTH_MODE !== "cognito" && <span className="block text-xs text-slate-500">Modo local: el correo se escribe en local-data/outbox.jsonl.</span>}
                  </p>
                  <Field label="Código recibido por correo">
                    <input required inputMode="numeric" autoComplete="one-time-code" pattern="[0-9]{6}" maxLength={6} className={inputCls} value={reset.code}
                      onChange={(e) => setReset({ ...reset, code: e.target.value.replace(/\D/g, "") })} />
                  </Field>
                  <Field label="Nueva contraseña" hint="Mínimo 10 caracteres combinando mayúsculas, minúsculas, números y símbolos.">
                    <input required type="password" minLength={10} className={inputCls} autoComplete="new-password" value={reset.newPassword}
                      onChange={(e) => setReset({ ...reset, newPassword: e.target.value })} />
                  </Field>
                  <Field label="Confirmar nueva contraseña">
                    <input required type="password" minLength={10} className={inputCls} autoComplete="new-password" value={reset.confirm}
                      onChange={(e) => setReset({ ...reset, confirm: e.target.value })} />
                  </Field>
                  <button disabled={!!busy} className="flex w-full items-center justify-center gap-2 rounded-lg bg-slate-900 py-2.5 font-semibold text-white hover:bg-slate-800 disabled:opacity-70">
                    {busy === "reset" ? <><Spinner /> Guardando…</> : "Guardar nueva contraseña"}
                  </button>
                  <p className="flex justify-center gap-4 text-xs text-slate-500">
                    <button type="button" disabled={!!busy} onClick={() => run("forgot", () => authApi.forgotPassword(reset.email))} className="font-medium text-indigo-600 hover:underline">Reenviar código</button>
                    <button type="button" onClick={() => openForm("signin")} className="font-medium text-indigo-600 hover:underline">Volver a iniciar sesión</button>
                  </p>
                </form>
              )
            ) : tab === "signup" ? (
              <form onSubmit={doSignUp} className="space-y-3">
                <Field label="Nombre de la empresa">
                  <input required className={inputCls} placeholder="Administración Conjunto Altos del Río" value={signup.companyName}
                    onChange={(e) => setSignup({ ...signup, companyName: e.target.value })} />
                </Field>
                <Field label="NIT / Identificación tributaria">
                  <input required className={inputCls} placeholder="900.555.123-4" value={signup.nitOrTaxId}
                    onChange={(e) => setSignup({ ...signup, nitOrTaxId: e.target.value })} />
                </Field>
                <div className="grid gap-3 sm:grid-cols-2">
                  <Field label="Tu nombre completo">
                    <input required className={inputCls} placeholder="Laura Méndez" autoComplete="name" value={signup.fullName}
                      onChange={(e) => setSignup({ ...signup, fullName: e.target.value })} />
                  </Field>
                  <Field label="Correo corporativo">
                    <input required type="email" className={inputCls} placeholder="laura@empresa.co" autoComplete="email" value={signup.email}
                      onChange={(e) => setSignup({ ...signup, email: e.target.value })} />
                  </Field>
                </div>
                <Field label="Contraseña" hint="Mínimo 10 caracteres combinando letras, números o símbolos.">
                  <input required type="password" minLength={10} className={inputCls} autoComplete="new-password" value={signup.password}
                    onChange={(e) => setSignup({ ...signup, password: e.target.value })} />
                </Field>
                <button disabled={!!busy} className="flex w-full items-center justify-center gap-2 rounded-lg bg-indigo-600 py-2.5 font-semibold text-white hover:bg-indigo-700 disabled:opacity-70">
                  {busy === "signup" ? <><Spinner /> Creando espacio de trabajo…</> : "Crear espacio de trabajo"}
                </button>
                <p className="text-center text-xs text-slate-500">Quedarás como administrador del espacio. Incluye 5 créditos PQR gratuitos.</p>
              </form>
            ) : (
              <form onSubmit={doSignIn} className="space-y-3">
                <Field label="Correo corporativo">
                  <input required type="email" className={inputCls} autoComplete="email" value={signin.email}
                    onChange={(e) => setSignin({ ...signin, email: e.target.value })} />
                </Field>
                <Field label={needsNewPassword ? "Contraseña temporal" : "Contraseña"}
                  hint={needsNewPassword ? undefined : <button type="button" onClick={() => startReset(signin.email)} className="font-medium text-indigo-600 hover:underline">¿Olvidaste tu contraseña?</button>}>
                  <input required type="password" className={inputCls} autoComplete="current-password" value={signin.password}
                    onChange={(e) => setSignin({ ...signin, password: e.target.value })} />
                </Field>
                {needsNewPassword && (
                  <Field label="Elige tu contraseña permanente" hint="Tu administrador te creó la cuenta con una contraseña temporal.">
                    <input required type="password" minLength={10} className={inputCls} autoComplete="new-password" value={signin.newPassword}
                      onChange={(e) => setSignin({ ...signin, newPassword: e.target.value })} />
                  </Field>
                )}
                <button disabled={!!busy} className="flex w-full items-center justify-center gap-2 rounded-lg bg-slate-900 py-2.5 font-semibold text-white hover:bg-slate-800 disabled:opacity-70">
                  {busy === "signin" ? <><Spinner /> Iniciando sesión…</> : needsNewPassword ? "Guardar contraseña e ingresar" : "Iniciar sesión"}
                </button>
                <p className="text-center text-xs text-slate-500">
                  ¿Empresa nueva? <button type="button" onClick={() => setTab("signup")} className="font-medium text-indigo-600 hover:underline">Crear un espacio de trabajo</button>
                </p>
              </form>
            )}
          </div>
        </div>
      </section>

      <section id="como-funciona" className="border-t border-slate-100 py-20">
        <div className="mx-auto max-w-6xl px-4">
          <h2 className="text-center text-3xl font-bold tracking-tight text-slate-900">De la radicación a la respuesta aprobada en minutos</h2>
          <p className="mx-auto mt-3 max-w-2xl text-center text-slate-600">Sin migraciones complejas y sin cambiar la forma en que te escriben tus clientes.</p>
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

      <section id="seguridad" className="bg-slate-50 py-20">
        <div className="mx-auto max-w-6xl px-4">
          <h2 className="text-center text-3xl font-bold tracking-tight text-slate-900">Diseñado para atención al cliente regulada</h2>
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

      <section id="precios" className="py-20">
        <div className="mx-auto max-w-6xl px-4">
          <h2 className="text-center text-3xl font-bold tracking-tight text-slate-900">Paga solo por las PQR que procesas</h2>
          <p className="mx-auto mt-3 max-w-xl text-center text-slate-600">Los créditos no vencen. Sin cobros por usuario ni mínimos mensuales.</p>
          <div className="mt-12 grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
            {plans.map((p) => (
              <div key={p.name} className={cx("rounded-2xl border p-6", p.cta ? "border-indigo-300 bg-indigo-50/50 ring-1 ring-indigo-200" : "border-slate-200")}>
                <p className="font-semibold text-slate-900">{p.name}</p>
                <p className="mt-2 text-3xl font-bold text-slate-900">{p.price}</p>
                <p className="mt-1 text-sm text-slate-600">{p.unit}</p>
                {p.cta && (
                  <button onClick={() => openForm("signup")} className="mt-4 w-full rounded-lg bg-indigo-600 py-2 text-sm font-semibold text-white hover:bg-indigo-700">Comenzar gratis</button>
                )}
              </div>
            ))}
          </div>
        </div>
      </section>

      <footer className="border-t border-slate-200 py-8">
        <div className="mx-auto flex max-w-6xl flex-wrap items-center justify-between gap-3 px-4 text-sm text-slate-500">
          <Logo className="text-sm" />
          <p>© 2026 PQR Audit · Hecho para equipos de atención y cumplimiento en Colombia y LatAm</p>
          <a href="https://github.com/Nggerizo97/pqr-mpc-audit" className="text-slate-400 hover:text-slate-600">Código abierto · MIT</a>
        </div>
      </footer>
    </div>
  );
}
