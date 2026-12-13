"use client";

import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { createContext, useCallback, useContext, useEffect, useState, useSyncExternalStore } from "react";
import { api, authApi, errorText, session, type Session } from "@/lib/api";
import type { DepartmentArea, Me } from "@/lib/types";
import { cx } from "@/lib/format";
import { Alert, Logo, Skeleton } from "./ui";
import { LanguageToggle, useI18n } from "./LanguageProvider";
import { SiteFooter } from "./Footer";
import { roleLabel } from "@/lib/i18n";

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
  { href: "/dashboard", key: "dashboard", admin: false },
  { href: "/analytics", key: "analytics", admin: false },
  { href: "/playground", key: "playground", admin: true },
  { href: "/billing", key: "billing", admin: true },
  { href: "/settings", key: "settings", admin: true },
] as const;

export function AppShell({ children, adminOnly = false }: { children: React.ReactNode; adminOnly?: boolean }) {
  const s = useSession();
  const router = useRouter();
  const path = usePathname();
  const mounted = useSyncExternalStore(noop, () => true, () => false);
  const [me, setMe] = useState<Me | null>(null);
  const [error, setError] = useState<string | null>(null);
  const { t } = useI18n();

  const refreshMe = useCallback(
    () => api.me().then((m) => { setMe(m); setError(null); }, (e: unknown) => setError(errorText(e))),
    [],
  );

  const sessionKey = s ? `${s.kind}:${s.role}:${s.emailMasked}:${s.token ?? ""}` : "";
  useEffect(() => {
    if (!session.get()) {
      router.replace("/");
      return;
    }
    void refreshMe();
    const onCredits = () => { void refreshMe(); };
    window.addEventListener("pqr-credits", onCredits);
    return () => window.removeEventListener("pqr-credits", onCredits);
  }, [sessionKey, router, refreshMe]);

  if (!mounted || !s) {
    return (
      <div aria-busy="true" aria-label={t.common.loading} className="min-h-screen bg-slate-50">
        <div className="border-b border-slate-200 bg-white px-4 py-3">
          <div className="mx-auto flex max-w-7xl items-center justify-between">
            <Skeleton className="h-8 w-32" />
            <Skeleton className="h-7 w-40" />
          </div>
        </div>
        <div className="mx-auto max-w-7xl space-y-4 px-4 py-6">
          <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
            {[0, 1, 2, 3].map((k) => <Skeleton key={k} className="h-20 rounded-xl" />)}
          </div>
          <Skeleton className="h-96 rounded-xl" />
        </div>
      </div>
    );
  }

  const isAdmin = s.role === "ADMIN";
  const credits = me?.tenant.creditsBalance ?? 0;
  return (
    <Ctx.Provider value={{ me, areas: me?.areas ?? [], isAdmin, refreshMe }}>
      <div className="flex min-h-screen flex-col bg-slate-50">
        <header className="sticky top-0 z-20 border-b border-slate-200 bg-white/90 backdrop-blur">
          <div className="mx-auto flex max-w-7xl flex-wrap items-center gap-x-6 gap-y-2 px-4 py-3">
            <Link href="/dashboard"><Logo /></Link>
            <nav className="order-3 -mx-1 flex w-full gap-1 overflow-x-auto md:order-none md:w-auto">
              {nav.filter((n) => isAdmin || !n.admin).map((n) => (
                <Link key={n.href} href={n.href} aria-current={path === n.href ? "page" : undefined}
                  className={cx("whitespace-nowrap rounded-md px-3 py-1.5 text-sm", path === n.href ? "bg-indigo-50 font-medium text-indigo-700" : "text-slate-600 hover:bg-slate-100")}>
                  {t.shell.nav[n.key]}
                </Link>
              ))}
            </nav>
            <div className="ml-auto flex items-center gap-3">
              <LanguageToggle />
              {isAdmin && (
                <Link href="/billing" title={t.shell.creditsTitle}
                  className={cx("rounded-full px-3 py-1 text-xs font-semibold", credits === 0 ? "bg-rose-100 text-rose-700" : credits <= 2 ? "bg-amber-100 text-amber-800" : "bg-emerald-100 text-emerald-800")}>
                  {t.shell.credits(credits)}
                </Link>
              )}
              <div className="hidden text-right text-xs leading-tight lg:block">
                <div className="font-medium text-slate-800">{me?.tenant.companyName ?? s.companyName}</div>
                <div className="text-slate-500">
                  {s.emailMasked} · <span className={cx("font-semibold", isAdmin ? "text-indigo-600" : "text-teal-600")}>
                    {roleLabel(t, isAdmin ? "ADMIN" : "SPECIALIST", me?.user.areaName)}
                  </span>
                </div>
              </div>
              <button type="button" onClick={async () => { await authApi.signOut(); router.replace("/"); }}
                className="rounded-md border border-slate-200 px-2.5 py-1 text-xs text-slate-600 hover:bg-slate-100">
                {t.shell.signOut}
              </button>
            </div>
          </div>
        </header>
        {error && (
          <div className="mx-auto mt-4 max-w-7xl px-4">
            <Alert title={t.shell.connectionProblem}>{error}</Alert>
          </div>
        )}
        {me?.tenant.accountStatus === "CANCELED" && (
          <div className="mx-auto mt-4 max-w-7xl px-4">
            <Alert tone="warning" title={t.shell.canceledTitle}>
              {t.shell.canceledBody}{isAdmin && t.shell.canceledAdmin}
            </Alert>
          </div>
        )}
        <main className="mx-auto w-full max-w-7xl flex-1 px-4 py-6">
          {adminOnly && !isAdmin ? <Restricted /> : children}
        </main>
        <SiteFooter compact />
      </div>
    </Ctx.Provider>
  );
}

