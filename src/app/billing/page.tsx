"use client";

import { useCallback, useEffect, useState } from "react";
import { AppShell, Card, Modal, useMe } from "@/components/AppShell";
import { Alert, Spinner } from "@/components/ui";
import { api, errorText } from "@/lib/api";
import type { BillingEntry, CreditPack } from "@/lib/types";
import { cx, fmtDateTime, fmtUsd } from "@/lib/format";

export default function BillingPage() {
  return (
    <AppShell adminOnly>
      <Billing />
    </AppShell>
  );
}

const txStyle: Record<BillingEntry["transactionType"], string> = {
  TRIAL_GRANT: "bg-sky-100 text-sky-800",
  PQR_CONSUMPTION: "bg-slate-100 text-slate-700",
  TOPUP_SIMULATED: "bg-emerald-100 text-emerald-800",
  CREDIT_RETAINED: "bg-zinc-100 text-zinc-700",
};

const txLabel: Record<BillingEntry["transactionType"], string> = {
  TRIAL_GRANT: "Créditos de prueba",
  PQR_CONSUMPTION: "Consumo por PQR",
  TOPUP_SIMULATED: "Recarga simulada",
  CREDIT_RETAINED: "Crédito retenido (antispam)",
};

function Billing() {
  const { me, refreshMe } = useMe();
  const tenant = me?.tenant;
  const [ledger, setLedger] = useState<BillingEntry[]>([]);
  const [packs, setPacks] = useState<CreditPack[]>([]);
  const [pack, setPack] = useState<CreditPack | null>(null);
  const [step, setStep] = useState<"form" | "processing" | "done">("form");
  const [err, setErr] = useState<string | null>(null);

  const load = useCallback(
    () =>
      Promise.all([api.ledger(), api.packs()]).then(([l, p]) => {
        setLedger(l.items);
        setPacks(p.packs);
      }),
    [],
  );
  useEffect(() => {
    load().catch(() => {});
  }, [load]);

  async function pay() {
    if (!pack) return;
    setStep("processing");
    setErr(null);
    try {
      await new Promise((r) => setTimeout(r, 900));
      await api.checkout(pack.id);
      setStep("done");
      await Promise.all([load(), refreshMe()]);
    } catch (e) {
      setErr(errorText(e));
      setStep("form");
    }
  }

  const consumed = ledger.filter((e) => e.transactionType === "PQR_CONSUMPTION").length;
  const spent = ledger.reduce((a, e) => a + (e.transactionType === "TOPUP_SIMULATED" ? e.amountUsd : 0), 0);

  return (
    <div className="space-y-4">
      <div>
        <h1 className="text-xl font-semibold text-slate-900">Facturación y créditos</h1>
        <p className="text-sm text-slate-500">Consulta tu saldo disponible, adquiere paquetes de créditos y audita cada movimiento contable.</p>
      </div>
      <div className="grid gap-3 sm:grid-cols-4">
        <div className={cx("rounded-xl p-5 text-white sm:col-span-2", (tenant?.creditsBalance ?? 0) === 0 ? "bg-rose-600" : "bg-indigo-600")}>
          <p className="text-sm opacity-80">Créditos disponibles</p>
          <p className="mt-1 text-5xl font-bold tabular-nums">{tenant?.creditsBalance ?? "—"}</p>
          <p className="mt-2 text-sm opacity-90">
            {tenant?.plan === "TRIAL" ? "Prueba gratuita" : "Pago por consumo"} · 1 crédito = 1 PQR radicada
            {(tenant?.creditsBalance ?? 1) === 0 && " · el webhook está respondiendo HTTP 402"}
          </p>
        </div>
        <div className="rounded-xl border border-slate-200 bg-white p-5">
          <p className="text-xs text-slate-500">PQR procesadas</p>
          <p className="mt-1 text-3xl font-semibold">{consumed}</p>
        </div>
        <div className="rounded-xl border border-slate-200 bg-white p-5">
          <p className="text-xs text-slate-500">Total recargado</p>
          <p className="mt-1 text-3xl font-semibold">{fmtUsd(spent)}</p>
        </div>
      </div>

      <Card title="Comprar paquetes de créditos">
        <div className="grid gap-3 sm:grid-cols-3">
          {packs.map((p) => (
            <div key={p.id} className="rounded-xl border border-slate-200 p-4">
              <p className="font-semibold text-slate-900">{p.label}</p>
              <p className="mt-1 text-2xl font-bold">{fmtUsd(p.amountUsd)}</p>
              <p className="text-xs text-slate-500">{fmtUsd(p.amountUsd / p.credits)} por PQR</p>
              <button onClick={() => { setPack(p); setStep("form"); setErr(null); }}
                className="mt-3 w-full rounded-md bg-slate-900 py-2 text-sm font-semibold text-white hover:bg-slate-800">
                Simular pago
              </button>
            </div>
          ))}
        </div>
        <p className="mt-3 text-xs text-slate-500">
          Los pagos operan en modo simulación: la confirmación pasa exactamente por la misma validación HMAC de webhook que una pasarela real (Wompi, Stripe)
          y los créditos se abonan una sola vez por referencia.
        </p>
      </Card>

      <Card title="Libro contable de facturación (auditoría inmutable)">
        <div className="-mx-4 -mb-4 overflow-x-auto">
          <table className="w-full min-w-[640px] text-sm">
            <thead className="bg-slate-50 text-left text-xs uppercase tracking-wide text-slate-500">
              <tr><th className="px-4 py-2">Fecha y hora</th><th className="px-4 py-2">Movimiento</th><th className="px-4 py-2">Referencia</th><th className="px-4 py-2 text-right">Créditos</th><th className="px-4 py-2 text-right">Saldo</th><th className="px-4 py-2 text-right">Valor</th></tr>
            </thead>
            <tbody className="divide-y divide-slate-100">
              {ledger.map((e) => (
                <tr key={e.id}>
                  <td className="whitespace-nowrap px-4 py-2 text-slate-600">{fmtDateTime(e.createdAt)}</td>
                  <td className="px-4 py-2"><span className={cx("rounded px-1.5 py-0.5 text-[11px] font-semibold", txStyle[e.transactionType])}>{txLabel[e.transactionType] ?? e.transactionType}</span></td>
                  <td className="px-4 py-2 font-mono text-xs">
                    {e.referenceCode}
                    {e.reason && <span className="ml-2 rounded bg-zinc-100 px-1.5 py-0.5 font-sans text-[11px] text-zinc-700" title="Crédito retenido como protección antispam">{e.reason}</span>}
                  </td>
                  <td className={cx("px-4 py-2 text-right font-semibold tabular-nums", e.creditsDelta > 0 ? "text-emerald-700" : "text-slate-700")}>{e.creditsDelta > 0 ? `+${e.creditsDelta}` : e.creditsDelta}</td>
                  <td className="px-4 py-2 text-right tabular-nums">{e.balanceAfter}</td>
                  <td className="px-4 py-2 text-right tabular-nums">{e.amountUsd ? fmtUsd(e.amountUsd) : "—"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </Card>

      <Modal open={!!pack} onClose={() => setPack(null)} title="Pasarela de pago (simulación)">
        {pack && step !== "done" && (
          <div className="space-y-3">
            <div className="flex items-center justify-between rounded-lg bg-slate-50 p-3">
              <span className="text-sm">{pack.label}</span>
              <b>{fmtUsd(pack.amountUsd)}</b>
            </div>
            <label className="block text-sm"><span className="mb-1 block text-slate-600">Número de tarjeta (prueba)</span>
              <input readOnly value="4242 4242 4242 4242" className="w-full rounded-md border border-slate-300 bg-slate-50 px-3 py-2 font-mono" /></label>
            <div className="grid grid-cols-2 gap-2">
              <input readOnly value="12 / 29" className="rounded-md border border-slate-300 bg-slate-50 px-3 py-2 font-mono" />
              <input readOnly value="123" className="rounded-md border border-slate-300 bg-slate-50 px-3 py-2 font-mono" />
            </div>
            <p className="text-xs text-slate-500">Solo simulación — no se recopilan datos reales de tarjeta ni se realiza ningún cobro.</p>
            {err && <Alert>{err}</Alert>}
            <button onClick={pay} disabled={step === "processing"} className="flex w-full items-center justify-center gap-2 rounded-md bg-emerald-600 py-2.5 font-semibold text-white disabled:opacity-60">
              {step === "processing" ? <><Spinner /> Confirmando pago…</> : `Pagar ${fmtUsd(pack.amountUsd)}`}
            </button>
          </div>
        )}
        {pack && step === "done" && (
          <div className="text-center">
            <p className="text-4xl">✅</p>
            <p className="mt-2 font-semibold">Pago aprobado</p>
            <p className="text-sm text-slate-600">Se agregaron +{pack.credits} créditos. Nuevo saldo: <b>{tenant?.creditsBalance}</b></p>
            <button onClick={() => setPack(null)} className="mt-4 rounded-md bg-slate-900 px-4 py-2 text-sm text-white">Listo</button>
          </div>
        )}
      </Modal>
    </div>
  );
}
