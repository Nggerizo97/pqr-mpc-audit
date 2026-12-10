import type { NextConfig } from "next";
import { assertPublicEnv } from "./config/public-env";

// Fail the build (locally and on Amplify Hosting Gen 2/Gen 3) instead of bundling a broken API
// address or Cognito config. See config/public-env.ts for the rules.
assertPublicEnv(process.env);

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

export default nextConfig;
