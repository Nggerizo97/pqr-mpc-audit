import { defineGoFunction } from "../go-function";

/** Scheduled (weekdays 08:00 Bogotá): claims due SLA reminders; pqr-close-notifier emails the department. */
export const pqrSlaAlerter = defineGoFunction({ cmd: "pqr-sla-alerter", timeoutSeconds: 120, resourceGroupName: "data" });
