import { defineGoFunction } from "../go-function";

/** AppSync mutation approveAndClosePqr: SES dual email + S3 audit archive. */
export const pqrCloseNotifier = defineGoFunction({ cmd: "pqr-close-notifier", timeoutSeconds: 20, resourceGroupName: "data" });
