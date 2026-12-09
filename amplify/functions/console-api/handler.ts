// AppSync resolver for tenant console mutations. The tenant is always the
// caller's Cognito sub; ids in arguments are checked against it.
import { createHash, randomBytes } from "node:crypto";
import type { AppSyncResolverEvent, AppSyncIdentityCognito } from "aws-lambda";
import { Amplify } from "aws-amplify";
import { generateClient } from "aws-amplify/data";
import { getAmplifyDataClientConfig } from "@aws-amplify/backend/function/runtime";

type DataClientEnv = Parameters<typeof getAmplifyDataClientConfig>[0];
import type { Schema } from "../../data/resource";

let client: ReturnType<typeof generateClient<Schema>> | undefined;
async function dataClient() {
  if (!client) {
    const { resourceConfig, libraryOptions } = await getAmplifyDataClientConfig(process.env as unknown as DataClientEnv);
    Amplify.configure(resourceConfig, libraryOptions);
    client = generateClient<Schema>();
  }
  return client;
}

type Args = Record<string, unknown>;

function validMcpUrl(u: string) {
  if (!u) return true;
  try {
    const url = new URL(u);
    return url.protocol === "https:" && !url.username && !url.password;
  } catch {
    return false;
  }
}

export const handler = async (event: AppSyncResolverEvent<Args>) => {
  const sub = (event.identity as AppSyncIdentityCognito | null)?.sub;
  if (!sub) throw new Error("Unauthorized");
  const c = await dataClient();
  const a = event.arguments;

  switch (event.info.fieldName) {
    case "mintApiKey": {
      const raw = `sk_test_${randomBytes(24).toString("hex")}`;
      const label = String(a.label ?? "API key").slice(0, 60);
      const { data } = await c.models.ApiKey.create({
        tenantId: sub, keyPrefix: raw.slice(0, 12), keyHash: createHash("sha256").update(raw).digest("hex"),
        label, isActive: true, createdAt: new Date().toISOString(),
      });
      return JSON.stringify({ apiKey: { ...data, keyHash: undefined }, rawApiKey: raw });
    }
    case "revokeApiKey": {
      const { data } = await c.models.ApiKey.get({ id: String(a.id) });
      if (!data || data.tenantId !== sub) throw new Error("Not found");
      await c.models.ApiKey.update({ id: data.id, isActive: false });
      return JSON.stringify({ revoked: true });
    }
    case "ackInitialApiKey": {
      await c.models.Tenant.update({ id: sub, initialApiKeyOnce: null });
      return JSON.stringify({ ok: true });
    }
    case "updateTenantSettings": {
      const url = String(a.mcpEndpointUrl ?? "").trim();
      if (!validMcpUrl(url)) throw new Error("mcpEndpointUrl must be an https URL");
      await c.models.Tenant.update({ id: sub, mcpEndpointUrl: url, autoTopUpEnabled: Boolean(a.autoTopUpEnabled) });
      return JSON.stringify({ ok: true });
    }
    case "savePqrDraft": {
      const { data } = await c.models.PqrCase.get({ id: String(a.caseId) });
      if (!data || data.tenantId !== sub) throw new Error("Not found");
      if (data.status !== "READY_FOR_REVIEW") throw new Error("Draft can only be edited while READY_FOR_REVIEW");
      await c.models.PqrCase.update({ id: data.id, draftResponse: String(a.draftResponse ?? "").slice(0, 10000) });
      return JSON.stringify({ ok: true });
    }
  }
  throw new Error(`Unknown field ${event.info.fieldName}`);
};
