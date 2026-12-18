#!/usr/bin/env node
// Offline CDK synthesis + IAM least-privilege & compliance audit for amplify/backend.ts.
// Uses the lockfile-installed @aws-cdk/toolkit-lib (same engine as `ampx pipeline-deploy`)
// so CloudFormation templates and IAM boundaries can be verified locally and in CI without AWS credentials.
import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import { createRequire } from "node:module";
import path from "node:path";
import process from "node:process";
import { pathToFileURL } from "node:url";

// Node 26 on Windows OneDrive reports cloud-synced files as Dirent symlinks while lstatSync reports regular files.
if (process.platform === "win32") {
  const cjsFs = createRequire(import.meta.url)("node:fs");
  const origReaddirSync = cjsFs.readdirSync.bind(cjsFs);
  cjsFs.readdirSync = (dir, opts) => {
    const entries = origReaddirSync(dir, opts);
    if (!opts || typeof opts !== "object" || !opts.withFileTypes) return entries;
    for (const entry of entries) {
      if (entry.isSymbolicLink()) {
        const st = cjsFs.lstatSync(path.join(String(dir), String(entry.name)));
        if (!st.isSymbolicLink()) {
          entry.isSymbolicLink = () => false;
          entry.isFile = () => st.isFile();
          entry.isDirectory = () => st.isDirectory();
        }
      }
    }
    return entries;
  };
}
import { CDKContextKey } from "@aws-amplify/platform-core";
import { MemoryContext, StackSelectionStrategy, Toolkit } from "@aws-cdk/toolkit-lib";
import { AssetStaging } from "aws-cdk-lib/core";
import { CloudAssembly } from "aws-cdk-lib/cx-api";
import { tsImport } from "tsx/esm/api";

process.env.SES_FROM_EMAIL ||= "noreply@pqr-audit.example.co";
process.env.ALLOWED_ORIGINS ||= "https://pqr-mpc-audit.amplify.app";

const rootDir = process.cwd();
const outdir = path.resolve(rootDir, ".amplify/artifacts/cdk.out");
const backendEntry = path.resolve(rootDir, "amplify/backend.ts");

AssetStaging.clearAssetHashCache();
const toolkit = new Toolkit();
const contextParams = {
  [CDKContextKey.BACKEND_NAMESPACE]: "pqr-mpc-audit",
  [CDKContextKey.BACKEND_NAME]: "audit-synth",
  [CDKContextKey.DEPLOYMENT_TYPE]: "branch",
};

const cx = await toolkit.fromAssemblyBuilder(
  async () => {
    await tsImport(pathToFileURL(backendEntry).toString(), import.meta.url);
    process.emit("message", "amplifySynth", undefined);
    return new CloudAssembly(outdir);
  },
  {
    contextStore: new MemoryContext(contextParams),
    outdir,
  },
);

const assembly = await toolkit.synth(cx, {
  stacks: { strategy: StackSelectionStrategy.ALL_STACKS },
});

