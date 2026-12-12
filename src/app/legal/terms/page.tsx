"use client";

import { useI18n } from "@/components/LanguageProvider";
import { legalDocs } from "@/lib/legal";
import { LegalView } from "@/components/Footer";

export default function TermsPage() {
  const { lang } = useI18n();
  return <LegalView doc={legalDocs[lang].terms} />;
}
