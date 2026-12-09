import { a, defineData, type ClientSchema } from "@aws-amplify/backend";
import { postConfirmation } from "../auth/post-confirmation/resource";
import { consoleApi } from "../functions/console-api/resource";
import { pqrCloseNotifier } from "../functions/pqr-close-notifier/resource";
import { billingWebhookSim } from "../functions/billing-webhook-sim/resource";

/**
 * Multi-tenant schema. Every row carries tenantId (= the owner's Cognito sub) and
 * owner-based auth is evaluated on that field, so a tenant can only ever read its
 * own rows. Balances, cases, traces and ledger rows are READ-ONLY from the
 * browser: they are written by the Go Lambdas (DynamoDB, least-privilege IAM)
 * or by the authenticated custom mutations below.
 */
const ownerRead = (allow: Parameters<Parameters<ReturnType<typeof a.model>["authorization"]>[0]>[0]) =>
  allow.ownerDefinedIn("tenantId").identityClaim("sub").to(["read"]);

const schema = a
  .schema({
    PlanType: a.enum(["TRIAL", "PAYG"]),
    CaseStatus: a.enum(["RECEIVED", "ANALYZING", "READY_FOR_REVIEW", "CLOSED", "REJECTED_SECURITY"]),
    LegalType: a.enum(["PETICION", "QUEJA", "RECLAMO", "RECURSO"]),
    AreaKind: a.enum(["BILLING", "MAINTENANCE", "LEGAL", "GENERAL"]),
    TraceStatus: a.enum(["SUCCESS", "ERROR"]),
    TransactionType: a.enum(["TRIAL_GRANT", "PQR_CONSUMPTION", "TOPUP_SIMULATED"]),

    Tenant: a
      .model({
        id: a.id().required(),
        tenantId: a.id().required(), // == id; owner field
        companyName: a.string().required(),
        nitOrTaxId: a.string(),
        plan: a.ref("PlanType"),
        creditsBalance: a.integer().default(5),
        totalProcessed: a.integer().default(0),
        mcpEndpointUrl: a.string(),
        autoTopUpEnabled: a.boolean().default(false),
        initialApiKeyOnce: a.string(), // raw trial key, shown once then cleared
      })
      .authorization((allow) => [ownerRead(allow)]),

    ApiKey: a
      .model({
        tenantId: a.id().required(),
        keyPrefix: a.string().required(),
        keyHash: a.string().required(), // SHA-256, never the raw key
        label: a.string(),
        isActive: a.boolean().default(true),
        lastUsedAt: a.datetime(),
        createdAt: a.datetime(),
      })
      .secondaryIndexes((index) => [index("tenantId").name("byTenant"), index("keyHash").name("byKeyHash")])
      .authorization((allow) => [ownerRead(allow)]),

    DepartmentArea: a
      .model({
        // Owners may create and read but never reassign tenantId to another tenant.
        tenantId: a.id().required().authorization((allow) => [allow.ownerDefinedIn("tenantId").identityClaim("sub").to(["create", "read"])]),
        name: a.string().required(),
        kind: a.ref("AreaKind"),
        specialistName: a.string(),
        specialistEmail: a.email(),
        slaBusinessDays: a.integer().default(15),
      })
      .secondaryIndexes((index) => [index("tenantId").name("byTenant")])
      .authorization((allow) => [allow.ownerDefinedIn("tenantId").identityClaim("sub")]),

    PqrCase: a
      .model({
        tenantId: a.id().required(),
        radicadoNumber: a.string().required(),
        status: a.ref("CaseStatus").required(),
        legalType: a.ref("LegalType"),
        remitterName: a.string(),
        remitterEmail: a.email(),
        customerRef: a.string(),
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
        closedBy: a.string(),
        auditReportKey: a.string(),
        createdAt: a.datetime(),
        closedAt: a.datetime(),
      })
      .secondaryIndexes((index) => [index("tenantId").name("byTenant")])
      .authorization((allow) => [ownerRead(allow)]),

    McpTraceLog: a
      .model({
        pqrCaseId: a.id().required(),
        tenantId: a.id().required(),
        stepOrder: a.integer(),
        toolName: a.string(),
        inputPayload: a.json(),
        outputPayload: a.json(),
        latencyMs: a.integer(),
        status: a.ref("TraceStatus"),
        timestamp: a.datetime(),
      })
      .secondaryIndexes((index) => [index("pqrCaseId").name("byPqrCase")])
      .authorization((allow) => [ownerRead(allow)]),

    BillingLedger: a
      .model({
        tenantId: a.id().required(),
        pqrCaseId: a.id(),
        transactionType: a.ref("TransactionType").required(),
        creditsDelta: a.integer().required(),
        balanceAfter: a.integer(),
        amountUsd: a.float(),
        referenceCode: a.string(),
        createdAt: a.datetime(),
      })
      .secondaryIndexes((index) => [index("tenantId").name("byTenant")])
      .authorization((allow) => [ownerRead(allow)]),

    // Human-in-the-loop close-out (Go): the only path that sends email or closes a case.
    approveAndClosePqr: a
      .mutation()
      .arguments({ caseId: a.id().required(), finalResponse: a.string() })
      .returns(a.json())
      .authorization((allow) => [allow.authenticated()])
      .handler(a.handler.function(pqrCloseNotifier)),

    simulateTopUp: a
      .mutation()
      .arguments({ pack: a.string().required() })
      .returns(a.json())
      .authorization((allow) => [allow.authenticated()])
      .handler(a.handler.function(billingWebhookSim)),

    mintApiKey: a.mutation().arguments({ label: a.string() }).returns(a.json())
      .authorization((allow) => [allow.authenticated()]).handler(a.handler.function(consoleApi)),
    revokeApiKey: a.mutation().arguments({ id: a.id().required() }).returns(a.json())
      .authorization((allow) => [allow.authenticated()]).handler(a.handler.function(consoleApi)),
    ackInitialApiKey: a.mutation().returns(a.json())
      .authorization((allow) => [allow.authenticated()]).handler(a.handler.function(consoleApi)),
    updateTenantSettings: a.mutation().arguments({ mcpEndpointUrl: a.string(), autoTopUpEnabled: a.boolean() }).returns(a.json())
      .authorization((allow) => [allow.authenticated()]).handler(a.handler.function(consoleApi)),
    savePqrDraft: a.mutation().arguments({ caseId: a.id().required(), draftResponse: a.string().required() }).returns(a.json())
      .authorization((allow) => [allow.authenticated()]).handler(a.handler.function(consoleApi)),
  })
  .authorization((allow) => [allow.resource(postConfirmation), allow.resource(consoleApi)]);

export type Schema = ClientSchema<typeof schema>;

export const data = defineData({
  schema,
  authorizationModes: { defaultAuthorizationMode: "userPool" },
});
