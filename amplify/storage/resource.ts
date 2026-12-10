import { defineStorage } from "@aws-amplify/backend";

/**
 * Attachments, audit reports and the document inbox, all under tenants/{tenantId}/.
 * Hardening lives in backend.ts (it needs the function and table references):
 * Block Public Access, TLS-only and SSE-required bucket policy, inbox objects
 * must carry the pqr-inbox=1 tag, a 1-day lifecycle rule on that tag, CORS for
 * presigned PUTs only, and EventBridge notifications for pqr-doc-extractor.
 * Browsers never get bucket credentials; they only receive 60 s presigned PUTs.
 */
export const storage = defineStorage({ name: "pqrAttachments" });
