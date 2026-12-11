// Reads the backend outputs written by `ampx pipeline-deploy` (amplify_outputs.json, kept in the
// runner workspace only), writes the real values into the Amplify Gen 3 environment variables,
// and starts a frontend deployment so `next build` bakes them in.
//
// Values are validated with the same rules the build uses (config/public-env.ts). Only key names
// are logged. Run with: npx tsx scripts/ci/sync-hosting.ts <path/to/amplify_outputs.json>
import { appendFileSync, readFileSync } from "node:fs";
import {
  AmplifyGen3Client, CreateDeploymentCommand, GetDeploymentCommand, ListEnvironmentsCommand, ListEnvironmentVariablesCommand,
  PutEnvironmentVariablesCommand,
  type EnvironmentVariableOutput,
} from "@aws-sdk/client-amplifygen3";
import { publicEnvProblems } from "../../config/public-env";

const env = process.env;
const fail = (msg: string): never => {
  console.error(`::error::${msg}`);
  process.exit(1);
};

const outputsPath = process.argv[2] ?? "amplify_outputs.json";
let outputs: { custom?: { consoleApiUrl?: string }; auth?: { user_pool_id?: string; user_pool_client_id?: string } };
try {
  outputs = JSON.parse(readFileSync(outputsPath, "utf8"));
} catch (e) {
  fail(`Could not read ${outputsPath}: ${(e as Error).message}. Did ampx pipeline-deploy succeed?`);
  throw e;
}

const vars: Record<string, string> = {
  NEXT_PUBLIC_API_BASE_URL: (outputs.custom?.consoleApiUrl ?? "").replace(/\/+$/, ""),
  NEXT_PUBLIC_AUTH_MODE: "cognito",
  NEXT_PUBLIC_COGNITO_USER_POOL_ID: outputs.auth?.user_pool_id ?? "",
  NEXT_PUBLIC_COGNITO_CLIENT_ID: outputs.auth?.user_pool_client_id ?? "",
  SANDBOX_ENABLED: env.SANDBOX_ENABLED || "false",
  ALLOWED_ORIGINS: env.ALLOWED_ORIGINS ?? "",
  BEDROCK_MODEL_ID: env.BEDROCK_MODEL_ID ?? "",
  SES_FROM_EMAIL: env.SES_FROM_EMAIL ?? "",
};
const optionalEmpty = new Set(["SES_FROM_EMAIL"]);
// Amplify Hosting rejects empty values (ValidationException: length >= 1): optional ones are left out.
for (const k of optionalEmpty) if (!vars[k]) delete vars[k];
const empty = Object.entries(vars).filter(([k, v]) => !v && !optionalEmpty.has(k)).map(([k]) => k);
if (empty.length) fail(`Empty values for ${empty.join(", ")} (check amplify_outputs.json and the workflow env).`);
const problems = publicEnvProblems(vars, true);
if (problems.length) fail(`Backend outputs are not usable by the frontend:\n  - ${problems.join("\n  - ")}`);

const appName = env.GEN3_APP_NAME || "pqr-mpc-audit";
// "all" (default): every environment of the app, so preview builds get real values too
// instead of failing the placeholder check. Only GEN3_DEPLOY_ENVIRONMENT is redeployed.
const environmentsSetting = (env.GEN3_ENVIRONMENTS || "all").trim();
const deployEnvironment = env.GEN3_DEPLOY_ENVIRONMENT || "production";
const gitRef = env.GIT_REF || "main";
const mode = env.FRONTEND_DEPLOY || "on-change"; // on-change | always | never
const client = new AmplifyGen3Client({ region: env.AWS_REGION ?? "us-east-1" });

async function current(environmentName: string): Promise<Map<string, EnvironmentVariableOutput>> {
  const out = new Map<string, EnvironmentVariableOutput>();
  let NextToken: string | undefined;
  do {
    const r = await client.send(new ListEnvironmentVariablesCommand({ AppName: appName, EnvironmentName: environmentName, NextToken }));
    for (const v of r.EnvironmentVariables ?? []) if (v.Key) out.set(v.Key, v);
    NextToken = r.NextToken;
  } while (NextToken);
  return out;
}

