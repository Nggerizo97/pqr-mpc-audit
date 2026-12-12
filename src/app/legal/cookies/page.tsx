"use client";

import { useI18n } from "@/components/LanguageProvider";
import { legalDocs } from "@/lib/legal";
import { LegalView } from "@/components/Footer";

export default function CookiesPage() {
  const { lang } = useI18n();
  const doc = legalDocs[lang].cookies;
  return (
    <LegalView doc={doc}>
      <div className="mt-5 overflow-x-auto rounded-xl border border-slate-200">
        <table className="w-full min-w-[540px] text-left text-xs">
          <thead className="bg-slate-50 uppercase tracking-wide text-slate-600">
            <tr>
              <th className="px-3 py-2.5">{doc.tableCols.key}</th>
              <th className="px-3 py-2.5">{doc.tableCols.storage}</th>
              <th className="px-3 py-2.5">{doc.tableCols.purpose}</th>
              <th className="px-3 py-2.5">{doc.tableCols.duration}</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-100 text-slate-700">
            {doc.rows.map((r) => (
              <tr key={r.key}>
                <td className="px-3 py-2.5 font-mono text-[11px] text-slate-900">{r.key}</td>
                <td className="whitespace-nowrap px-3 py-2.5 font-mono text-[11px] text-slate-600">{r.storage}</td>
                <td className="px-3 py-2.5">{r.purpose}</td>
                <td className="px-3 py-2.5 text-slate-600">{r.duration}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </LegalView>
  );
}
