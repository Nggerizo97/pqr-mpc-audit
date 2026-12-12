"use client";

import { useI18n } from "@/components/LanguageProvider";
import { legalDocs } from "@/lib/legal";
import { LegalView } from "@/components/Footer";

export default function PrivacyPage() {
  const { lang } = useI18n();
  const doc = legalDocs[lang].privacy;
  return (
    <LegalView doc={doc}>
      <div className="mt-4 flex flex-wrap items-center justify-between gap-3 rounded-xl border border-indigo-100 bg-indigo-50/60 px-4 py-3 text-xs text-indigo-950">
        <span>
          <b>Habeas Data (Ley 1581 de 2012):</b> {doc.habeasBanner}
        </span>
        <a
          href="#habeas-data"
          className="rounded-md bg-indigo-600 px-3 py-1.5 font-semibold text-white hover:bg-indigo-700"
        >
          {doc.habeasCta}
        </a>
      </div>
    </LegalView>
  );
}
