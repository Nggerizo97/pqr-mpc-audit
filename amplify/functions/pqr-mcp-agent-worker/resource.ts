import { defineGoFunction } from "../go-function";

/** Async worker: Bedrock (+Guardrail) classification, concurrent MCP calls, SLA, draft. */
export const pqrMcpAgentWorker = defineGoFunction({ cmd: "pqr-mcp-agent-worker", timeoutSeconds: 90, memoryMB: 512, resourceGroupName: "data" });
