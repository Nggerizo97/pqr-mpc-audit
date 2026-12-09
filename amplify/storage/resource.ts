import { defineStorage } from "@aws-amplify/backend";

/**
 * Attachments and audit reports under tenants/{tenantId}/... Only the Go Lambdas
 * can write (IAM grants in backend.ts, least privilege); the browser gets no
 * direct bucket access.
 */
export const storage = defineStorage({ name: "pqrAttachments" });
