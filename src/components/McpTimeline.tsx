"use client";

import { useState } from "react";
import type { McpTraceLog } from "@/lib/types";
import { cx, prettyJson } from "@/lib/format";

/**
 * MCP execution timeline. Bars are positioned by real start time and latency,
 * so tools that ran concurrently (goroutines + errgroup) visibly overlap.
 */
export function McpTimeline({ traces }: { traces: McpTraceLog[] }) {
  const [open, setOpen] = useState<string | null>(null);
  if (!traces.length)
    return <p className="text-sm text-slate-500">No se ejecutaron herramientas MCP para este caso.</p>;

  const starts = traces.map((t) => new Date(t.timestamp).getTime());
  const t0 = Math.min(...starts);
  const end = Math.max(...traces.map((t, i) => starts[i] + Math.max(t.latencyMs, 1)));
  const span = Math.max(end - t0, 1);
  const wall = end - t0;
  const sum = traces.reduce((a, t) => a + t.latencyMs, 0);

  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center gap-3 text-xs text-slate-500">
        <span>{traces.length} {traces.length === 1 ? "llamado a herramienta" : "llamados a herramientas"}</span>
        <span>Tiempo total <b className="text-slate-700">{wall} ms</b></span>
        <span>Suma de latencias <b className="text-slate-700">{sum} ms</b></span>
        {sum > wall && <span className="rounded bg-teal-50 px-1.5 py-0.5 text-teal-700">⚡ {(sum / Math.max(wall, 1)).toFixed(1)}× más rápido con consultas en paralelo</span>}
      </div>
      <ol className="space-y-1.5">
        {traces.map((t, i) => {
          const left = ((starts[i] - t0) / span) * 100;
          const width = Math.max((Math.max(t.latencyMs, 1) / span) * 100, 1.5);
          const isOpen = open === t.id;
          return (
            <li key={t.id} className="rounded-lg border border-slate-200 bg-white">
              <button onClick={() => setOpen(isOpen ? null : t.id)} className="flex w-full items-center gap-3 px-3 py-2 text-left">
                <span className="w-5 shrink-0 text-xs font-semibold text-slate-400">{t.stepOrder}</span>
                <span className="w-56 shrink-0 truncate font-mono text-xs text-slate-800">{t.toolName}</span>
                <span className="relative h-2.5 flex-1 rounded bg-slate-100">
                  <span
                    className={cx("absolute top-0 h-2.5 rounded", t.status === "SUCCESS" ? "bg-indigo-500" : "bg-rose-500")}
                    style={{ left: `${left}%`, width: `${width}%` }}
                  />
                </span>
                <span className="w-16 shrink-0 text-right font-mono text-xs text-slate-600">{t.latencyMs} ms</span>
                <span className={cx("w-16 shrink-0 text-right text-[11px] font-semibold", t.status === "SUCCESS" ? "text-emerald-600" : "text-rose-600")}>
                  {t.status === "SUCCESS" ? "OK" : "ERROR"}
                </span>
              </button>
              {isOpen && (
                <div className="grid gap-2 border-t border-slate-100 p-3 md:grid-cols-2">
                  <div>
                    <p className="mb-1 text-[11px] font-semibold uppercase tracking-wide text-slate-500">Entrada (tenantId inyectado por el servidor)</p>
                    <pre className="max-h-64 overflow-auto rounded bg-slate-950 p-2 text-[11px] leading-relaxed text-slate-100">{prettyJson(t.inputPayload)}</pre>
                  </div>
                  <div>
                    <p className="mb-1 text-[11px] font-semibold uppercase tracking-wide text-slate-500">Salida</p>
                    <pre className="max-h-64 overflow-auto rounded bg-slate-950 p-2 text-[11px] leading-relaxed text-emerald-200">{prettyJson(t.outputPayload)}</pre>
                  </div>
                </div>
              )}
            </li>
          );
        })}
      </ol>
    </div>
  );
}
