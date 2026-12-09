import { defineBackend, secret } from "@aws-amplify/backend";
import { CfnOutput, Duration, Stack } from "aws-cdk-lib";
import { CfnGuardrail, CfnGuardrailVersion } from "aws-cdk-lib/aws-bedrock";
import { Effect, PolicyStatement } from "aws-cdk-lib/aws-iam";
import { FunctionUrlAuthType, HttpMethod, type IFunction, type Function as LambdaFunction } from "aws-cdk-lib/aws-lambda";
import { auth } from "./auth/resource";
import { data } from "./data/resource";
import { storage } from "./storage/resource";
import { postConfirmation } from "./auth/post-confirmation/resource";
import { pqrIngestWebhook } from "./functions/pqr-ingest-webhook/resource";
import { pqrMcpAgentWorker } from "./functions/pqr-mcp-agent-worker/resource";
import { pqrMcpServerDemo } from "./functions/pqr-mcp-server-demo/resource";
import { pqrCloseNotifier } from "./functions/pqr-close-notifier/resource";
import { billingWebhookSim } from "./functions/billing-webhook-sim/resource";
import { consoleApi } from "./functions/console-api/resource";

const backend = defineBackend({
  auth, data, storage, postConfirmation, consoleApi,
  pqrIngestWebhook, pqrMcpAgentWorker, pqrMcpServerDemo, pqrCloseNotifier, billingWebhookSim,
});

const BEDROCK_MODEL_ID = process.env.BEDROCK_MODEL_ID ?? "amazon.nova-lite-v1:0";
const ALLOWED_ORIGINS = process.env.ALLOWED_ORIGINS ?? "http://localhost:3000";
const SES_FROM_EMAIL = process.env.SES_FROM_EMAIL ?? ""; // empty => emails are logged (sandbox fallback)

const fn = (f: { resources: { lambda: IFunction } }) => f.resources.lambda as LambdaFunction;
const ingest = fn(backend.pqrIngestWebhook);
const worker = fn(backend.pqrMcpAgentWorker);
const mcpDemo = fn(backend.pqrMcpServerDemo);
const closer = fn(backend.pqrCloseNotifier);
const billing = fn(backend.billingWebhookSim);
// ---- DynamoDB tables (Amplify Data) -> Go Lambdas, least privilege ----------
const tables = backend.data.resources.tables;
const tableEnv: Record<keyof typeof tables, string> = {
  Tenant: "TENANT_TABLE", ApiKey: "APIKEY_TABLE", DepartmentArea: "AREA_TABLE",
  PqrCase: "PQRCASE_TABLE", McpTraceLog: "MCPTRACE_TABLE", BillingLedger: "LEDGER_TABLE",
};
const tableArn = (model: keyof typeof tables) => tables[model].tableArn;
const indexArn = (model: keyof typeof tables, index: string) => `${tableArn(model)}/index/${index}`;
const addDynamoPolicy = (fn: LambdaFunction, actions: string[], resources: string[]) =>
  fn.addToRolePolicy(new PolicyStatement({ effect: Effect.ALLOW, actions, resources }));
const addTableEnv = (fn: LambdaFunction, ...models: (keyof typeof tables)[]) => {
  for (const model of models) {
    fn.addEnvironment(tableEnv[model], tables[model].tableName);
  }
  fn.addEnvironment("USE_LOCAL_MOCKS", "false");
};

addTableEnv(ingest, "Tenant", "ApiKey", "PqrCase", "BillingLedger");
addDynamoPolicy(ingest, ["dynamodb:GetItem", "dynamodb:UpdateItem"], [tableArn("Tenant")]);
addDynamoPolicy(ingest, ["dynamodb:Query"], [indexArn("ApiKey", "byKeyHash")]);
addDynamoPolicy(ingest, ["dynamodb:UpdateItem"], [tableArn("ApiKey")]);
addDynamoPolicy(ingest, ["dynamodb:PutItem"], [tableArn("PqrCase"), tableArn("BillingLedger")]);

addTableEnv(worker, "Tenant", "DepartmentArea", "PqrCase", "McpTraceLog");
addDynamoPolicy(worker, ["dynamodb:GetItem"], [tableArn("Tenant"), tableArn("PqrCase")]);
addDynamoPolicy(worker, ["dynamodb:Query"], [indexArn("DepartmentArea", "byTenant")]);
addDynamoPolicy(worker, ["dynamodb:PutItem"], [tableArn("PqrCase"), tableArn("McpTraceLog")]);

addTableEnv(closer, "Tenant", "DepartmentArea", "PqrCase", "McpTraceLog");
addDynamoPolicy(closer, ["dynamodb:GetItem"], [tableArn("Tenant"), tableArn("PqrCase")]);
addDynamoPolicy(closer, ["dynamodb:Query"], [
  indexArn("DepartmentArea", "byTenant"), indexArn("McpTraceLog", "byPqrCase"),
]);
addDynamoPolicy(closer, ["dynamodb:PutItem"], [tableArn("PqrCase")]);

addTableEnv(billing, "Tenant", "BillingLedger");
addDynamoPolicy(billing, ["dynamodb:GetItem", "dynamodb:UpdateItem"], [tableArn("Tenant")]);
addDynamoPolicy(billing, ["dynamodb:PutItem"], [tableArn("BillingLedger")]);

