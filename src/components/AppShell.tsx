"use client";

import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { createContext, useCallback, useContext, useEffect, useState, useSyncExternalStore } from "react";
import { api, session, type Session } from "@/lib/api";
import type { DepartmentArea, Tenant } from "@/lib/types";
import { cx } from "@/lib/format";

interface ShellCtx {
  tenant: Tenant | null;
  areas: DepartmentArea[];
  refreshTenant: () => Promise<void>;
}
const Ctx = createContext<ShellCtx>({ tenant: null, areas: [], refreshTenant: async () => {} });
export const useTenant = () => useContext(Ctx);

const noop = () => () => {};
function subscribe(cb: () => void) {
  window.addEventListener("pqr-session", cb);
  window.addEventListener("storage", cb);
  return () => {
    window.removeEventListener("pqr-session", cb);
    window.removeEventListener("storage", cb);
  };
}
let cached: { raw: string | null; value: Session | null } = { raw: null, value: null };
function snapshot(): Session | null {
  const raw = window.localStorage.getItem("pqr.session");
  if (raw !== cached.raw) cached = { raw, value: session.get() };
  return cached.value;
}
export function useSession() {
  return useSyncExternalStore(subscribe, snapshot, () => null);
}

const nav = [
  { href: "/dashboard", label: "PQR Inbox" },
  { href: "/playground", label: "Webhook Playground" },
  { href: "/billing", label: "Billing & Credits" },
  { href: "/settings", label: "Settings" },
];

export function AppShell({ children }: { children: React.ReactNode }) {
  const s = useSession();
  const router = useRouter();
  const path = usePathname();
  const [tenant, setTenant] = useState<Tenant | null>(null);
  const [areas, setAreas] = useState<DepartmentArea[]>([]);
  const [error, setError] = useState<string | null>(null);
  const checked = useSyncExternalStore(noop, () => true, () => false); // false during SSR/hydration

  const refreshTenant = useCallback(
    () =>
      api.me().then(
        (me) => {
          setTenant(me.tenant);
          setAreas(me.areas);
          setError(null);
        },
        (e: unknown) => setError(e instanceof Error ? e.message : String(e)),
      ),
    [],
  );

  useEffect(() => {
    if (!session.get()) {
      router.replace("/");
      return;
    }
    refreshTenant();
    const onCredits = () => refreshTenant();
    window.addEventListener("pqr-credits", onCredits);
    return () => window.removeEventListener("pqr-credits", onCredits);
  }, [s, router, refreshTenant]);

  if (!checked || !s) return <div className="p-10 text-sm text-slate-500">Loading…</div>;

  const credits = tenant?.creditsBalance ?? 0;
  return (
    <Ctx.Provider value={{ tenant, areas, refreshTenant }}>
      <div className="min-h-screen bg-slate-50">
        <header className="sticky top-0 z-20 border-b border-slate-200 bg-white/90 backdrop-blur">
          <div className="mx-auto flex max-w-7xl flex-wrap items-center gap-x-6 gap-y-2 px-4 py-3">
            <Link href="/dashboard" className="flex items-center gap-2 font-semibold text-slate-900">
              <span className="grid h-7 w-7 place-items-center rounded-lg bg-indigo-600 text-xs font-bold text-white">PQR</span>
              <span className="hidden sm:inline">pqr-mcp-audit</span>
            </Link>
            <nav className="order-3 -mx-1 flex w-full gap-1 overflow-x-auto md:order-none md:w-auto">
              {nav.map((n) => (
                <Link key={n.href} href={n.href}
                  className={cx("whitespace-nowrap rounded-md px-3 py-1.5 text-sm", path === n.href ? "bg-indigo-50 font-medium text-indigo-700" : "text-slate-600 hover:bg-slate-100")}>
                  {n.label}
                </Link>
              ))}
            </nav>
            <div className="ml-auto flex items-center gap-3">
              <Link href="/billing" title="Remaining PQR credits"
                className={cx("rounded-full px-3 py-1 text-xs font-semibold", credits === 0 ? "bg-rose-100 text-rose-700" : credits <= 2 ? "bg-amber-100 text-amber-800" : "bg-emerald-100 text-emerald-800")}>
                {credits} credits · {tenant?.plan ?? "…"}
              </Link>
              <div className="hidden text-right text-xs leading-tight lg:block">
                <div className="font-medium text-slate-800">{tenant?.companyName ?? s.companyName}</div>
                <div className="text-slate-500">{s.user}</div>
              </div>
              <button onClick={() => { session.clear(); router.replace("/"); }} className="rounded-md border border-slate-200 px-2.5 py-1 text-xs text-slate-600 hover:bg-slate-100">
                Sign out
              </button>
            </div>
          </div>
        </header>
        {error && (
          <div className="mx-auto mt-4 max-w-7xl px-4">
            <div className="rounded-md bg-rose-50 px-3 py-2 text-sm text-rose-700">
              Cannot reach the backend ({error}). Is the Go local server running on port 8080?
            </div>
          </div>
        )}
        <main className="mx-auto max-w-7xl px-4 py-6">{children}</main>
      </div>
    </Ctx.Provider>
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

export function Modal({ open, onClose, title, children }: { open: boolean; onClose: () => void; title: string; children: React.ReactNode }) {
  if (!open) return null;
  return (
    <div className="fixed inset-0 z-50 grid place-items-center bg-slate-900/50 p-4" onClick={onClose}>
      <div role="dialog" aria-modal="true" aria-label={title} className="w-full max-w-md rounded-2xl bg-white shadow-xl" onClick={(e) => e.stopPropagation()}>
        <div className="flex items-center justify-between border-b border-slate-100 px-5 py-3">
          <h3 className="font-semibold text-slate-900">{title}</h3>
          <button onClick={onClose} aria-label="Close" className="text-slate-400 hover:text-slate-600">✕</button>
        </div>
        <div className="p-5">{children}</div>
      </div>
    </div>
  );
}
