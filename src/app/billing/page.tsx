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
      await new Promise((r) => setTimeout(r, 900)); // gateway round-trip feel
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
      <div className="grid gap-3 sm:grid-cols-4">
        <div className={cx("rounded-xl p-5 text-white sm:col-span-2", (tenant?.creditsBalance ?? 0) === 0 ? "bg-rose-600" : "bg-indigo-600")}>
          <p className="text-sm opacity-80">Available credits</p>
          <p className="mt-1 text-5xl font-bold tabular-nums">{tenant?.creditsBalance ?? "—"}</p>
          <p className="mt-2 text-sm opacity-90">
            {tenant?.plan === "TRIAL" ? "Free trial" : "Pay-as-you-go"} · 1 credit = 1 ingested PQR
            {(tenant?.creditsBalance ?? 1) === 0 && " · webhook is returning HTTP 402"}
          </p>
        </div>
        <div className="rounded-xl border border-slate-200 bg-white p-5">
          <p className="text-xs text-slate-500">PQRs processed</p>
          <p className="mt-1 text-3xl font-semibold">{consumed}</p>
        </div>
        <div className="rounded-xl border border-slate-200 bg-white p-5">
          <p className="text-xs text-slate-500">Total top-ups</p>
          <p className="mt-1 text-3xl font-semibold">{fmtUsd(spent)}</p>
        </div>
      </div>

      <Card title="Buy credits">
        <div className="grid gap-3 sm:grid-cols-3">
          {packs.map((p) => (
            <div key={p.id} className="rounded-xl border border-slate-200 p-4">
              <p className="font-semibold text-slate-900">{p.label}</p>
              <p className="mt-1 text-2xl font-bold">{fmtUsd(p.amountUsd)}</p>
              <p className="text-xs text-slate-500">{fmtUsd(p.amountUsd / p.credits)} per PQR</p>
              <button onClick={() => { setPack(p); setStep("form"); setErr(null); }}
                className="mt-3 w-full rounded-md bg-slate-900 py-2 text-sm font-semibold text-white hover:bg-slate-800">
                Simulate payment
              </button>
            </div>
          ))}
        </div>
        <p className="mt-3 text-xs text-slate-500">
          Payments run in simulation mode: the confirmation goes through the same signed-webhook verification a real gateway (Wompi, Stripe) uses,
          and credits are added exactly once per payment.
        </p>
      </Card>

      <Card title="Billing ledger (immutable audit)">
        <div className="-mx-4 -mb-4 overflow-x-auto">
          <table className="w-full min-w-[640px] text-sm">
            <thead className="bg-slate-50 text-left text-xs uppercase tracking-wide text-slate-500">
              <tr><th className="px-4 py-2">Date</th><th className="px-4 py-2">Type</th><th className="px-4 py-2">Reference</th><th className="px-4 py-2 text-right">Credits</th><th className="px-4 py-2 text-right">Balance</th><th className="px-4 py-2 text-right">Amount</th></tr>
            </thead>
            <tbody className="divide-y divide-slate-100">
              {ledger.map((e) => (
                <tr key={e.id}>
                  <td className="whitespace-nowrap px-4 py-2 text-slate-600">{fmtDateTime(e.createdAt)}</td>
                  <td className="px-4 py-2"><span className={cx("rounded px-1.5 py-0.5 text-[11px] font-semibold", txStyle[e.transactionType])}>{e.transactionType}</span></td>
                  <td className="px-4 py-2 font-mono text-xs">
                    {e.referenceCode}
                    {e.reason && <span className="ml-2 rounded bg-zinc-100 px-1.5 py-0.5 font-sans text-[11px] text-zinc-700" title="Credit kept as anti-spam protection">{e.reason}</span>}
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

      <Modal open={!!pack} onClose={() => setPack(null)} title="Checkout (simulation)">
        {pack && step !== "done" && (
          <div className="space-y-3">
            <div className="flex items-center justify-between rounded-lg bg-slate-50 p-3">
              <span className="text-sm">{pack.label}</span>
              <b>{fmtUsd(pack.amountUsd)}</b>
            </div>
            <label className="block text-sm"><span className="mb-1 block text-slate-600">Card number (test)</span>
              <input readOnly value="4242 4242 4242 4242" className="w-full rounded-md border border-slate-300 bg-slate-50 px-3 py-2 font-mono" /></label>
            <div className="grid grid-cols-2 gap-2">
              <input readOnly value="12 / 29" className="rounded-md border border-slate-300 bg-slate-50 px-3 py-2 font-mono" />
              <input readOnly value="123" className="rounded-md border border-slate-300 bg-slate-50 px-3 py-2 font-mono" />
            </div>
            <p className="text-xs text-slate-500">Simulation only — no real card data is collected or charged.</p>
            {err && <Alert>{err}</Alert>}
            <button onClick={pay} disabled={step === "processing"} className="flex w-full items-center justify-center gap-2 rounded-md bg-emerald-600 py-2.5 font-semibold text-white disabled:opacity-60">
              {step === "processing" ? <><Spinner /> Confirming payment…</> : `Pay ${fmtUsd(pack.amountUsd)}`}
            </button>
          </div>
        )}
        {pack && step === "done" && (
          <div className="text-center">
            <p className="text-4xl">✅</p>
            <p className="mt-2 font-semibold">Payment approved</p>
            <p className="text-sm text-slate-600">+{pack.credits} credits added. New balance: <b>{tenant?.creditsBalance}</b></p>
            <button onClick={() => setPack(null)} className="mt-4 rounded-md bg-slate-900 px-4 py-2 text-sm text-white">Done</button>
          </div>
        )}
      </Modal>
    </div>
  );
}