// ---- Storage ----------------------------------------------------------------
const bucket = backend.storage.resources.bucket;
for (const f of [ingest, closer]) {
  f.addEnvironment("STORAGE_BUCKET_NAME", bucket.bucketName);
  bucket.grantPut(f, "tenants/*");
}

// ---- Async dispatch ingest -> worker -----------------------------------------
worker.grantInvoke(ingest);
ingest.addEnvironment("WORKER_FUNCTION_NAME", worker.functionName);
ingest.addEnvironment("ALLOWED_ORIGINS", ALLOWED_ORIGINS);

// ---- Bedrock + Guardrails (Prompt Attack = HIGH) -----------------------------
const aiStack = Stack.of(worker);
const guardrail = new CfnGuardrail(aiStack, "PqrPromptGuardrail", {
  name: `pqr-prompt-guardrail-${aiStack.stackName}`.slice(0, 50),
  blockedInputMessaging: "Contenido bloqueado por política de seguridad.",
  blockedOutputsMessaging: "Respuesta bloqueada por política de seguridad.",
  contentPolicyConfig: {
    filtersConfig: [
      { type: "PROMPT_ATTACK", inputStrength: "HIGH", outputStrength: "NONE" },
      { type: "MISCONDUCT", inputStrength: "MEDIUM", outputStrength: "MEDIUM" },
    ],
  },
  sensitiveInformationPolicyConfig: {
    piiEntitiesConfig: [{ type: "CREDIT_DEBIT_CARD_NUMBER", action: "ANONYMIZE" }, { type: "PASSWORD", action: "BLOCK" }],
  },
});
const guardrailVersion = new CfnGuardrailVersion(aiStack, "PqrPromptGuardrailVersion", { guardrailIdentifier: guardrail.attrGuardrailId });
worker.addEnvironment("BEDROCK_MODEL_ID", BEDROCK_MODEL_ID);
worker.addEnvironment("BEDROCK_GUARDRAIL_ID", guardrail.attrGuardrailId);
worker.addEnvironment("BEDROCK_GUARDRAIL_VERSION", guardrailVersion.attrVersion);
worker.addToRolePolicy(new PolicyStatement({
  effect: Effect.ALLOW,
  actions: ["bedrock:InvokeModel"],
  resources: [`arn:${aiStack.partition}:bedrock:${aiStack.region}::foundation-model/${BEDROCK_MODEL_ID}`],
}));
worker.addToRolePolicy(new PolicyStatement({
  effect: Effect.ALLOW, actions: ["bedrock:ApplyGuardrail"], resources: [guardrail.attrGuardrailArn],
}));

// ---- MCP reference server (Function URL) --------------------------------------
const mcpUrl = mcpDemo.addFunctionUrl({ authType: FunctionUrlAuthType.NONE });
mcpDemo.addEnvironment("MCP_DEMO_LATENCY", "40ms");
backend.pqrMcpServerDemo.addEnvironment("MCP_SHARED_TOKEN", secret("MCP_SHARED_TOKEN"));
backend.pqrMcpAgentWorker.addEnvironment("MCP_SHARED_TOKEN", secret("MCP_SHARED_TOKEN"));
worker.addEnvironment("MCP_DEMO_URL", mcpUrl.url);

// ---- Public webhook endpoints (Function URLs) ---------------------------------
const ingestUrl = ingest.addFunctionUrl({
  authType: FunctionUrlAuthType.NONE, // authenticated by X-API-Key (SHA-256 lookup) in Go
  cors: {
    allowedOrigins: ALLOWED_ORIGINS.split(","),
    allowedMethods: [HttpMethod.POST],
    allowedHeaders: ["content-type", "x-api-key"],
    maxAge: Duration.minutes(10),
  },
});
const billingUrl = billing.addFunctionUrl({ authType: FunctionUrlAuthType.NONE }); // HMAC-signed gateway events
backend.billingWebhookSim.addEnvironment("BILLING_WEBHOOK_SECRET", secret("BILLING_WEBHOOK_SECRET"));

// ---- SES ------------------------------------------------------------------------
closer.addEnvironment("SES_FROM_EMAIL", SES_FROM_EMAIL);
closer.addEnvironment("MAIL_MODE", SES_FROM_EMAIL ? "ses" : "outbox");
if (SES_FROM_EMAIL) {
  closer.addToRolePolicy(new PolicyStatement({
    effect: Effect.ALLOW,
    actions: ["ses:SendEmail", "ses:SendRawEmail"],
    resources: [`arn:${Stack.of(closer).partition}:ses:${Stack.of(closer).region}:${Stack.of(closer).account}:identity/${SES_FROM_EMAIL}`],
  }));
}

// Concurrency caps (denial-of-wallet guard on top of the credit system).
for (const [f, n] of [[ingest, 20], [worker, 10]] as const) {
  (f.node.defaultChild as { reservedConcurrentExecutions?: number }).reservedConcurrentExecutions = n;
}

backend.addOutput({
  custom: { ingestUrl: ingestUrl.url, mcpDemoUrl: mcpUrl.url, billingWebhookUrl: billingUrl.url, bedrockModelId: BEDROCK_MODEL_ID },
});
new CfnOutput(aiStack, "PqrGuardrailId", { value: guardrail.attrGuardrailId });
