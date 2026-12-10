// Build-time check of the NEXT_PUBLIC_* values that get baked into the browser bundle.
// Imported by next.config.ts, so a broken value fails `next build` instead of shipping a
// site whose API calls resolve to relative paths and 404 (as REPLACE_WITH_... did).
// These values are public identifiers, never secrets: nothing here reads or prints a secret.

type Env = Record<string, string | undefined>;

const PLACEHOLDER = /^(REPLACE_WITH|<|TODO|CHANGE_ME)/i;
const LOCAL_HOST = /^(localhost|127\.\d+\.\d+\.\d+|0\.0\.0\.0|\[::1\])$/i;
const USER_POOL_ID = /^[a-z]{2}(-gov)?-[a-z]+-\d_[A-Za-z0-9]+$/;
const CLIENT_ID = /^[a-z0-9]{20,128}$/;

/** True when the build runs on a hosting/CI service (Amplify Hosting Gen 2 or Gen 3, CodeBuild, CI) or targets AWS. */
export function isHostedBuild(env: Env): boolean {
  return Boolean(
    env.AWS_APP_ID || env.AWS_BRANCH || env.AWS_EXECUTION_ENV || env.CODEBUILD_BUILD_ID || env.CI ||
      Object.keys(env).some((k) => k.startsWith("AMPLIFY_")) ||
      env.NEXT_PUBLIC_AUTH_MODE === "cognito",
  );
}

/** Returns human-readable problems; empty when the public config is usable. */
export function publicEnvProblems(env: Env, hosted = isHostedBuild(env)): string[] {
  const problems: string[] = [];

  // Anywhere, local builds included: no placeholder may ever be bundled.
  for (const [k, v] of Object.entries(env)) {
    if (k.startsWith("NEXT_PUBLIC_") && v !== undefined && PLACEHOLDER.test(v.trim())) {
      problems.push(`${k} is still a placeholder ("${v}").`);
    }
  }

  const base = env.NEXT_PUBLIC_API_BASE_URL?.trim();
  if (base !== undefined && base !== "" && !PLACEHOLDER.test(base)) {
    let url: URL | undefined;
    try {
      url = new URL(base);
    } catch {
      problems.push(`NEXT_PUBLIC_API_BASE_URL must be an absolute URL starting with https:// (got "${base}"); a bare value becomes a relative path on the site and 404s.`);
    }
    if (url && url.protocol !== "https:" && url.protocol !== "http:") {
      problems.push(`NEXT_PUBLIC_API_BASE_URL must use https:// (got "${base}").`);
    }
    if (url && hosted) {
      if (url.protocol !== "https:") problems.push(`NEXT_PUBLIC_API_BASE_URL must use https:// in a hosted build (got "${base}").`);
      if (LOCAL_HOST.test(url.hostname)) problems.push(`NEXT_PUBLIC_API_BASE_URL points to ${url.hostname} in a hosted build; use the backend's consoleApiUrl.`);
    }
  }

  if (!hosted) return problems;

  if (!base) problems.push("NEXT_PUBLIC_API_BASE_URL is not set; set it to the backend's consoleApiUrl (amplify_outputs.json custom.consoleApiUrl).");
  if (env.NEXT_PUBLIC_AUTH_MODE !== "cognito") {
    problems.push(`NEXT_PUBLIC_AUTH_MODE must be "cognito" in a hosted build (got "${env.NEXT_PUBLIC_AUTH_MODE ?? "<unset>"}").`);
  }
  const pool = env.NEXT_PUBLIC_COGNITO_USER_POOL_ID?.trim();
  if (!pool) problems.push("NEXT_PUBLIC_COGNITO_USER_POOL_ID is not set (amplify_outputs.json auth.user_pool_id).");
  else if (!PLACEHOLDER.test(pool) && !USER_POOL_ID.test(pool)) problems.push(`NEXT_PUBLIC_COGNITO_USER_POOL_ID does not look like a user pool id such as us-east-1_AbC123 (got "${pool}").`);
  const client = env.NEXT_PUBLIC_COGNITO_CLIENT_ID?.trim();
  if (!client) problems.push("NEXT_PUBLIC_COGNITO_CLIENT_ID is not set (amplify_outputs.json auth.user_pool_client_id).");
  else if (!PLACEHOLDER.test(client) && !CLIENT_ID.test(client)) problems.push(`NEXT_PUBLIC_COGNITO_CLIENT_ID does not look like an app client id (got "${client}").`);
  return problems;
}

export function assertPublicEnv(env: Env): void {
  const problems = publicEnvProblems(env);
  if (problems.length === 0) return;
  throw new Error(
    "Refusing to build: the public frontend config is broken.\n  - " + problems.join("\n  - ") +
      "\nDeploy the backend, run `npm run env:amplify`, upload .env.amplify in Amplify Hosting (Environment variables > Upload .env), then redeploy.",
  );
}