function Restricted() {
  const { t } = useI18n();
  return (
    <div className="mx-auto max-w-lg rounded-2xl border border-slate-200 bg-white p-8 text-center shadow-sm">
      <span aria-hidden="true" className="mx-auto grid h-11 w-11 place-items-center rounded-full bg-slate-100 text-slate-600">
        <svg viewBox="0 0 24 24" className="h-5 w-5" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
          <rect x="4" y="11" width="16" height="10" rx="2" />
          <path d="M8 11V7a4 4 0 0 1 8 0v4" />
        </svg>
      </span>
      <h1 className="mt-3 text-lg font-semibold text-slate-900">{t.shell.restrictedTitle}</h1>
      <p className="mt-1 text-sm text-slate-600">{t.shell.restrictedBody}</p>
      <Link href="/dashboard" className="mt-4 inline-block rounded-md bg-slate-900 px-4 py-2 text-sm text-white hover:bg-slate-800">{t.shell.goInbox}</Link>
    </div>
  );
}

export function Card({ title, actions, children, className, bodyClassName }: { title?: React.ReactNode; actions?: React.ReactNode; children: React.ReactNode; className?: string; bodyClassName?: string }) {
  return (
    <section className={cx("min-w-0 rounded-xl border border-slate-200 bg-white shadow-sm", className)}>
      {(title || actions) && (
        <div className="flex items-center justify-between gap-2 border-b border-slate-100 px-4 py-2.5">
          <h2 className="text-sm font-semibold text-slate-800">{title}</h2>
          {actions}
        </div>
      )}
      <div className={cx("p-4", bodyClassName)}>{children}</div>
    </section>
  );
}

export function Modal({ open, onClose, title, children, dismissible = true }: {
  open: boolean; onClose: () => void; title: string; children: React.ReactNode; dismissible?: boolean;
}) {
  const { t } = useI18n();
  useEffect(() => {
    if (!open || !dismissible) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, dismissible, onClose]);

  if (!open) return null;
  return (
    <div className="fixed inset-0 z-50 grid place-items-center bg-slate-900/50 p-4" onClick={dismissible ? onClose : undefined}>
      <div role="dialog" aria-modal="true" aria-label={title} className="w-full max-w-md rounded-2xl bg-white shadow-xl" onClick={(e) => e.stopPropagation()}>
        <div className="flex items-center justify-between border-b border-slate-100 px-5 py-3">
          <h3 className="font-semibold text-slate-900">{title}</h3>
          {dismissible && <button type="button" onClick={onClose} aria-label={t.common.close} className="rounded px-1 text-slate-500 hover:text-slate-700">✕</button>}
        </div>
        <div className="p-5">{children}</div>
      </div>
    </div>
  );
}
