import { defineBackend, secret } from "@aws-amplify/backend";
import { CfnOutput, Duration, RemovalPolicy, Stack } from "aws-cdk-lib";
import { CfnGuardrail, CfnGuardrailVersion } from "aws-cdk-lib/aws-bedrock";
import type { CfnUserPool, CfnUserPoolClient } from "aws-cdk-lib/aws-cognito";
import { Effect, PolicyStatement } from "aws-cdk-lib/aws-iam";
import { Key } from "aws-cdk-lib/aws-kms";
import { FunctionUrlAuthType, HttpMethod, type IFunction, type Function as LambdaFunction } from "aws-cdk-lib/aws-lambda";
import { auth } from "./auth/resource";
import { data } from "./data/resource";
import { storage } from "./storage/resource";
import { pqrIngestWebhook } from "./functions/pqr-ingest-webhook/resource";
import { pqrMcpAgentWorker } from "./functions/pqr-mcp-agent-worker/resource";
import { pqrMcpServerDemo } from "./functions/pqr-mcp-server-demo/resource";
import { pqrCloseNotifier } from "./functions/pqr-close-notifier/resource";
import { billingWebhookSim } from "./functions/billing-webhook-sim/resource";
import { consoleApi } from "./functions/console-api/resource";
import { pqrDocExtractor } from "./functions/pqr-doc-extractor/resource";
import { pqrSlaAlerter } from "./functions/pqr-sla-alerter/resource";
import { Match, Rule, Schedule } from "aws-cdk-lib/aws-events";
import { LambdaFunction as LambdaTarget } from "aws-cdk-lib/aws-events-targets";
import { AnyPrincipal } from "aws-cdk-lib/aws-iam";
import { LogRetention, RetentionDays } from "aws-cdk-lib/aws-logs";
import { CfnConfigurationSet, CfnConfigurationSetEventDestination } from "aws-cdk-lib/aws-ses";

const backend = defineBackend({
  auth, data, storage,
  pqrIngestWebhook, pqrMcpAgentWorker, pqrMcpServerDemo, pqrCloseNotifier, billingWebhookSim, consoleApi, pqrDocExtractor, pqrSlaAlerter,
});

const BEDROCK_MODEL_ID = process.env.BEDROCK_MODEL_ID ?? "amazon.nova-lite-v1:0";
const ALLOWED_ORIGINS = process.env.ALLOWED_ORIGINS ?? "http://localhost:3000";
const SES_FROM_EMAIL = process.env.SES_FROM_EMAIL ?? ""; // empty => emails are logged (masked) instead of sent
// The console web app: the public lookup page (/consulta) and the petitioner's email follow-up links
// point here. Defaults to the first https origin allowed for CORS.
const PUBLIC_SITE_URL = (process.env.PUBLIC_SITE_URL?.trim()
  || ALLOWED_ORIGINS.split(",").map((o) => o.trim()).find((o) => o.startsWith("https://"))
  || ALLOWED_ORIGINS.split(",")[0].trim()).replace(/\/+$/, "");

// Data retention (Ley 1581 de 2012, data minimization): terminal cases expire from DynamoDB this many
// days after closing (TTL on expiresAt); 0 keeps them. Raw attachments and Lambda logs keep 30 days.
const CASE_RETENTION_DAYS = process.env.CASE_RETENTION_DAYS?.trim() || "180";
if (!/^\d{1,4}$/.test(CASE_RETENTION_DAYS)) throw new Error(`CASE_RETENTION_DAYS must be a whole number of days, got "${CASE_RETENTION_DAYS}"`);

const fn = (f: { resources: { lambda: IFunction } }) => f.resources.lambda as LambdaFunction;
const ingest = fn(backend.pqrIngestWebhook);
const worker = fn(backend.pqrMcpAgentWorker);
const mcpDemo = fn(backend.pqrMcpServerDemo);
const closer = fn(backend.pqrCloseNotifier);
const billing = fn(backend.billingWebhookSim);
const consoleFn = fn(backend.consoleApi);
const extractor = fn(backend.pqrDocExtractor);
const alerter = fn(backend.pqrSlaAlerter);
const goFns = [ingest, worker, closer, billing, consoleFn, alerter];
const stack = Stack.of(consoleFn);

