export const fmtDateTime = (iso?: string) =>
  iso
    ? new Intl.DateTimeFormat("es-CO", { dateStyle: "medium", timeStyle: "short", timeZone: "America/Bogota" }).format(new Date(iso))
    : "—";

export const fmtDate = (iso?: string) =>
  iso ? new Intl.DateTimeFormat("es-CO", { dateStyle: "medium", timeZone: "America/Bogota" }).format(new Date(iso)) : "—";

export const fmtUsd = (n: number) => new Intl.NumberFormat("en-US", { style: "currency", currency: "USD" }).format(n);

export const prettyJson = (s: string) => {
  try {
    return JSON.stringify(JSON.parse(s), null, 2);
  } catch {
    return s;
  }
};

export const cx = (...c: (string | false | null | undefined)[]) => c.filter(Boolean).join(" ");

/** Display-only bullet mask for API key prefixes: sk_live_9a8b•••• */
export const maskKey = (prefix: string) => `${prefix}••••••••`;
