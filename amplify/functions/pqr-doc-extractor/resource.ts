import { defineGoFunction } from "../go-function";

/**
 * S3 document inbox extractor (Go, linux/arm64). Triggered by EventBridge
 * "Object Created" events for tenants/{tenantId}/inbox/{uuid}.upload; converts
 * .pdf/.docx/.xlsx/.txt to a PQR payload and forwards it to pqr-ingest-webhook.
 * Source: backend-go/cmd/lambda/pqr-doc-extractor
 */
export const pqrDocExtractor = defineGoFunction({ cmd: "pqr-doc-extractor", timeoutSeconds: 120, memoryMB: 1024, resourceGroupName: "data" });
