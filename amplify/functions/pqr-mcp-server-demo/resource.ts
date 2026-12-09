import { defineGoFunction } from "../go-function";

/** Reference Real Estate / HOA MCP server (JSON-RPC 2.0 over HTTPS Function URL). */
export const pqrMcpServerDemo = defineGoFunction({ cmd: "pqr-mcp-server-demo", timeoutSeconds: 10, memoryMB: 128 });