try {
  const files = readdirSync(outdir).filter((f) => f.endsWith(".template.json"));
  assert.ok(files.length >= 3, `expected >=3 synthesized CloudFormation templates, got ${files.length}`);

  const templates = files.map((file) => ({
    file,
    doc: JSON.parse(readFileSync(path.join(outdir, file), "utf8")),
  }));

  const allResources = templates.flatMap(({ file, doc }) =>
    Object.entries(doc.Resources ?? {}).map(([logicalId, res]) => ({ file, logicalId, ...(res ?? {}) })),
  );

  // 1. S3 bucket hardening & Ley 1581 lifecycle retention
  const buckets = allResources.filter((r) => r.Type === "AWS::S3::Bucket");
  assert.ok(buckets.length >= 1, "missing S3 storage bucket");
  const mainBucket = buckets.find((b) =>
    JSON.stringify(b.Properties?.LifecycleConfiguration ?? {}).includes("expire-raw-attachments-30d"),
  );
  assert.ok(mainBucket, "missing main PQR storage bucket with 30-day raw attachment lifecycle rule");
  assert.deepEqual(mainBucket.Properties.PublicAccessBlockConfiguration, {
    BlockPublicAcls: true,
    BlockPublicPolicy: true,
    IgnorePublicAcls: true,
    RestrictPublicBuckets: true,
  });

  const bucketPolicies = allResources.filter((r) => r.Type === "AWS::S3::BucketPolicy");
  const bucketPolicyJson = JSON.stringify(bucketPolicies);
  for (const sid of [
    "DenyInsecureTransport",
    "DenyTlsOlderThan12",
    "DenyUntaggedAttachmentPuts",
    "DenyUnencryptedPuts",
    "DenyUntaggedInboxPuts",
  ]) {
    assert.ok(bucketPolicyJson.includes(sid), `missing S3 bucket policy statement ${sid}`);
  }

  // 2. CloudWatch 30-day log retention across all 7 Go Lambdas
  const logRetentions = allResources.filter((r) => r.Type === "Custom::LogRetention");
  assert.ok(logRetentions.length >= 7, `expected >=7 LogRetention resources, got ${logRetentions.length}`);
  for (const lr of logRetentions) {
    assert.equal(lr.Properties?.RetentionInDays, 30, `LogRetention ${lr.logicalId} must be 30 days`);
  }

  // 3. IAM least-privilege verification across all synthesized AWS::IAM::Policy resources
  const iamPolicies = allResources.filter((r) => r.Type === "AWS::IAM::Policy");
  assert.ok(iamPolicies.length > 0, "no IAM policies found in synthesized templates");

  const forbiddenWildcardActions = new Set(["dynamodb:*", "s3:*", "ses:*", "kms:*", "ssm:*", "*"]);
  let sawSesScopedSendEmail = false;
  let sawAuditOnlyPut = false;
  let sawPqrOnlyPut = false;
  let sawExtractorGuardrail = false;
  let sawCloserPiiDecrypt = false;

  for (const pol of iamPolicies) {
    const rolesJson = JSON.stringify(pol.Properties?.Roles ?? []);
    const statements = pol.Properties?.PolicyDocument?.Statement ?? [];
    for (const st of statements) {
      if (st.Effect !== "Allow") continue;
      const actions = Array.isArray(st.Action) ? st.Action : [st.Action];
      for (const act of actions) {
        assert.ok(
          !forbiddenWildcardActions.has(act),
          `forbidden wildcard IAM action ${act} in ${pol.file}:${pol.logicalId}`,
        );
        assert.notEqual(
          act,
          "ses:SendRawEmail",
          `ses:SendRawEmail must not be granted (${pol.file}:${pol.logicalId})`,
        );
        assert.ok(
          !String(act).startsWith("sns:") && !String(act).startsWith("mobiletargeting:") && !String(act).startsWith("sms-voice:"),
          `live SMS/SNS/Pinpoint IAM action ${act} must not be granted (${pol.file}:${pol.logicalId})`,
        );
      }
      const resJson = JSON.stringify(st.Resource ?? "");

      if (actions.includes("kms:Decrypt") || actions.includes("kms:GenerateDataKey")) {
        const aadCond = st.Condition?.StringLike?.["kms:EncryptionContext:pqr:aad"];
        assert.ok(
          Array.isArray(aadCond) && aadCond.length > 0,
          `KMS policy in ${pol.file}:${pol.logicalId} must enforce kms:EncryptionContext:pqr:aad StringLike condition`,
        );
      }
      if (actions.includes("kms:Decrypt") && resJson.includes("PqrPiiKey")) {
        assert.ok(
          rolesJson.toLowerCase().includes("pqrclosenotifier") || pol.logicalId.toLowerCase().includes("pqrclosenotifier"),
          `only pqr-close-notifier may kms:Decrypt PqrPiiKey (found on ${rolesJson})`,
        );
        sawCloserPiiDecrypt = true;
      }

      // Nobody gets broad tenants/* PutObject anymore
      if (actions.includes("s3:PutObject")) {
        assert.ok(
          !resJson.includes('/tenants/*"') && !resJson.endsWith('/tenants/*"]'),
          `overly broad s3:PutObject on tenants/* found in ${pol.file}:${pol.logicalId}: ${resJson}`,
        );
      }
      if (actions.includes("ses:SendEmail")) {
        assert.equal(
          st.Condition?.StringEquals?.["ses:FromAddress"],
          process.env.SES_FROM_EMAIL,
          "ses:SendEmail must enforce ses:FromAddress condition",
        );
        sawSesScopedSendEmail = true;
      }
      if (actions.includes("s3:PutObject") && resJson.includes("/tenants/*/audit/*")) {
        assert.ok(
          rolesJson.toLowerCase().includes("pqrclosenotifier") || pol.logicalId.toLowerCase().includes("pqrclosenotifier"),
          `only pqr-close-notifier may PutObject to tenants/*/audit/* (found on ${rolesJson})`,
        );
        sawAuditOnlyPut = true;
      }
      if (actions.includes("s3:PutObject") && resJson.includes("/tenants/*/pqr/*")) {
        assert.ok(
          !rolesJson.toLowerCase().includes("pqrclosenotifier"),
          "pqr-close-notifier must not PutObject to tenants/*/pqr/*",
        );
        sawPqrOnlyPut = true;
      }
      if (actions.includes("bedrock:ApplyGuardrail") && rolesJson.toLowerCase().includes("pqrdocextractor")) {
        sawExtractorGuardrail = true;
      }
    }
  }

  assert.ok(sawSesScopedSendEmail, "expected scoped ses:SendEmail policy on pqr-close-notifier");
  assert.ok(sawAuditOnlyPut, "expected tenants/*/audit/* PutObject policy on pqr-close-notifier");
  assert.ok(sawPqrOnlyPut, "expected tenants/*/pqr/* PutObject policy on ingest/console-api");
  assert.ok(sawExtractorGuardrail, "expected bedrock:ApplyGuardrail policy on pqr-doc-extractor");
  assert.ok(sawCloserPiiDecrypt, "expected scoped kms:Decrypt on PqrPiiKey exclusively on pqr-close-notifier");

  // 4. Bedrock Guardrail + KMS key rotation
  const guardrails = allResources.filter((r) => r.Type === "AWS::Bedrock::Guardrail");
  assert.equal(guardrails.length, 1, "expected PqrPromptGuardrail resource");
  const kmsKeys = allResources.filter((r) => r.Type === "AWS::KMS::Key" && r.Properties?.EnableKeyRotation === true);
  assert.ok(kmsKeys.length >= 2, "expected PII and Config KMS keys with automatic key rotation enabled");

  console.log(`CDK synth + IAM audit passed (${templates.length} CloudFormation templates verified).`);
} finally {
  await assembly.dispose();
}
