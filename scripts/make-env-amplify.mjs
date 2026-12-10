#!/usr/bin/env node
// Builds .env.amplify (gitignored) for "Upload .env" in Amplify Hosting from the
// deployed backend's amplify_outputs.json. Contains no secrets: Cognito ids and
// the console API URL are public identifiers.
//
//   node scripts/make-env-amplify.mjs [path/to/amplify_outputs.json]
import { readFileSync, writeFileSync } from "node:fs";

const src = process.argv[2] ?? "amplify_outputs.json";
let outputs;
try {
  outputs = JSON.parse(readFileSync(src, "utf8"));
} catch (e) {
  console.error(`Cannot read ${src}: ${e.message}\nDeploy the backend first (npx ampx sandbox), or run: npx ampx generate outputs --app-id <app-id> --branch <branch>`);
  process.exit(1);
}

const backend = {
  NEXT_PUBLIC_API_BASE_URL: outputs?.custom?.consoleApiUrl?.replace(/\/$/, ""),
  NEXT_PUBLIC_COGNITO_CLIENT_ID: outputs?.auth?.user_pool_client_id,
  NEXT_PUBLIC_COGNITO_USER_POOL_ID: outputs?.auth?.user_pool_id,
};
const missing = Object.entries(backend).filter(([, v]) => !v).map(([k]) => k);
if (missing.length) {
  console.error(`amplify_outputs.json is missing values for: ${missing.join(", ")}`);
  process.exit(1);
}
if (!/^https:\/\/[^\s]+$/.test(backend.NEXT_PUBLIC_API_BASE_URL)) {
  console.error("custom.consoleApiUrl is not an https URL");
  process.exit(1);
}

const env = {
  ALLOWED_ORIGINS: "https://pqr-mpc-audit.amplify.app,https://preview-n7mz--pqr-mpc-audit.amplify.app",
  BEDROCK_MODEL_ID: "amazon.nova-lite-v1:0",
  NEXT_PUBLIC_API_BASE_URL: backend.NEXT_PUBLIC_API_BASE_URL,
  NEXT_PUBLIC_AUTH_MODE: "cognito",
  NEXT_PUBLIC_COGNITO_CLIENT_ID: backend.NEXT_PUBLIC_COGNITO_CLIENT_ID,
  NEXT_PUBLIC_COGNITO_USER_POOL_ID: backend.NEXT_PUBLIC_COGNITO_USER_POOL_ID,
  SANDBOX_ENABLED: process.env.SANDBOX_ENABLED ?? "false",
  SES_FROM_EMAIL: process.env.SES_FROM_EMAIL ?? "ni_c_o1997@hotmail.com",
};
writeFileSync(".env.amplify", Object.entries(env).map(([k, v]) => `${k}=${v}`).join("\n") + "\n", { mode: 0o600 });
console.log(`Wrote .env.amplify from ${src}`);
