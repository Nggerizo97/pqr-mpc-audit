"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { Logo } from "@/components/ui";
import { LanguageToggle, useI18n } from "@/components/LanguageProvider";
import { SiteFooter } from "@/components/Footer";
import { legalDocs } from "@/lib/legal";
import { cx } from "@/lib/format";

export default function LegalLayout({ children }: { children: React.ReactNode }) {
  const path = usePathname();
  const { lang, t } = useI18n();
  const L = legalDocs[lang];
  const tabs = [
    { href: "/legal/privacy", label: t.footer.privacy },
    { href: "/legal/terms", label: t.footer.terms },
    { href: "/legal/refunds", label: t.footer.refunds },
    { href: "/legal/cookies", label: t.footer.cookies },
  ];

  return (
    <div className="flex min-h-screen flex-col bg-slate-50">
      <header className="sticky top-0 z-20 border-b border-slate-200 bg-white/95 backdrop-blur">
        <div className="mx-auto flex max-w-4xl flex-wrap items-center justify-between gap-3 px-4 py-3">
          <Link href="/"><Logo /></Link>
          <div className="flex items-center gap-3">
            <Link href="/" className="text-xs font-medium text-slate-600 hover:text-slate-900">{L.backHome}</Link>
            <LanguageToggle />
          </div>
        </div>
        <nav aria-label={L.navLabel} className="mx-auto flex max-w-4xl gap-1 overflow-x-auto px-4 pb-2.5">
          {tabs.map((tb) => (
            <Link
              key={tb.href}
              href={tb.href}
              aria-current={path === tb.href ? "page" : undefined}
              className={cx(
                "whitespace-nowrap rounded-md px-3 py-1.5 text-xs font-medium",
                path === tb.href ? "bg-indigo-50 text-indigo-700" : "text-slate-600 hover:bg-slate-100 hover:text-slate-900",
              )}
            >
              {tb.label}
            </Link>
          ))}
        </nav>
      </header>
      <main className="mx-auto w-full max-w-4xl flex-1 px-4 py-8">
        {children}
      </main>
      <SiteFooter />
    </div>
  );
}