// ---- Secrets (SSM; resolved at runtime by internal/bootstrap/secrets.go) ------
// npx ampx sandbox secret set API_KEY_HMAC_PEPPER | BILLING_WEBHOOK_SECRET | MCP_SHARED_TOKEN | SANDBOX_PASSWORD
for (const f of [backend.pqrIngestWebhook, backend.consoleApi]) f.addEnvironment("API_KEY_HMAC_PEPPER", secret("API_KEY_HMAC_PEPPER"));
for (const f of [backend.pqrMcpAgentWorker, backend.pqrCloseNotifier, backend.billingWebhookSim, backend.pqrSlaAlerter]) {
  f.addEnvironment("API_KEY_HMAC_PEPPER", secret("API_KEY_HMAC_PEPPER")); // required by bootstrap; unused for hashing here
}
backend.billingWebhookSim.addEnvironment("BILLING_WEBHOOK_SECRET", secret("BILLING_WEBHOOK_SECRET"));
backend.consoleApi.addEnvironment("BILLING_WEBHOOK_SECRET", secret("BILLING_WEBHOOK_SECRET"));
backend.consoleApi.addEnvironment("SANDBOX_PASSWORD", secret("SANDBOX_PASSWORD"));
backend.pqrMcpServerDemo.addEnvironment("MCP_SHARED_TOKEN", secret("MCP_SHARED_TOKEN"));
backend.pqrMcpAgentWorker.addEnvironment("MCP_SHARED_TOKEN", secret("MCP_SHARED_TOKEN"));
// pqr-doc-extractor → pqr-ingest-webhook internal calls are HMAC-signed with this secret.
backend.pqrIngestWebhook.addEnvironment("INTERNAL_SERVICE_SECRET", secret("INTERNAL_SERVICE_SECRET"));
backend.pqrDocExtractor.addEnvironment("INTERNAL_SERVICE_SECRET", secret("INTERNAL_SERVICE_SECRET"));
// Signs the petitioner's follow-up links (HMAC-SHA256 over case id + radicado). console-api verifies them;
// pqr-close-notifier puts them in the response email. CI generates it once if it does not exist.
backend.consoleApi.addEnvironment("FEEDBACK_TOKEN_SECRET", secret("FEEDBACK_TOKEN_SECRET"));
backend.pqrCloseNotifier.addEnvironment("FEEDBACK_TOKEN_SECRET", secret("FEEDBACK_TOKEN_SECRET"));

// ---- KMS envelope encryption ------------------------------------------------------
// Writers get kms:GenerateDataKey only, scoped to the exact pqr:aad field contexts they seal.
// kms:Decrypt on the PII key is granted to pqr-close-notifier alone (including synchronous
// break-glass contact reveals invoked by console-api, excluding user.* login fields);
// kms:Decrypt on the config key is granted to the worker alone. No SNS/Pinpoint SMS grants exist.
const piiKey = new Key(stack, "PqrPiiKey", { enableKeyRotation: true, description: "PQR remitter/specialist/user PII", removalPolicy: RemovalPolicy.RETAIN });
const configKey = new Key(stack, "PqrConfigKey", { enableKeyRotation: true, description: "Tenant integration settings (MCP URL)", removalPolicy: RemovalPolicy.RETAIN });
for (const f of goFns) {
  f.addEnvironment("PII_KMS_KEY_ID", piiKey.keyArn);
  f.addEnvironment("CONFIG_KMS_KEY_ID", configKey.keyArn);
}
const generate = (k: Key, f: LambdaFunction, aadPatterns: string[]) =>
  f.addToRolePolicy(new PolicyStatement({
    effect: Effect.ALLOW,
    actions: ["kms:GenerateDataKey"],
    resources: [k.keyArn],
    conditions: { StringLike: { "kms:EncryptionContext:pqr:aad": aadPatterns } },
  }));
const decrypt = (k: Key, f: LambdaFunction, aadPatterns: string[]) =>
  f.addToRolePolicy(new PolicyStatement({
    effect: Effect.ALLOW,
    actions: ["kms:Decrypt"],
    resources: [k.keyArn],
    conditions: { StringLike: { "kms:EncryptionContext:pqr:aad": aadPatterns } },
  }));
const remitterAads = ["*|pqr.remitterName", "*|pqr.remitterEmail", "*|pqr.remitterPhone"];
generate(piiKey, ingest, remitterAads); // webhook + doc-extractor remitter PII
generate(piiKey, consoleFn, [...remitterAads, "*|user.email", "*|user.fullName", "*|area.specialistEmail"]);
generate(configKey, consoleFn, ["*|tenant.mcpEndpointUrl"]);
decrypt(piiKey, closer, [...remitterAads, "*|area.specialistEmail"]); // the ONLY reader of PII
decrypt(configKey, worker, ["*|tenant.mcpEndpointUrl"]);              // the ONLY reader of the MCP URL

