import { defineGoFunction } from "../go-function";

/** Signed payment webhook (Function URL) + AppSync mutation simulateTopUp. */
export const billingWebhookSim = defineGoFunction({ cmd: "billing-webhook-sim", timeoutSeconds: 10, resourceGroupName: "data" });
