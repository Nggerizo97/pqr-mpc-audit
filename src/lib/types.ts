// Mirrors the masked view models of backend-go/internal/httpapi/views.go.
// The console API never returns raw emails, names, API keys or ciphertext.
export type CaseStatus =
  | "RECEIVED" | "ANALYZING" | "READY_FOR_REVIEW" | "AWAITING_INFO"
  | "PROPOSED_RESOLUTION" | "OBJECTED" | "CLOSED_CONFIRMED" | "CLOSED_EXPIRED"
  | "CLOSED" | "WITHDRAWN"
  | "REJECTED_SECURITY" | "REJECTED_IRRELEVANT";

/** Terminal states (no more actions on the case). CLOSED is the pre-conformity-window legacy state. */
export const FINAL_STATUSES: CaseStatus[] = ["CLOSED", "CLOSED_CONFIRMED", "CLOSED_EXPIRED", "WITHDRAWN", "REJECTED_SECURITY", "REJECTED_IRRELEVANT"];
/** A response was issued: the legal clock stopped. */
export const RESPONSE_ISSUED: CaseStatus[] = ["PROPOSED_RESOLUTION", "OBJECTED", "CLOSED_CONFIRMED", "CLOSED_EXPIRED", "CLOSED"];

export type ClosureReason = "CITIZEN_CONFIRMED" | "WINDOW_EXPIRED" | "SECOND_REVIEW";

/** Automated comparison of an objection with the disputed response. */
export interface ObjectionReview {
  unresolvedPoints: string[] | null;
  summary: string;
  source: string;
  generatedAt: string;
  forReopenCount: number;
}

export interface IssuedResponse {
  kind: "PROPOSED" | "SUPPLEMENTAL";
  text: string;
  issuedAt: string;
  issuedBy: string;
}

/** An email to the petitioner other than the final response (OBJECTION_ALERT goes to the department). */
export interface CaseNotice {
  kind: "RECEIPT" | "CLARIFICATION" | "WITHDRAWN" | "OBJECTION_ALERT";
  status: "SENT" | "FAILED" | "SKIPPED_NO_EMAIL";
  at: string;
  detail?: string;
}

/** A request to complete the petition (Ley 1755/2015 art. 17). */
export interface ClarificationRound {
  message: string;
  requestedAt: string;
  requestedBy: string;
  respondBy: string;
  pausedDaysLeft: number;
  receivedAt?: string;
  receivedBy?: string;
}
export type LegalType = "PETICION" | "PETICION_DOCUMENTOS" | "CONSULTA" | "QUEJA" | "RECLAMO" | "RECURSO";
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
  notices: CaseNotice[];
  clarifications: ClarificationRound[];
  /** Last day a clarification may still be requested (only while ready for review). */
  clarificationOpenUntil?: string;
  /** Anonymous petition or no email (Ley 1755 art. 15): followed on the public portal with radicado + PIN. */
  isAnonymous: boolean;
  lookupPin?: string;
  proposedAt?: string;
  conformityDeadline?: string;
  reopenCount: number;
  objectionReason?: string;
  objectedAt?: string;
  secondReviewCompleted: boolean;
  objectionReview?: ObjectionReview;
  priorResponses: IssuedResponse[];
  closureReason?: ClosureReason;
  /** Closed cases: when the retention policy deletes the record (DynamoDB TTL). */
  expiresAt?: string;
}

/** What the public lookup portal shows (no internal notes, PII or AI output). */
export interface PublicCase {
  radicadoNumber: string;
  status: "IN_REVIEW" | "AWAITING_INFO" | "PROPOSED_RESOLUTION" | "OBJECTED" | "CLOSED_CONFIRMED" | "CLOSED_EXPIRED" | "CLOSED" | "WITHDRAWN" | "NOT_PROCESSED";
  legalType?: string;
  subject: string;
  company: string;
  filedAt: string;
  slaDeadline?: string;
  slaBusinessDays?: number;
  businessDaysRemaining?: number;
  clarificationRequest?: { message: string; respondBy: string };
  response?: string;
  responseIssuedAt?: string;
  previousResponse?: string;
  conformityDeadline?: string;
  objectedAt?: string;
  closedAt?: string;
  closureReason?: ClosureReason;
  canGiveFeedback: boolean;
  feedbackToken?: string;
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
  | "SERVICE_CANCELED" | "ACCOUNT_DELETED" | "PASSWORD_RESET"
  | "CLARIFICATION_REQUESTED" | "CLARIFICATION_RECEIVED" | "CASE_WITHDRAWN"
  | "CITIZEN_CONFIRMED" | "CITIZEN_OBJECTED" | "SECOND_REVIEW_COMPLETED" | "CONFORMITY_EXPIRED";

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
