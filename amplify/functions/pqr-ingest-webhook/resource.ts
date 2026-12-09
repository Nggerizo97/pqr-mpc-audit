import { defineGoFunction } from "../go-function";

/** POST /v1/pqr/ingest — X-API-Key auth, atomic credit check, attachment scan. Source: backend-go/cmd/lambda/pqr-ingest-webhook */
export const pqrIngestWebhook = defineGoFunction({ cmd: "pqr-ingest-webhook", timeoutSeconds: 15, memoryMB: 512, resourceGroupName: "data" });