async function environmentNames(): Promise<string[]> {
  if (environmentsSetting !== "all") return environmentsSetting.split(",").map((s) => s.trim()).filter(Boolean);
  try {
    const names: string[] = [];
    let NextToken: string | undefined;
    do {
      const r = await client.send(new ListEnvironmentsCommand({ AppName: appName, NextToken }));
      for (const e of r.Environments ?? []) if (e.EnvironmentName) names.push(e.EnvironmentName);
      NextToken = r.NextToken;
    } while (NextToken);
    return names.length ? names : [deployEnvironment];
  } catch (e) {
    console.log(`::warning::Could not list environments of ${appName} (${(e as Error).name}); syncing only ${deployEnvironment}. ` +
      "Grant amplifygen3:ListEnvironments to the deploy role so preview environments get the values too.");
    return [deployEnvironment];
  }
}

async function main() {
  let deployNeeded = false;
  const environments = await environmentNames();
  console.log(`Syncing environment variables for: ${environments.join(", ")}`);
  for (const environmentName of environments) {
    const existing = await current(environmentName);
    const changed = Object.entries(vars).filter(([k, v]) => existing.get(k)?.Value !== v || existing.get(k)?.Type !== "PLAINTEXT");
    if (changed.length === 0) {
      console.log(`[${environmentName}] environment variables already up to date.`);
      continue;
    }
    await client.send(new PutEnvironmentVariablesCommand({
      AppName: appName,
      EnvironmentName: environmentName,
      EnvironmentVariables: changed.map(([Key, Value]) => ({
        Key, Value, Type: "PLAINTEXT", Scope: "ALL", Comment: "Managed by .github/workflows/deploy-prod.yml",
      })),
    }));
    console.log(`[${environmentName}] updated: ${changed.map(([k]) => k).join(", ")}`);
    if (environmentName === deployEnvironment) deployNeeded = true;
  }

  if (env.GITHUB_OUTPUT) appendFileSync(env.GITHUB_OUTPUT, `hosting_changed=${deployNeeded}\n`);

  if (mode === "never" || (mode === "on-change" && !deployNeeded)) {
    console.log(`Frontend deployment not started (mode=${mode}, values changed=${deployNeeded}); the push-triggered Amplify build uses these values.`);
    return;
  }

  const created = await client.send(new CreateDeploymentCommand({
    AppName: appName,
    EnvironmentName: deployEnvironment,
    SourceConfig: { GitSource: { GitRef: gitRef } },
    Description: `deploy-prod.yml ${(env.GITHUB_SHA ?? "").slice(0, 7)} (backend outputs synced)`.trim(),
  }));
  const id = created.DeploymentId!;
  console.log(`Started ${appName}/${deployEnvironment} deployment ${id} from ${gitRef}.`);

  const deadline = Date.now() + Number(env.DEPLOY_TIMEOUT_MINUTES || 40) * 60_000;
  let last = "";
  for (;;) {
    const d = await client.send(new GetDeploymentCommand({ AppName: appName, EnvironmentName: deployEnvironment, DeploymentId: id }));
    if (d.Status !== last) console.log(`deployment ${id}: ${(last = d.Status ?? "")}`);
    if (d.Status === "SUCCEEDED") {
      console.log(d.DomainName ? `Live at ${/^https?:\/\//.test(d.DomainName) ? d.DomainName : `https://${d.DomainName}`}` : "Deployment succeeded.");
      break;
    }
    if (d.Status === "FAILED" || d.Status === "CANCELLED" || d.Status === "EXPIRED") {
      fail(`Frontend deployment ${id} ${d.Status}: ${d.StatusReason ?? "see the Amplify console for the build log"}`);
    }
    if (Date.now() > deadline) fail(`Timed out waiting for deployment ${id} (last status ${d.Status}).`);
    await new Promise((r) => setTimeout(r, 15_000));
  }
}

main().catch((e) => fail(`${e.name ?? "Error"}: ${e.message ?? e}`));