// ---- DynamoDB: exact actions per function and table ----------------------------------
const tables = backend.data.resources.tables;
type Model = "Tenant" | "ApiKey" | "DepartmentArea" | "PqrCase" | "McpTraceLog" | "BillingLedger" | "UserAccount" | "SecurityAuditLog";
const tableEnv: Record<Model, string> = {
  Tenant: "TENANT_TABLE", ApiKey: "APIKEY_TABLE", DepartmentArea: "AREA_TABLE", PqrCase: "PQRCASE_TABLE",
  McpTraceLog: "MCPTRACE_TABLE", BillingLedger: "LEDGER_TABLE", UserAccount: "USER_TABLE", SecurityAuditLog: "AUDIT_TABLE",
};
const tableArn = (model: Model) => tables[model].tableArn;
const indexArn = (model: Model, index: string) => `${tableArn(model)}/index/${index}`;
const addDynamoPolicy = (f: LambdaFunction, actions: string[], resources: string[]) =>
  f.addToRolePolicy(new PolicyStatement({ effect: Effect.ALLOW, actions, resources }));
const addTableEnv = (f: LambdaFunction, ...models: Model[]) => {
  // bootstrap requires TENANT_TABLE in every function; the IAM grants below decide access.
  for (const model of new Set<Model>(["Tenant", ...models])) f.addEnvironment(tableEnv[model], tables[model].tableName);
  f.addEnvironment("USE_LOCAL_MOCKS", "false");
};

addTableEnv(ingest, "Tenant", "ApiKey", "PqrCase", "BillingLedger");
addDynamoPolicy(ingest, ["dynamodb:GetItem", "dynamodb:UpdateItem"], [tableArn("Tenant")]);
addDynamoPolicy(ingest, ["dynamodb:Query"], [indexArn("ApiKey", "byKeyHash")]);
addDynamoPolicy(ingest, ["dynamodb:UpdateItem"], [tableArn("ApiKey")]);
addDynamoPolicy(ingest, ["dynamodb:PutItem"], [tableArn("PqrCase"), tableArn("BillingLedger")]);
addDynamoPolicy(ingest, ["dynamodb:PutItem"], [tableArn("Tenant")]); // LOOKUP#<hash> marker of an anonymous PQR's PIN
addDynamoPolicy(ingest, ["dynamodb:Query"], [indexArn("PqrCase", "byTenant")]); // one case per document upload (idempotency)

addTableEnv(worker, "Tenant", "DepartmentArea", "PqrCase", "McpTraceLog", "BillingLedger");
addDynamoPolicy(worker, ["dynamodb:GetItem"], [tableArn("Tenant"), tableArn("PqrCase")]);
addDynamoPolicy(worker, ["dynamodb:Query"], [indexArn("DepartmentArea", "byTenant")]);
addDynamoPolicy(worker, ["dynamodb:PutItem"], [tableArn("PqrCase"), tableArn("McpTraceLog"), tableArn("BillingLedger")]); // ledger: CREDIT_RETAINED notes

addTableEnv(closer, "Tenant", "DepartmentArea", "PqrCase", "McpTraceLog", "SecurityAuditLog");
addDynamoPolicy(closer, ["dynamodb:GetItem"], [tableArn("Tenant"), tableArn("PqrCase")]);
addDynamoPolicy(closer, ["dynamodb:Query"], [indexArn("DepartmentArea", "byTenant"), indexArn("McpTraceLog", "byPqrCase")]);
addDynamoPolicy(closer, ["dynamodb:PutItem"], [tableArn("PqrCase")]);
addDynamoPolicy(closer, ["dynamodb:PutItem"], [tableArn("SecurityAuditLog")]); // EMAIL_BOUNCED / EMAIL_COMPLAINT entries from SES events
closer.addEnvironment("PUBLIC_SITE_URL", PUBLIC_SITE_URL);

addTableEnv(billing, "Tenant", "BillingLedger", "SecurityAuditLog");
addDynamoPolicy(billing, ["dynamodb:GetItem", "dynamodb:UpdateItem"], [tableArn("Tenant")]);
addDynamoPolicy(billing, ["dynamodb:PutItem"], [tableArn("BillingLedger"), tableArn("SecurityAuditLog")]);

