// Cognito PostConfirmation trigger: provisions the tenant workspace.
// Mirrors backend-go/internal/service/provision.go (used by the local server).
import { createHash, randomBytes } from "node:crypto";
import type { PostConfirmationTriggerHandler } from "aws-lambda";
import { Amplify } from "aws-amplify";
import { generateClient } from "aws-amplify/data";
import { getAmplifyDataClientConfig } from "@aws-amplify/backend/function/runtime";

type DataClientEnv = Parameters<typeof getAmplifyDataClientConfig>[0];
import type { Schema } from "../../data/resource";

const TRIAL_CREDITS = 5;
let client: ReturnType<typeof generateClient<Schema>> | undefined;

async function dataClient() {
  if (!client) {
    const { resourceConfig, libraryOptions } = await getAmplifyDataClientConfig(process.env as unknown as DataClientEnv);
    Amplify.configure(resourceConfig, libraryOptions);
    client = generateClient<Schema>();
  }
  return client;
}

function specialistEmail(admin: string, tag: string) {
  const [local, domain] = admin.split("@");
  return `${local.split("+")[0]}+${tag}@${domain}`;
}

export const handler: PostConfirmationTriggerHandler = async (event) => {
  const sub = event.request.userAttributes.sub;
  const email = event.request.userAttributes.email;
  const company = event.request.userAttributes["custom:companyName"] || "Mi Empresa S.A.S.";
  const nit = event.request.userAttributes["custom:nit"] || "";
  const c = await dataClient();

  const existing = await c.models.Tenant.get({ id: sub });
  if (existing.data) return event; // idempotent on retries

  // Initial test key: only the SHA-256 hash is stored in ApiKey; the raw value is
  // kept once in Tenant.initialApiKeyOnce (owner-readable) until the user
  // acknowledges it in Settings (console-api ackInitialApiKey clears it).
  const raw = `sk_test_${randomBytes(24).toString("hex")}`;
  const now = new Date().toISOString();

  await c.models.Tenant.create({
    id: sub, tenantId: sub, companyName: company, nitOrTaxId: nit, plan: "TRIAL",
    creditsBalance: TRIAL_CREDITS, totalProcessed: 0, mcpEndpointUrl: "", autoTopUpEnabled: false,
    initialApiKeyOnce: raw,
  });
  await c.models.BillingLedger.create({
    tenantId: sub, transactionType: "TRIAL_GRANT", creditsDelta: TRIAL_CREDITS, balanceAfter: TRIAL_CREDITS,
    amountUsd: 0, referenceCode: `TRIAL-${sub.slice(0, 8)}`,
  });
  const areas = [
    { name: "Facturación y Cartera", kind: "BILLING", specialistName: "Especialista de Cartera", tag: "cartera", sla: 15 },
    { name: "Mantenimiento y Garantías", kind: "MAINTENANCE", specialistName: "Coordinador de Mantenimiento", tag: "mantenimiento", sla: 10 },
    { name: "Jurídica", kind: "LEGAL", specialistName: "Abogado(a) de Atención al Cliente", tag: "juridica", sla: 15 },
  ] as const;
  for (const a of areas) {
    await c.models.DepartmentArea.create({
      tenantId: sub, name: a.name, kind: a.kind, specialistName: a.specialistName,
      specialistEmail: specialistEmail(email, a.tag), slaBusinessDays: a.sla,
    });
  }
  await c.models.ApiKey.create({
    tenantId: sub, keyPrefix: raw.slice(0, 12), keyHash: createHash("sha256").update(raw).digest("hex"),
    label: "Clave de prueba inicial", isActive: true, createdAt: now,
  });
  return event;
};
