// Mirrors the masked view models of backend-go/internal/httpapi/views.go.
// The console API never returns raw emails, names, API keys or ciphertext.
export type CaseStatus = "RECEIVED" | "ANALYZING" | "READY_FOR_REVIEW" | "CLOSED" | "REJECTED_SECURITY" | "REJECTED_IRRELEVANT";
export type LegalType = "PETICION" | "QUEJA" | "RECLAMO" | "RECURSO";
export type Role = "ADMIN" | "SPECIALIST";
export type AreaKind = "BILLING" | "MAINTENANCE" | "LEGAL" | "GENERAL";

export interface Tenant {
  id: string;
  companyName: string;
  // Admin-only fields (absent for specialists):
  nitOrTaxId?: string;
  plan?: "TRIAL" | "PAYG";
  creditsBalance?: number;
  totalProcessed?: number;
  mcpEndpointMasked?: string;
  mcpConfigured: boolean;
  autoTopUpEnabled: boolean;
  accountStatus: "ACTIVE" | "CANCELED" | "DELETING";
  createdAt?: string;
}

export interface PurgeReport {
  apiKeysDeleted: number;
  areasDeleted: number;
  casesDeleted: number;
  mcpTracesDeleted: number;
  usersDeleted: number;
  ledgerEntriesAnonymized: number;
  auditEntriesAnonymized: number;
  storageObjectsDeleted: number;
  identityLoginsDeleted: number;
  warnings: string[] | null;
}

export interface UserView {
  id: string;
  shortId: string;
  role: Role;
  areaId?: string;
  areaName?: string;
  emailMasked: string;
  fullNameMasked: string;
  isActive: boolean;
  createdAt: string;
  lastLoginAt?: string;
}

export interface DepartmentArea {
  id: string;
  name: string;
  kind: AreaKind;
  specialistName: string;
  specialistEmailMasked: string;
  slaBusinessDays: number;
}

export interface AreaWeight {
  areaId: string;
  area: string;
  weight: number;
}

export interface PqrCase {
  id: string;
  radicadoNumber: string;
  status: CaseStatus;
  legalType?: LegalType;
  remitterNameMasked: string;
  remitterEmailMasked: string;
  customerRef?: string;
  sourceChannel?: "webhook" | "document-upload" | "test-console";
  sourceFormat?: string;
  subject: string;
  rawBody: string;
  attachmentKeys: string[] | null;
  primaryAreaId?: string;
  areaRouting: AreaWeight[];
  slaDeadline?: string;
  slaBusinessDays?: number;
  businessDaysRemaining: number;
  aiSummary?: string;
  draftResponse?: string;
  finalResponse?: string;
  securityFlags: string[] | null;
  closedByLabel?: string;
  auditReportKey?: string;
  notificationStatus?: string;
  createdAt: string;
  closedAt?: string;
}

export interface McpTraceLog {
  id: string;
  pqrCaseId: string;
  stepOrder: number;
  toolName: string;
  inputPayload: string;
  outputPayload: string;
  latencyMs: number;
  status: "SUCCESS" | "ERROR";
  timestamp: string;
}

export interface BillingEntry {
  id: string;
  pqrCaseId?: string;
  transactionType: "TRIAL_GRANT" | "PQR_CONSUMPTION" | "TOPUP_SIMULATED" | "CREDIT_RETAINED";
  reason?: string;
  creditsDelta: number;
  balanceAfter: number;
  amountUsd: number;
  referenceCode: string;
  createdAt: string;
}

export interface ApiKey {
  id: string;
  keyPrefix: string;
  label: string;
  isActive: boolean;
  lastUsedAt?: string;
  createdAt: string;
}

export interface CreditPack {
  id: string;
  credits: number;
  amountUsd: number;
  label: string;
}

export interface SentEmail {
  kind: "REMITTER_RESPONSE" | "SPECIALIST_AUDIT";
  toMasked: string[];
  subject: string;
  messageId: string;
  sentAt: string;
  transport: string;
}

export interface Notification {
  status: "SENT" | "PARTIAL" | "FAILED" | "QUEUED";
  emails: SentEmail[] | null;
  errors: string[] | null;
}

export type AuditAction =
  | "USER_LOGIN" | "WORKSPACE_CREATED" | "USER_INVITED" | "USER_DEACTIVATED" | "API_KEY_MINTED"
  | "API_KEY_REVOKED" | "MCP_URL_UPDATED" | "AREA_CHANGED" | "PQR_APPROVED" | "CREDITS_TOPPED_UP"
  | "SERVICE_CANCELED" | "ACCOUNT_DELETED" | "PASSWORD_RESET";

export interface AuditEntry {
  id: string;
  actorUserId: string;
  actorMaskedEmail: string;
  action: AuditAction;
  targetResourceId: string;
  ipOrSource: string;
  timestamp: string;
}

export interface Me {
  tenant: Tenant;
  user: UserView;
  areas?: DepartmentArea[];
}

export type StepState = "done" | "active" | "pending" | "failed";

export interface UploadStatus {
  uploadId: string;
  stage: "PROCESSING" | "REJECTED" | "INGESTED" | "INVESTIGATED";
  steps: { key: "uploaded" | "extracted" | "ingested" | "investigated"; state: StepState }[];
  reason?: string;
  format?: string;
  caseId?: string;
  radicadoNumber?: string;
  caseStatus?: string;
  rawDeleted?: boolean;
}