// console-api: sign-up (transactional Tenant/UserAccount + uniqueness markers), RBAC console,
// team, keys, departments, Test Console ingest and the append-only audit log.
addTableEnv(consoleFn, "Tenant", "ApiKey", "DepartmentArea", "PqrCase", "McpTraceLog", "BillingLedger", "UserAccount", "SecurityAuditLog");
addDynamoPolicy(consoleFn, ["dynamodb:GetItem", "dynamodb:PutItem", "dynamodb:UpdateItem"], [tableArn("Tenant"), tableArn("UserAccount")]);
addDynamoPolicy(consoleFn, ["dynamodb:PutItem", "dynamodb:UpdateItem"], [tableArn("ApiKey")]);
addDynamoPolicy(consoleFn, ["dynamodb:PutItem", "dynamodb:DeleteItem"], [tableArn("DepartmentArea")]);
addDynamoPolicy(consoleFn, ["dynamodb:GetItem", "dynamodb:PutItem"], [tableArn("PqrCase")]);
addDynamoPolicy(consoleFn, ["dynamodb:PutItem"], [tableArn("BillingLedger"), tableArn("SecurityAuditLog")]);
// Account deletion (Habeas Data): batch-delete tenant records; ledger and audit entries are never deleted,
// only re-keyed to an irreversible pseudonym with identifiers stripped (UpdateItem, used solely by the purge).
addDynamoPolicy(consoleFn, ["dynamodb:DeleteItem", "dynamodb:BatchWriteItem"], [
  tableArn("Tenant"), tableArn("UserAccount"), tableArn("ApiKey"), tableArn("DepartmentArea"), tableArn("PqrCase"), tableArn("McpTraceLog"),
]);
addDynamoPolicy(consoleFn, ["dynamodb:UpdateItem"], [tableArn("BillingLedger"), tableArn("SecurityAuditLog")]);
addDynamoPolicy(consoleFn, ["dynamodb:Query"], [
  indexArn("UserAccount", "byTenant"), indexArn("ApiKey", "byTenant"), indexArn("ApiKey", "byKeyHash"), indexArn("DepartmentArea", "byTenant"),
  indexArn("PqrCase", "byTenant"), indexArn("PqrCase", "byTenantKpi"), indexArn("McpTraceLog", "byPqrCase"),
  indexArn("BillingLedger", "byTenant"), indexArn("SecurityAuditLog", "byTenant"),
]);
// KPI snapshots (KPI#<tenantId> in Tenant) use the GetItem/PutItem grants above; expiresAt TTL clears stale ones.

// pqr-sla-alerter: one projected Scan of open cases and a conditional UpdateItem per claimed threshold. It holds
// no KMS decrypt and no SES grant: the department email is sent by pqr-close-notifier (the only PII reader).
addTableEnv(alerter, "Tenant", "PqrCase");
addDynamoPolicy(alerter, ["dynamodb:Scan", "dynamodb:UpdateItem"], [tableArn("PqrCase")]);

// ---- Storage --------------------------------------------------------------------------
const bucket = backend.storage.resources.bucket;
for (const f of [ingest, closer, consoleFn]) {
  f.addEnvironment("STORAGE_BUCKET_NAME", bucket.bucketName);
}
// Least-privilege prefix isolation: attachment writers can only write tenants/*/pqr/*,
// and only pqr-close-notifier can write immutable audit archives under tenants/*/audit/*.
const pqrAttachmentObjects = `${bucket.bucketArn}/tenants/*/pqr/*`;
const auditArchiveObjects = `${bucket.bucketArn}/tenants/*/audit/*`;
for (const f of [ingest, consoleFn]) {
  f.addToRolePolicy(new PolicyStatement({
    effect: Effect.ALLOW, actions: ["s3:PutObject", "s3:PutObjectTagging"], resources: [pqrAttachmentObjects],
  }));
}
closer.addToRolePolicy(new PolicyStatement({
  effect: Effect.ALLOW, actions: ["s3:PutObject"], resources: [auditArchiveObjects],
}));

