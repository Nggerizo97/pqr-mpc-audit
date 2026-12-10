// Copies the backend secrets from the job environment (GitHub Secrets) into the SSM parameters
// that `secret()` resolves for the branch backend. Values are never printed, and a parameter is
// only rewritten when its value changed (no new SSM version on every run).
//
// Usage: node scripts/ci/sync-backend-secrets.mjs <amplify-app-id> <branch>
//
// GENERATED secrets are only used server-side and never need to be known by a person: when no
// GitHub Secret overrides them, a random value is created once and then kept as it is.
import { randomBytes } from "node:crypto";
import { getSecretClient } from "@aws-amplify/backend-secret";

const NAMES = ["API_KEY_HMAC_PEPPER", "BILLING_WEBHOOK_SECRET", "MCP_SHARED_TOKEN", "SANDBOX_PASSWORD", "INTERNAL_SERVICE_SECRET"];
const GENERATED = ["FEEDBACK_TOKEN_SECRET"];
const [appId, branch] = process.argv.slice(2);
if (!appId || !branch) {
  console.error("usage: sync-backend-secrets.mjs <amplify-app-id> <branch>");
  process.exit(2);
}

const missing = NAMES.filter((n) => !process.env[n]);
if (missing.length) {
  console.error(`Missing GitHub Secrets: ${missing.join(", ")}. Add them under Settings > Secrets and variables > Actions.`);
  process.exit(1);
}

const backendId = { namespace: appId, name: branch, type: "branch" };
const client = getSecretClient();
for (const name of NAMES) {
  const value = process.env[name];
  let current;
  try {
    current = (await client.getSecret(backendId, { name })).value;
  } catch {
    current = undefined; // not set yet
  }
  if (current === value) {
    console.log(`${name}: unchanged`);
    continue;
  }
  await client.setSecret(backendId, name, value);
  console.log(`${name}: ${current === undefined ? "created" : "updated"}`);
}

for (const name of GENERATED) {
  const override = process.env[name];
  let current;
  try {
    current = (await client.getSecret(backendId, { name })).value;
  } catch {
    current = undefined;
  }
  if (override ? current === override : current) {
    console.log(`${name}: unchanged`);
    continue;
  }
  await client.setSecret(backendId, name, override || randomBytes(32).toString("hex"));
  console.log(`${name}: ${current === undefined ? "created" : "updated"}${override ? "" : " (generated)"}`);
}
