import { defineFunction } from "@aws-amplify/backend";

/** Authenticated tenant actions that must not be plain model writes (key minting, validated settings, draft edits). */
export const consoleApi = defineFunction({ name: "console-api", entry: "./handler.ts", timeoutSeconds: 10, resourceGroupName: "data" });