// ---- Document inbox (pqr-doc-extractor) ---------------------------------------------------
const inboxObjects = `${bucket.bucketArn}/tenants/*/inbox/*`;
const cfnBucket = backend.storage.resources.cfnResources.cfnBucket;
cfnBucket.publicAccessBlockConfiguration = { blockPublicAcls: true, blockPublicPolicy: true, ignorePublicAcls: true, restrictPublicBuckets: true };
cfnBucket.bucketEncryption = { serverSideEncryptionConfiguration: [{ serverSideEncryptionByDefault: { sseAlgorithm: "AES256" }, bucketKeyEnabled: true }] };
cfnBucket.notificationConfiguration = { eventBridgeConfiguration: { eventBridgeEnabled: true } };
cfnBucket.lifecycleConfiguration = {
  rules: [
    // Lifecycle prefixes cannot wildcard tenants/*/inbox/, so raw uploads are tagged pqr-inbox=1
    // (enforced by the bucket policy below) and expire one day after creation.
    { id: "expire-raw-inbox-uploads", status: "Enabled", expirationInDays: 1, tagFilters: [{ key: "pqr-inbox", value: "1" }] },
    { id: "abort-incomplete-multipart", status: "Enabled", abortIncompleteMultipartUpload: { daysAfterInitiation: 1 } },
    // Raw PQR attachments (uploaded PDFs, webhook files under tenants/*/pqr/) are tagged pqr-retention=raw-30d
    // by the Go writer (enforced by the bucket policy below) and deleted 30 days after creation. The case keeps
    // only its encrypted/masked fields in DynamoDB; audit reports (tenants/*/audit/) are not tagged.
    { id: "expire-raw-attachments-30d", status: "Enabled", expirationInDays: 30, tagFilters: [{ key: "pqr-retention", value: "raw-30d" }] },
    // If versioning is ever enabled, deleted/overwritten data must not linger as noncurrent versions.
    { id: "expire-noncurrent-versions", status: "Enabled", noncurrentVersionExpiration: { noncurrentDays: 1 } },
  ],
};
cfnBucket.corsConfiguration = {
  corsRules: [{
    allowedMethods: ["PUT"], allowedOrigins: ALLOWED_ORIGINS.split(","), maxAge: 600,
    allowedHeaders: ["content-type", "x-amz-server-side-encryption", "x-amz-tagging"],
  }],
};
bucket.addToResourcePolicy(new PolicyStatement({ // TLS only
  sid: "DenyInsecureTransport", effect: Effect.DENY, principals: [new AnyPrincipal()], actions: ["s3:*"],
  resources: [bucket.bucketArn, `${bucket.bucketArn}/*`], conditions: { Bool: { "aws:SecureTransport": "false" } },
}));
bucket.addToResourcePolicy(new PolicyStatement({ // TLS 1.2 or newer
  sid: "DenyTlsOlderThan12", effect: Effect.DENY, principals: [new AnyPrincipal()], actions: ["s3:*"],
  resources: [bucket.bucketArn, `${bucket.bucketArn}/*`], conditions: { NumericLessThan: { "s3:TlsVersion": "1.2" } },
}));
bucket.addToResourcePolicy(new PolicyStatement({ // raw attachments must be covered by the 30-day lifecycle rule
  sid: "DenyUntaggedAttachmentPuts", effect: Effect.DENY, principals: [new AnyPrincipal()], actions: ["s3:PutObject"],
  resources: [`${bucket.bucketArn}/tenants/*/pqr/*`], conditions: { StringNotEquals: { "s3:RequestObjectTag/pqr-retention": "raw-30d" } },
}));
bucket.addToResourcePolicy(new PolicyStatement({ // every PutObject must request SSE
  sid: "DenyUnencryptedPuts", effect: Effect.DENY, principals: [new AnyPrincipal()], actions: ["s3:PutObject"],
  resources: [`${bucket.bucketArn}/*`], conditions: { Null: { "s3:x-amz-server-side-encryption": "true" } },
}));
bucket.addToResourcePolicy(new PolicyStatement({ // inbox objects must be covered by the 1-day lifecycle rule
  sid: "DenyUntaggedInboxPuts", effect: Effect.DENY, principals: [new AnyPrincipal()], actions: ["s3:PutObject"],
  resources: [inboxObjects], conditions: { StringNotEquals: { "s3:RequestObjectTag/pqr-inbox": "1" } },
}));

