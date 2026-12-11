"use client";

import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { createContext, useCallback, useContext, useEffect, useState, useSyncExternalStore } from "react";
import { api, authApi, errorText, session, type Session } from "@/lib/api";
import type { DepartmentArea, Me } from "@/lib/types";
import { cx } from "@/lib/format";
import { Alert, Logo } from "./ui";

interface ShellCtx {
  me: Me | null;
  areas: DepartmentArea[];
  isAdmin: boolean;
  refreshMe: () => Promise<void>;
}
const Ctx = createContext<ShellCtx>({ me: null, areas: [], isAdmin: false, refreshMe: async () => {} });
export const useMe = () => useContext(Ctx);

const noop = () => () => {};
function subscribe(cb: () => void) {
  window.addEventListener("pqr-session", cb);
  return () => window.removeEventListener("pqr-session", cb);
}
let cached: { raw: string | null; value: Session | null } = { raw: null, value: null };
function snapshot(): Session | null {
  const raw = window.sessionStorage.getItem("pqr.session.v2");
  if (raw !== cached.raw) cached = { raw, value: session.get() };
  return cached.value;
}
export function useSession() {
  return useSyncExternalStore(subscribe, snapshot, () => null);
}

const nav = [
  { href: "/dashboard", label: "Bandeja PQR", admin: false },
  { href: "/playground", label: "Consola de pruebas", admin: true },
  { href: "/billing", label: "Facturación", admin: true },
  { href: "/settings", label: "Configuración", admin: true },
];

export function AppShell({ children, adminOnly = false }: { children: React.ReactNode; adminOnly?: boolean }) {
  const s = useSession();
  const router = useRouter();
  const path = usePathname();
  const mounted = useSyncExternalStore(noop, () => true, () => false);
  const [me, setMe] = useState<Me | null>(null);
  const [error, setError] = useState<string | null>(null);

  const refreshMe = useCallback(
    () => api.me().then((m) => { setMe(m); setError(null); }, (e: unknown) => setError(errorText(e))),
    [],
  );

  useEffect(() => {
    if (!session.get()) {
      router.replace("/");
      return;
    }
    refreshMe();
    const onCredits = () => refreshMe();
    window.addEventListener("pqr-credits", onCredits);
    return () => window.removeEventListener("pqr-credits", onCredits);
  }, [s, router, refreshMe]);

  if (!mounted || !s) return <div className="grid min-h-screen place-items-center text-sm text-slate-500">Cargando…</div>;

  const isAdmin = s.role === "ADMIN";
  const credits = me?.tenant.creditsBalance ?? 0;
  return (
    <Ctx.Provider value={{ me, areas: me?.areas ?? [], isAdmin, refreshMe }}>
      <div className="min-h-screen bg-slate-50">
        <header className="sticky top-0 z-20 border-b border-slate-200 bg-white/90 backdrop-blur">
          <div className="mx-auto flex max-w-7xl flex-wrap items-center gap-x-6 gap-y-2 px-4 py-3">
            <Link href="/dashboard"><Logo /></Link>
            <nav className="order-3 -mx-1 flex w-full gap-1 overflow-x-auto md:order-none md:w-auto">
              {nav.filter((n) => isAdmin || !n.admin).map((n) => (
                <Link key={n.href} href={n.href}
                  className={cx("whitespace-nowrap rounded-md px-3 py-1.5 text-sm", path === n.href ? "bg-indigo-50 font-medium text-indigo-700" : "text-slate-600 hover:bg-slate-100")}>
                  {n.label}
                </Link>
              ))}
            </nav>
            <div className="ml-auto flex items-center gap-3">
              {isAdmin && (
                <Link href="/billing" title="Créditos PQR disponibles"
                  className={cx("rounded-full px-3 py-1 text-xs font-semibold", credits === 0 ? "bg-rose-100 text-rose-700" : credits <= 2 ? "bg-amber-100 text-amber-800" : "bg-emerald-100 text-emerald-800")}>
                  {credits} {credits === 1 ? "crédito" : "créditos"}
                </Link>
              )}
              <div className="hidden text-right text-xs leading-tight lg:block">
                <div className="font-medium text-slate-800">{me?.tenant.companyName ?? s.companyName}</div>
                <div className="text-slate-500">
                  {s.emailMasked} · <span className={cx("font-semibold", isAdmin ? "text-indigo-600" : "text-teal-600")}>
                    {isAdmin ? "Administrador" : `Especialista de área${me?.user.areaName ? ` · ${me.user.areaName}` : ""}`}
                  </span>
                </div>
              </div>
              <button onClick={async () => { await authApi.signOut(); router.replace("/"); }}
                className="rounded-md border border-slate-200 px-2.5 py-1 text-xs text-slate-600 hover:bg-slate-100">
                Cerrar sesión
              </button>
            </div>
          </div>
        </header>
        {error && (
          <div className="mx-auto mt-4 max-w-7xl px-4">
            <Alert title="Problema de conexión">{error}</Alert>
          </div>
        )}
        {me?.tenant.accountStatus === "CANCELED" && (
          <div className="mx-auto mt-4 max-w-7xl px-4">
            <Alert tone="warning" title="Servicio cancelado · solo lectura">
              Ya no se reciben nuevas PQR y todas las API Keys fueron revocadas. Tu historial de casos, el libro contable y la bitácora
              de auditoría permanecen disponibles para cumplimiento legal.{isAdmin && " Puedes eliminar la cuenta permanentemente en Configuración → Zona de peligro."}
            </Alert>
          </div>
        )}
        <main className="mx-auto max-w-7xl px-4 py-6">
          {adminOnly && !isAdmin ? <Restricted /> : children}
        </main>
      </div>
    </Ctx.Provider>
  );
}

