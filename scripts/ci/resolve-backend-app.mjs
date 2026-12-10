// Resolves the classic Amplify app that anchors the backend stack for `ampx pipeline-deploy`.
//
// Why: pipeline-deploy adds a "branch linker" custom resource that calls the classic Amplify
// API (amplify:GetBranch / UpdateBranch) for --app-id and --branch. The website runs on Amplify
// Gen 3 (a separate service with app *names*, no classic app id), so the backend needs its own
// classic app. It has no repository and no builds; it only names and links the backend stack.
//
// Uses AMPLIFY_APP_ID if set; otherwise finds (or creates) a classic app named
// BACKEND_APP_NAME, and makes sure branch BACKEND_BRANCH exists. Writes app_id to GITHUB_OUTPUT.
import { appendFileSync } from "node:fs";
import {
  AmplifyClient, CreateAppCommand, CreateBranchCommand, GetAppCommand, GetBranchCommand, ListAppsCommand, NotFoundException,
} from "@aws-sdk/client-amplify";

const region = process.env.AWS_REGION ?? "us-east-1";
const branch = process.env.BACKEND_BRANCH || "main";
const name = process.env.BACKEND_APP_NAME || "pqr-mpc-audit-backend";
const amplify = new AmplifyClient({ region });

async function findByName() {
  let nextToken;
  do {
    const r = await amplify.send(new ListAppsCommand({ maxResults: 100, nextToken }));
    const hit = (r.apps ?? []).find((a) => a.name === name);
    if (hit) return hit.appId;
    nextToken = r.nextToken;
  } while (nextToken);
  return undefined;
}

let appId = process.env.AMPLIFY_APP_ID?.trim();
if (appId) {
  try {
    await amplify.send(new GetAppCommand({ appId }));
  } catch (e) {
    console.error(
      `AMPLIFY_APP_ID="${appId}" is not a classic Amplify app in ${region} (${e.name}). ` +
        "It must be a classic app id such as d1a2b3c4d5e6f7, not the Gen 3 app name. " +
        "Delete the AMPLIFY_APP_ID variable to let this workflow create and reuse its own backend app.",
    );
    process.exit(1);
  }
} else {
  appId = await findByName();
  if (!appId) {
    const r = await amplify.send(new CreateAppCommand({
      name, platform: "WEB", description: "Backend anchor for pqr-mpc-audit (ampx pipeline-deploy). No hosting.",
    }));
    appId = r.app.appId;
    console.log(`Created classic Amplify app "${name}" (${appId}) to anchor the backend stack.`);
  }
}

try {
  await amplify.send(new GetBranchCommand({ appId, branchName: branch }));
} catch (e) {
  if (!(e instanceof NotFoundException) && e.name !== "NotFoundException") throw e;
  await amplify.send(new CreateBranchCommand({ appId, branchName: branch, stage: "PRODUCTION", enableAutoBuild: false }));
  console.log(`Created branch "${branch}" on ${appId}.`);
}

console.log(`Backend app: ${appId} (branch ${branch}). Set repository variable AMPLIFY_APP_ID=${appId} to pin it.`);
if (process.env.GITHUB_OUTPUT) appendFileSync(process.env.GITHUB_OUTPUT, `app_id=${appId}\n`);