// EventBridge rule in the function's own stack: it references the bucket name
// (data → storage, like the other functions) and the storage stack references
// nothing back, so there is no storage ↔ data cycle.
new Rule(Stack.of(extractor), "PqrInboxObjectCreated", {
  description: "S3 inbox uploads → pqr-doc-extractor",
  eventPattern: {
    source: ["aws.s3"], detailType: ["Object Created"],
    detail: { bucket: { name: [bucket.bucketName] }, object: { key: Match.wildcard("tenants/*/inbox/*.upload") } },
  },
  targets: [new LambdaTarget(extractor, { retryAttempts: 2, maxEventAge: Duration.hours(1) })],
});
extractor.addEnvironment("STORAGE_BUCKET_NAME", bucket.bucketName);
extractor.addEnvironment("INGEST_FUNCTION_NAME", ingest.functionName);
extractor.addEnvironment("OCR_MODEL_ID", "amazon.nova-lite-v1:0");
// Least privilege: inbox objects only; no DynamoDB, no KMS, no billing.
extractor.addToRolePolicy(new PolicyStatement({
  effect: Effect.ALLOW, resources: [inboxObjects],
  // GetObjectTagging (read-only) lets redelivered events be recognised as already handled.
  actions: ["s3:GetObject", "s3:GetObjectTagging", "s3:PutObjectTagging", "s3:DeleteObject"],
}));
// Empty/near-empty uploads are deleted at once; a tiny marker (no document data, 1-day tag) keeps the 422 outcome.
const uploadStatusObjects = `${bucket.bucketArn}/tenants/*/upload-status/*`;
extractor.addToRolePolicy(new PolicyStatement({ effect: Effect.ALLOW, resources: [uploadStatusObjects], actions: ["s3:PutObject", "s3:PutObjectTagging"] }));
// The worker settles the raw upload after classification: delete (valid PQR) or quarantine tag (irrelevant).
worker.addEnvironment("STORAGE_BUCKET_NAME", bucket.bucketName);
worker.addToRolePolicy(new PolicyStatement({ effect: Effect.ALLOW, resources: [inboxObjects], actions: ["s3:PutObjectTagging", "s3:DeleteObject"] }));
extractor.addToRolePolicy(new PolicyStatement({
  effect: Effect.ALLOW, actions: ["bedrock:InvokeModel"],
  resources: [`arn:aws:bedrock:${Stack.of(extractor).region}::foundation-model/amazon.nova-lite-v1:0`],
}));
ingest.grantInvoke(extractor);
// console-api presigns inbox PUTs (the URL carries its permissions) and reads upload status tags.
consoleFn.addToRolePolicy(new PolicyStatement({
  effect: Effect.ALLOW, resources: [inboxObjects], actions: ["s3:PutObject", "s3:PutObjectTagging", "s3:GetObjectTagging"],
}));
consoleFn.addToRolePolicy(new PolicyStatement({ effect: Effect.ALLOW, resources: [uploadStatusObjects], actions: ["s3:GetObject"] }));
// Account deletion purges every object (and version) under tenants/{tenantId}/.
consoleFn.addToRolePolicy(new PolicyStatement({
  effect: Effect.ALLOW, actions: ["s3:ListBucket", "s3:ListBucketVersions"], resources: [bucket.bucketArn],
  conditions: { StringLike: { "s3:prefix": ["tenants/*"] } },
}));
consoleFn.addToRolePolicy(new PolicyStatement({
  effect: Effect.ALLOW, actions: ["s3:DeleteObject", "s3:DeleteObjectVersion"], resources: [`${bucket.bucketArn}/tenants/*`],
}));

// ---- Async dispatch ----------------------------------------------------------------------
worker.grantInvoke(ingest);
worker.grantInvoke(consoleFn); // Test Console submissions
ingest.addEnvironment("WORKER_FUNCTION_NAME", worker.functionName);
consoleFn.addEnvironment("WORKER_FUNCTION_NAME", worker.functionName);
closer.grantInvoke(consoleFn);
consoleFn.addEnvironment("CLOSE_NOTIFIER_FUNCTION_NAME", closer.functionName);
// The worker asks the notifier (the only PII reader) to email the receipt after classification.
closer.grantInvoke(worker);
worker.addEnvironment("CLOSE_NOTIFIER_FUNCTION_NAME", closer.functionName);
closer.grantInvoke(alerter);
alerter.addEnvironment("CLOSE_NOTIFIER_FUNCTION_NAME", closer.functionName);
// SLA reminders: 13:00 UTC = 08:00 in Bogotá (UTC-5, no DST), Monday to Friday; the function skips Colombian holidays.
new Rule(Stack.of(alerter), "PqrSlaAlerterSchedule", {
  description: "Daily SLA expiration reminders to department inboxes (Ley 1755 deadlines)",
  schedule: Schedule.expression("cron(0 13 ? * MON-FRI *)"),
  targets: [new LambdaTarget(alerter, { retryAttempts: 2 })],
});