function Restricted() {
  return (
    <div className="mx-auto max-w-lg rounded-2xl border border-slate-200 bg-white p-8 text-center shadow-sm">
      <p className="text-3xl">🔒</p>
      <h1 className="mt-2 text-lg font-semibold">Solo para administradores</h1>
      <p className="mt-1 text-sm text-slate-600">Tu cuenta de especialista de área te permite revisar y aprobar las PQR enrutadas a tu departamento.</p>
      <Link href="/dashboard" className="mt-4 inline-block rounded-md bg-slate-900 px-4 py-2 text-sm text-white">Ir a la Bandeja PQR</Link>
    </div>
  );
}

export function Card({ title, actions, children, className }: { title?: React.ReactNode; actions?: React.ReactNode; children: React.ReactNode; className?: string }) {
  return (
    <section className={cx("min-w-0 rounded-xl border border-slate-200 bg-white shadow-sm", className)}>
      {(title || actions) && (
        <div className="flex items-center justify-between gap-2 border-b border-slate-100 px-4 py-2.5">
          <h2 className="text-sm font-semibold text-slate-800">{title}</h2>
          {actions}
        </div>
      )}
      <div className="p-4">{children}</div>
    </section>
  );
}

export function Modal({ open, onClose, title, children, dismissible = true }: {
  open: boolean; onClose: () => void; title: string; children: React.ReactNode; dismissible?: boolean;
}) {
  if (!open) return null;
  return (
    <div className="fixed inset-0 z-50 grid place-items-center bg-slate-900/50 p-4" onClick={dismissible ? onClose : undefined}>
      <div role="dialog" aria-modal="true" aria-label={title} className="w-full max-w-md rounded-2xl bg-white shadow-xl" onClick={(e) => e.stopPropagation()}>
        <div className="flex items-center justify-between border-b border-slate-100 px-5 py-3">
          <h3 className="font-semibold text-slate-900">{title}</h3>
          {dismissible && <button onClick={onClose} aria-label="Cerrar" className="text-slate-400 hover:text-slate-600">✕</button>}
        </div>
        <div className="p-5">{children}</div>
      </div>
    </div>
  );
}
