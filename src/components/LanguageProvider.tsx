"use client";

import { createContext, useCallback, useContext, useEffect, useMemo, useSyncExternalStore } from "react";
import { DEFAULT_LANG, dictionaries, LANGS, type Dict, type Lang } from "@/lib/i18n";
import { setFormatLocale } from "@/lib/format";
import { cx } from "@/lib/format";

const STORAGE_KEY = "pqr.lang";
const EVENT = "pqr-lang";

function read(): Lang {
  try {
    const v = window.localStorage.getItem(STORAGE_KEY);
    return v === "en" || v === "es" ? v : DEFAULT_LANG;
  } catch {
    return DEFAULT_LANG; // storage blocked (private mode, policies)
  }
}

function subscribe(cb: () => void) {
  window.addEventListener(EVENT, cb);
  window.addEventListener("storage", cb); // other tabs
  return () => {
    window.removeEventListener(EVENT, cb);
    window.removeEventListener("storage", cb);
  };
}

interface I18nCtx {
  lang: Lang;
  t: Dict;
  setLang: (l: Lang) => void;
}

const Ctx = createContext<I18nCtx>({ lang: DEFAULT_LANG, t: dictionaries[DEFAULT_LANG], setLang: () => {} });

/** Spanish by default (also during prerender); the visitor's choice persists in localStorage. */
export function LanguageProvider({ children }: { children: React.ReactNode }) {
  const lang = useSyncExternalStore(subscribe, read, () => DEFAULT_LANG);
  const t = dictionaries[lang];
  setFormatLocale(t.meta.dateLocale); // idempotent: dates below render in the selected language

  useEffect(() => {
    document.documentElement.lang = t.meta.htmlLang;
  }, [t]);

  const setLang = useCallback((l: Lang) => {
    try {
      window.localStorage.setItem(STORAGE_KEY, l);
    } catch {
      /* ignore: the choice then lasts for this page only */
    }
    window.dispatchEvent(new Event(EVENT));
  }, []);

  const value = useMemo(() => ({ lang, t, setLang }), [lang, t, setLang]);
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

export const useI18n = () => useContext(Ctx);

/** Compact, accessible ES | EN switch. */
export function LanguageToggle({ className }: { className?: string }) {
  const { lang, setLang, t } = useI18n();
  return (
    <div role="group" aria-label={t.common.language} className={cx("inline-flex rounded-md border border-slate-200 p-0.5 text-[11px] font-semibold", className)}>
      {LANGS.map((l) => (
        <button key={l} type="button" onClick={() => setLang(l)} aria-pressed={lang === l} lang={l}
          title={l === "es" ? "Español" : "English"}
          className={cx("rounded px-1.5 py-0.5 uppercase", lang === l ? "bg-slate-900 text-white" : "text-slate-500 hover:bg-slate-100")}>
          {l}
        </button>
      ))}
    </div>
  );
}