// ---- Cognito: admin-created users only + sandbox password auth ---------------------------
const userPool = backend.auth.resources.userPool;
const cfnPool = backend.auth.resources.cfnResources.cfnUserPool as CfnUserPool;
cfnPool.adminCreateUserConfig = { allowAdminCreateUserOnly: true };
const cfnClient = backend.auth.resources.cfnResources.cfnUserPoolClient as CfnUserPoolClient;
cfnClient.explicitAuthFlows = ["ALLOW_USER_SRP_AUTH", "ALLOW_REFRESH_TOKEN_AUTH", "ALLOW_ADMIN_USER_PASSWORD_AUTH"];
consoleFn.addEnvironment("USER_POOL_ID", userPool.userPoolId);
consoleFn.addEnvironment("USER_POOL_CLIENT_ID", backend.auth.resources.userPoolClient.userPoolClientId);
// Off unless explicitly enabled: the sandbox hands every anonymous visitor ADMIN of one shared demo tenant.
consoleFn.addEnvironment("SANDBOX_ENABLED", process.env.SANDBOX_ENABLED ?? "false");
consoleFn.addToRolePolicy(new PolicyStatement({
  effect: Effect.ALLOW,
  actions: ["cognito-idp:AdminCreateUser", "cognito-idp:AdminSetUserPassword", "cognito-idp:AdminDeleteUser",
    "cognito-idp:AdminDisableUser", "cognito-idp:AdminInitiateAuth"],
  resources: [userPool.userPoolArn],
}));

