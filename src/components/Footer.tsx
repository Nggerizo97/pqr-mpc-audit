"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import { Logo } from "./ui";
import { useI18n } from "./LanguageProvider";
import { cx } from "@/lib/format";

import type { LegalDoc } from "@/lib/legal";

const COOKIE_KEY = "pqr.cookieNotice.v1";

export function LegalView({ doc, children }: { doc: LegalDoc; children?: React.ReactNode }) {
  return (
    <article className="rounded-2xl border border-slate-200 bg-white p-6 shadow-sm sm:p-8">
      <p className="text-xs font-medium text-slate-500">{doc.updated}</p>
      <h1 className="mt-1 text-2xl font-bold tracking-tight text-slate-900 sm:text-3xl">{doc.title}</h1>
      <p className="mt-3 text-sm leading-relaxed text-slate-600">{doc.summary}</p>
      {children}
      <div className="mt-6 space-y-6 border-t border-slate-100 pt-6">
        {doc.sections.map((s) => (
          <section key={s.heading} id={s.id} className="scroll-mt-24 space-y-2">
            <h2 className="text-base font-semibold text-slate-900">{s.heading}</h2>
            {s.paragraphs.map((p, i) => (
              <p key={i} className="text-sm leading-relaxed text-slate-700">{p}</p>
            ))}
            {s.bullets && (
              <ul className="list-disc space-y-1.5 pl-5 text-sm leading-relaxed text-slate-700">
                {s.bullets.map((b) => <li key={b}>{b}</li>)}
              </ul>
            )}
          </section>
        ))}
      </div>
    </article>
  );
}

export function SiteFooter({ compact = false }: { compact?: boolean }) {
  const { t } = useI18n();
  const F = t.footer;
  return (
    <footer className={cx("border-t border-slate-200 bg-white text-xs text-slate-600", compact ? "py-4" : "py-8")}>
      <div className={cx("mx-auto flex flex-wrap items-center justify-between gap-x-6 gap-y-3 px-4", compact ? "max-w-7xl" : "max-w-6xl")}>
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
          {!compact && <Logo className="text-sm" />}
          <span>{F.copyright}</span>
          <span className="text-slate-300" aria-hidden="true">·</span>
          <span>{F.entity}</span>
          <span className="text-slate-300" aria-hidden="true">·</span>
          <a href={`mailto:${F.contactEmail}`} className="text-slate-700 underline-offset-2 hover:text-indigo-700 hover:underline">
            {F.contactEmail}
          </a>
        </div>
        <nav aria-label={F.legalNav} className="flex flex-wrap items-center gap-x-4 gap-y-1">
          <Link href="/legal/privacy" className="hover:text-indigo-700 hover:underline">{F.privacy}</Link>
          <Link href="/legal/terms" className="hover:text-indigo-700 hover:underline">{F.terms}</Link>
          <Link href="/legal/refunds" className="hover:text-indigo-700 hover:underline">{F.refunds}</Link>
          <Link href="/legal/cookies" className="hover:text-indigo-700 hover:underline">{F.cookies}</Link>
        </nav>
      </div>
    </footer>
  );
}

export function CookieBanner() {
  const { t } = useI18n();
  const C = t.cookieBanner;
  const [visible, setVisible] = useState(false);

  useEffect(() => {
    try {
      if (window.localStorage.getItem(COOKIE_KEY) !== "1") {
        setVisible(true); // eslint-disable-line react-hooks/set-state-in-effect
      }
    } catch {
      // Restricted storage mode: keep UI unblocked.
    }
  }, []);

  if (!visible) return null;

  function dismiss() {
    try {
      window.localStorage.setItem(COOKIE_KEY, "1");
    } catch {
      // Ignore storage write errors in private/sandboxed contexts.
    }
    setVisible(false);
  }

  return (
    <aside
      aria-label={C.ariaLabel}
      className="pointer-events-none fixed inset-x-0 bottom-3 z-40 px-3"
    >
      <div className="pointer-events-auto mx-auto flex max-w-3xl flex-wrap items-center justify-between gap-3 rounded-xl border border-slate-200 bg-white/95 px-4 py-2.5 text-xs text-slate-700 shadow-lg backdrop-blur">
        <p className="min-w-0 flex-1 leading-relaxed">
          {C.message}{" "}
          <Link href="/legal/cookies" className="font-medium text-indigo-700 underline underline-offset-2 hover:text-indigo-800">
            {t.footer.cookies}
          </Link>
          {" · "}
          <Link href="/legal/privacy" className="font-medium text-indigo-700 underline underline-offset-2 hover:text-indigo-800">
            {t.footer.privacy}
          </Link>
        </p>
        <button
          type="button"
          onClick={dismiss}
          className="shrink-0 rounded-md bg-slate-900 px-3 py-1.5 text-xs font-semibold text-white hover:bg-slate-800"
        >
          {C.accept}
        </button>
      </div>
    </aside>
  );
}
