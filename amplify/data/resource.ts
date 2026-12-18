import { a, defineData, type ClientSchema } from "@aws-amplify/backend";

/**
 * Data plane (DynamoDB tables provisioned through Amplify Data).
 *
 * The browser never reads these tables directly: every tenant read goes through
 * the Go console-api, which enforces RBAC (ADMIN / SPECIALIST by department) and
 * returns masked PII only. The AppSync API is therefore locked to an operator
 * group that no tenant user belongs to.
 *
 * PII columns (remitterName, remitterEmail, specialistEmail, email, fullName,
 * mcpEndpointUrl) hold AES-256-GCM ciphertext (`enc:v1k:` KMS envelope blobs);
 * the *Masked columns hold display-safe values.
 */
const operatorsOnly = (allow: Parameters<Parameters<ReturnType<typeof a.model>["authorization"]>[0]>[0]) =>
  allow.group("PLATFORM_OPERATORS").to(["read"]);

const schema = a
  .schema({
    Tenant: a.model({
      companyName: a.string().required(),
      nitOrTaxId: a.string(),
      nitKey: a.string(),
      plan: a.string(),
      creditsBalance: a.integer().default(5),
      totalProcessed: a.integer().default(0),
      mcpEndpointUrl: a.string(),
      mcpEndpointUrlMasked: a.string(),
      autoTopUpEnabled: a.boolean().default(false),
      accountStatus: a.string(), // ACTIVE | CANCELED | DELETING
    }),

    UserAccount: a
      .model({
        tenantId: a.id().required(),
        role: a.string().required(), // ADMIN | SPECIALIST
        areaId: a.id(),
        email: a.string(), // ciphertext
        emailMasked: a.string(),
        emailIndex: a.string(), // HMAC-SHA3-512 blind index
        fullName: a.string(), // ciphertext
        fullNameMasked: a.string(),
        isActive: a.boolean().default(true),
        lastLoginAt: a.datetime(),
      })
      .secondaryIndexes((index) => [index("tenantId").name("byTenant")]),

    SecurityAuditLog: a
      .model({
        tenantId: a.id().required(),
        actorUserId: a.string(),
        actorMaskedEmail: a.string(),
        action: a.string().required(),
        targetResourceId: a.string(),
        ipOrSource: a.string(),
        reason: a.string(),
        timestamp: a.datetime(),
      })
      .secondaryIndexes((index) => [index("tenantId").name("byTenant")]),

    ApiKey: a
      .model({
        tenantId: a.id().required(),
        keyPrefix: a.string().required(),
        keyHash: a.string().required(), // HMAC-SHA3-512, never the raw key
        label: a.string(),
        isActive: a.boolean().default(true),
        lastUsedAt: a.datetime(),
      })
      .secondaryIndexes((index) => [index("tenantId").name("byTenant"), index("keyHash").name("byKeyHash")]),

    DepartmentArea: a
      .model({
        tenantId: a.id().required(),
        name: a.string().required(),
        kind: a.string(),
        specialistName: a.string(),
        specialistEmail: a.string(), // ciphertext
        specialistEmailMasked: a.string(),
        slaBusinessDays: a.integer().default(15),
        disabledKpis: a.string().array(), // KPI catalog ids this department hides (absent = all active)
      })
      .secondaryIndexes((index) => [index("tenantId").name("byTenant")]),

    PqrCase: a
      .model({
        tenantId: a.id().required(),
        radicadoNumber: a.string().required(),
        status: a.string().required(), // RECEIVED | ANALYZING | READY_FOR_REVIEW | AWAITING_INFO | PROPOSED_RESOLUTION | OBJECTED | CLOSED_CONFIRMED | CLOSED_EXPIRED | CLOSED (legacy) | WITHDRAWN | REJECTED_SECURITY | REJECTED_IRRELEVANT
        legalType: a.string(),
        remitterName: a.string(), // ciphertext
        remitterNameMasked: a.string(),
        remitterEmail: a.string(), // ciphertext
        remitterEmailMasked: a.string(),
        remitterPhone: a.string(), // ciphertext (E.164)
        remitterPhoneMasked: a.string(),
        customerRef: a.string(),
        sourceChannel: a.string(), // webhook | document-upload | test-console
        sourceUploadId: a.string(),
        sourceFormat: a.string(),
        subject: a.string(),
        rawBody: a.string(),
        attachmentKeys: a.string().array(),
        primaryAreaId: a.id(),
        areaRoutingJson: a.json(),
        slaDeadline: a.datetime(),
        slaBusinessDays: a.integer(),
        businessDaysRemaining: a.integer(),
        aiSummary: a.string(),
        draftResponse: a.string(),
        finalResponse: a.string(),
        securityFlags: a.string().array(),
        closedByUserId: a.string(),
        closedByLabel: a.string(),
        auditReportKey: a.string(),
        notificationStatus: a.string(),
        notifiedAt: a.datetime(),
        closedAt: a.datetime(),
        // Anonymous petitions (Ley 1755/2015 art. 16 núm. 2, C-951/2014) and the conformity/objection window. Written by Go;
        // lookupPin/lookupKey, notices, clarifications and the objection review are stored too but not exposed here.
        isAnonymous: a.boolean(),
        proposedAt: a.datetime(),
        conformityDeadline: a.datetime(),
        reopenCount: a.integer(),
        objectionReason: a.string(),
        objectedAt: a.datetime(),
        secondReviewCompleted: a.boolean(),
        closureReason: a.string(), // CITIZEN_CONFIRMED | WINDOW_EXPIRED | SECOND_REVIEW
        piiRedactions: a.integer(), // identifiers masked before the AI (count only; KPI pii_redaction_events)
      })
      .secondaryIndexes((index) => [
        index("tenantId").name("byTenant"),
        // KPI engine read path: only the small PII-free attributes of domain.CaseFacts (keep both lists in sync),
        // so aggregating a tenant reads a few hundred bytes per case instead of the full item. No AppSync query field.
        index("tenantId")
          .name("byTenantKpi")
          .queryField(null)
          .projection("INCLUDE", [
            "status", "legalType", "primaryAreaId", "isAnonymous", "createdAt", "slaDeadline", "proposedAt",
            "conformityDeadline", "closedAt", "reopenCount", "secondReviewCompleted", "piiRedactions",
          ]),
      ]),

    McpTraceLog: a
      .model({
        pqrCaseId: a.id().required(),
        tenantId: a.id().required(),
        stepOrder: a.integer(),
        toolName: a.string(),
        inputPayload: a.json(),
        outputPayload: a.json(),
        latencyMs: a.integer(),
        status: a.string(),
        timestamp: a.datetime(),
      })
      .secondaryIndexes((index) => [index("pqrCaseId").name("byPqrCase")]),

    BillingLedger: a
      .model({
        tenantId: a.id().required(),
        pqrCaseId: a.id(),
        transactionType: a.string().required(),
        creditsDelta: a.integer().required(),
        balanceAfter: a.integer(),
        amountUsd: a.float(),
        referenceCode: a.string(),
        reason: a.string(), // e.g. IRRELEVANT_DOCUMENT on CREDIT_RETAINED entries
      })
      .secondaryIndexes((index) => [index("tenantId").name("byTenant")]),
  })
  .authorization((allow) => [operatorsOnly(allow)]);

export type Schema = ClientSchema<typeof schema>;

export const data = defineData({
  schema,
  authorizationModes: { defaultAuthorizationMode: "userPool" },
});