// ---- Bedrock + Guardrails (Prompt Attack = HIGH) ---------------------------------------------
const aiStack = Stack.of(worker);
const guardrail = new CfnGuardrail(aiStack, "PqrPromptGuardrail", {
  // Bedrock caps guardrail names at 50 chars, and stackName is a deploy-time token (slicing it does
  // nothing), so derive a short, stable, per-backend name from the construct path at synth time.
  name: `pqr-guardrail-${aiStack.node.addr.slice(0, 24)}`,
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
extractor.addEnvironment("BEDROCK_GUARDRAIL_ID", guardrail.attrGuardrailId);
extractor.addEnvironment("BEDROCK_GUARDRAIL_VERSION", guardrailVersion.attrVersion);
extractor.addToRolePolicy(new PolicyStatement({
  effect: Effect.ALLOW, actions: ["bedrock:ApplyGuardrail"], resources: [guardrail.attrGuardrailArn],
}));

// ---- MCP reference server --------------------------------------------------------------------
const mcpUrl = mcpDemo.addFunctionUrl({ authType: FunctionUrlAuthType.NONE });
mcpDemo.addEnvironment("MCP_DEMO_LATENCY", "40ms");
worker.addEnvironment("MCP_DEMO_URL", mcpUrl.url);

// ---- Public endpoints (Function URLs) --------------------------------------------------------
const cors = (methods: HttpMethod[], headers: string[]) => ({
  allowedOrigins: ALLOWED_ORIGINS.split(","), allowedMethods: methods, allowedHeaders: headers, maxAge: Duration.minutes(10),
});
const ingestUrl = ingest.addFunctionUrl({ authType: FunctionUrlAuthType.NONE, cors: cors([HttpMethod.POST], ["content-type", "x-api-key"]) });
ingest.addEnvironment("ALLOWED_ORIGINS", ALLOWED_ORIGINS);
const consoleUrl = consoleFn.addFunctionUrl({
  authType: FunctionUrlAuthType.NONE, // Cognito ID tokens verified in Go (JWKS, iss, aud, token_use, exp)
  cors: cors([HttpMethod.GET, HttpMethod.POST, HttpMethod.PUT, HttpMethod.DELETE], ["content-type", "authorization"]),
});
consoleFn.addEnvironment("ALLOWED_ORIGINS", ALLOWED_ORIGINS);
// Shown in the console's "Connect your own system" snippet: ingest has its own Function URL.
consoleFn.addEnvironment("PUBLIC_INGEST_URL", `${ingestUrl.url}v1/pqr/ingest`);
// Public lookup portal (/consulta) and the unauthenticated /public/cases/* routes on this Function URL.
consoleFn.addEnvironment("PUBLIC_SITE_URL", PUBLIC_SITE_URL);
ingest.addEnvironment("PUBLIC_SITE_URL", PUBLIC_SITE_URL);
const billingUrl = billing.addFunctionUrl({ authType: FunctionUrlAuthType.NONE }); // HMAC-signed gateway events

// ---- SES -----------------------------------------------------------------------------------------
closer.addEnvironment("SES_FROM_EMAIL", SES_FROM_EMAIL);
closer.addEnvironment("MAIL_MODE", SES_FROM_EMAIL ? "ses" : "outbox");
// Public demo workspaces (NITs, comma-separated; set from the DEMO_WORKSPACE_NITS repository variable): their case
// emails are built and recorded on the case but never handed to SES, so published judge credentials cannot spend
// the production sender's reputation. The closer is the only function that sends email.
closer.addEnvironment("DEMO_WORKSPACE_NITS", (process.env.DEMO_WORKSPACE_NITS ?? "").trim());
if (SES_FROM_EMAIL) {
  const sesStack = Stack.of(closer);
  const arnBase = `arn:${sesStack.partition}:ses:${sesStack.region}:${sesStack.account}`;
  // SES accepts a message before the recipient's server judges it: a rejection (a bounce) or a spam report
  // arrives later. The configuration set publishes those two events to the default EventBridge bus, and a rule
  // hands them to pqr-close-notifier, which records them on the case and in the audit log (no addresses stored).
  const feedbackSet = new CfnConfigurationSet(sesStack, "PqrMailFeedbackSet", {});
  new CfnConfigurationSetEventDestination(sesStack, "PqrMailFeedbackToEventBridge", {
    configurationSetName: feedbackSet.ref,
    eventDestination: {
      enabled: true,
      matchingEventTypes: ["bounce", "complaint"],
      eventBridgeDestination: { eventBusArn: `arn:${sesStack.partition}:events:${sesStack.region}:${sesStack.account}:event-bus/default` },
    },
  });
  closer.addEnvironment("SES_CONFIGURATION_SET", feedbackSet.ref);
  new Rule(sesStack, "PqrMailFeedbackRule", {
    description: "SES bounce and complaint events -> pqr-close-notifier (recorded on the case)",
    eventPattern: { source: ["aws.ses"], detail: { eventType: ["Bounce", "Complaint"] } },
    targets: [new LambdaTarget(closer, { retryAttempts: 2 })],
  });
  closer.addToRolePolicy(new PolicyStatement({
    effect: Effect.ALLOW,
    actions: ["ses:SendEmail"],
    // Sending with a configuration set also needs that set's ARN; the sender condition stays.
    resources: [`${arnBase}:identity/${SES_FROM_EMAIL}`, `${arnBase}:configuration-set/${feedbackSet.ref}`],
    conditions: { StringEquals: { "ses:FromAddress": SES_FROM_EMAIL } },
  }));
}

// Concurrency caps (denial-of-wallet guard on top of the credit system). They reserve 55 executions,
// and AWS keeps 10 unreserved, so they need an account concurrency limit well above the 10 that new
// accounts start with (Service Quotas > Lambda > Concurrent executions). Opt in with
// RESERVED_CONCURRENCY=true once the limit is raised; until then the account limit itself caps spend.
if (process.env.RESERVED_CONCURRENCY === "true") {
  for (const [f, n] of [[ingest, 20], [worker, 10], [consoleFn, 20], [extractor, 5]] as const) {
    (f.node.defaultChild as { reservedConcurrentExecutions?: number }).reservedConcurrentExecutions = n;
  }
}

backend.addOutput({
  custom: {
    consoleApiUrl: consoleUrl.url, ingestUrl: ingestUrl.url, mcpDemoUrl: mcpUrl.url, billingWebhookUrl: billingUrl.url,
    bedrockModelId: BEDROCK_MODEL_ID,
  },
});
new CfnOutput(aiStack, "PqrGuardrailId", { value: guardrail.attrGuardrailId });

// ---- Retention: DynamoDB TTL and CloudWatch Logs ---------------------------------------------------
// DynamoDB deletes a case (usually within a few days) once expiresAt (epoch seconds) has passed. The Go
// store wrapper sets it when a case reaches a terminal state (service.RetentionStore).
backend.data.resources.cfnResources.amplifyDynamoDbTables["PqrCase"].timeToLiveAttribute = { attributeName: "expiresAt", enabled: true };
// Distributed public rate-limit buckets (RL#<hash>#<bucket>) live in Tenant with short expiresAt TTLs.
backend.data.resources.cfnResources.amplifyDynamoDbTables["Tenant"].timeToLiveAttribute = { attributeName: "expiresAt", enabled: true };
for (const f of goFns) f.addEnvironment("CASE_RETENTION_DAYS", CASE_RETENTION_DAYS);

// Lambda log groups already exist (Lambda creates them on first run), so their retention is set through
// LogRetention (PutRetentionPolicy) instead of re-creating them: 30 days, then CloudWatch deletes the logs.
for (const f of [...goFns, extractor, mcpDemo]) {
  new LogRetention(Stack.of(f), `${f.node.id}LogRetention`, {
    logGroupName: `/aws/lambda/${f.functionName}`, retention: RetentionDays.ONE_MONTH,
  });
}
