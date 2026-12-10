import type { NextConfig } from "next";

// On Amplify Hosting (AWS_APP_ID is set during its builds), refuse to ship a site whose API address
// is missing, relative or a placeholder: every call would hit the site itself and fail with a 404.
if (process.env.AWS_APP_ID) {
  const base = process.env.NEXT_PUBLIC_API_BASE_URL ?? "";
  if (!/^https:\/\/[^\s/]+\.[^\s]+$/.test(base) || base.includes("REPLACE_WITH")) {
    throw new Error(
      `NEXT_PUBLIC_API_BASE_URL must be the backend's https consoleApiUrl (got "${base || "<unset>"}"). ` +
        "Run `npm run env:amplify` after deploying the backend and upload the result.",
    );
  }
}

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
