import type { NextConfig } from "next";
import { PHASE_PRODUCTION_BUILD } from "next/constants";
import { assertPublicEnv } from "./config/public-env";

// Fail the build (locally and on Amplify Hosting Gen 2/Gen 3) instead of bundling a broken API
// address or Cognito config. See config/public-env.ts for the rules. `next typegen` (used by
// `npm run typecheck`) and `next dev` load this file too but ship nothing, so they are not checked.

const nextConfig: NextConfig = {
  /* config options here */
  cacheComponents: true,
  partialPrefetching: true,
  turbopack: {
    rules: {
      "*.css": {
        loaders: ["@tailwindcss/turbopack"],
        as: "*.css",
      },
    },
  },
};

export default function config(phase: string): NextConfig {
  if (phase === PHASE_PRODUCTION_BUILD && !process.argv.includes("typegen")) assertPublicEnv(process.env);
  return nextConfig;
}
