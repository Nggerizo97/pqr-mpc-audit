import { defineGoFunction } from "../go-function";

/**
 * Tenant console API (Go, Function URL): company sign-up, Cognito-authenticated
 * RBAC console, team management, audit log, approvals and the Test Console proxy.
 * Source: backend-go/cmd/lambda/console-api
 */
export const consoleApi = defineGoFunction({ cmd: "console-api", timeoutSeconds: 20, memoryMB: 512, resourceGroupName: "data" });
