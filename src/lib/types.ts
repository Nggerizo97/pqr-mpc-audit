// Mirrors backend-go/internal/domain/models.go and amplify/data/resource.ts.
export type CaseStatus = "RECEIVED" | "ANALYZING" | "READY_FOR_REVIEW" | "CLOSED" | "REJECTED_SECURITY";
export type LegalType = "PETICION" | "QUEJA" | "RECLAMO" | "RECURSO";

export interface Tenant {
  id: string;
  companyName: string;
  nitOrTaxId: string;
  plan: "TRIAL" | "PAYG";
  creditsBalance: number;
  totalProcessed: number;
  mcpEndpointUrl: string;
  autoTopUpEnabled: boolean;
  createdAt: string;
}

export interface DepartmentArea {
  id: string;
  tenantId: string;
  name: string;
  kind: "BILLING" | "MAINTENANCE" | "LEGAL" | "GENERAL";
  specialistName: string;
  specialistEmail: string;
  slaBusinessDays: number;
}

export interface AreaWeight {
  areaId: string;
  area: string;
  weight: number;
}

export interface PqrCase {
  id: string;
  tenantId: string;
  radicadoNumber: string;
  status: CaseStatus;
  legalType?: LegalType;
  remitterName: string;
  remitterEmail: string;
  customerRef?: string;
  subject: string;
  rawBody: string;
  attachmentKeys: string[];
  primaryAreaId?: string;
  areaRouting: AreaWeight[] | null;
  slaDeadline?: string;
  slaBusinessDays?: number;
  businessDaysRemaining: number;
  aiSummary?: string;
  draftResponse?: string;
  finalResponse?: string;
  securityFlags: string[];
  closedBy?: string;
  auditReportKey?: string;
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
  transactionType: "TRIAL_GRANT" | "PQR_CONSUMPTION" | "TOPUP_SIMULATED";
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
  to: string[];
  subject: string;
  text: string;
  kind: "REMITTER_RESPONSE" | "SPECIALIST_AUDIT";
  messageId: string;
  sentAt: string;
  transport: string;
}
