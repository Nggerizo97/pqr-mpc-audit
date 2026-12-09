// Package domain holds the shared data model for pqr-mcp-audit. Field names and
// JSON tags mirror the Amplify Data schema (amplify/data/resource.ts) so the
// same items can be written by the Go Lambdas and read through AppSync.
package domain

import (
	"encoding/json"
	"time"
)

// Plan is the commercial plan of a tenant.
type Plan string

const (
	PlanTrial Plan = "TRIAL"
	PlanPAYG  Plan = "PAYG"
)

// TrialCredits granted to every new tenant at sign-up.
const TrialCredits = 5

// CaseStatus is the lifecycle state of a PQR.
type CaseStatus string

const (
	StatusReceived         CaseStatus = "RECEIVED"
	StatusAnalyzing        CaseStatus = "ANALYZING"
	StatusReadyForReview   CaseStatus = "READY_FOR_REVIEW"
	StatusClosed           CaseStatus = "CLOSED"
	StatusRejectedSecurity CaseStatus = "REJECTED_SECURITY"
)

// LegalType is the legal nature of the request under Colombian law
// (Ley 1755 de 2015, Ley 142 de 1994).
type LegalType string

const (
	LegalPeticion LegalType = "PETICION"
	LegalQueja    LegalType = "QUEJA"
	LegalReclamo  LegalType = "RECLAMO"
	LegalRecurso  LegalType = "RECURSO"
)

// ValidLegalType reports whether t is one of the four supported types.
func ValidLegalType(t LegalType) bool {
	switch t {
	case LegalPeticion, LegalQueja, LegalReclamo, LegalRecurso:
		return true
	}
	return false
}

// Tenant is a client company of the SaaS.
type Tenant struct {
	ID string `json:"id" dynamodbav:"id"`
	// OwnerID duplicates ID as the Amplify Data owner field (tenantId).
	OwnerID          string    `json:"-" dynamodbav:"tenantId,omitempty"`
	CompanyName      string    `json:"companyName" dynamodbav:"companyName"`
	NitOrTaxID       string    `json:"nitOrTaxId" dynamodbav:"nitOrTaxId"`
	Plan             Plan      `json:"plan" dynamodbav:"plan"`
	CreditsBalance   int       `json:"creditsBalance" dynamodbav:"creditsBalance"`
	TotalProcessed   int       `json:"totalProcessed" dynamodbav:"totalProcessed"`
	McpEndpointURL   string    `json:"mcpEndpointUrl" dynamodbav:"mcpEndpointUrl"`
	AutoTopUpEnabled bool      `json:"autoTopUpEnabled" dynamodbav:"autoTopUpEnabled"`
	CreatedAt        time.Time `json:"createdAt" dynamodbav:"createdAt"`
}

// ApiKey is a webhook credential. Only the SHA-256 hash of the raw key is stored.
type ApiKey struct {
	ID         string     `json:"id" dynamodbav:"id"`
	TenantID   string     `json:"tenantId" dynamodbav:"tenantId"`
	KeyPrefix  string     `json:"keyPrefix" dynamodbav:"keyPrefix"`
	KeyHash    string     `json:"-" dynamodbav:"keyHash"`
	Label      string     `json:"label" dynamodbav:"label"`
	IsActive   bool       `json:"isActive" dynamodbav:"isActive"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty" dynamodbav:"lastUsedAt,omitempty"`
	CreatedAt  time.Time  `json:"createdAt" dynamodbav:"createdAt"`
}

// DepartmentArea is an internal department a PQR can be routed to.
type DepartmentArea struct {
	ID              string `json:"id" dynamodbav:"id"`
	TenantID        string `json:"tenantId" dynamodbav:"tenantId"`
	Name            string `json:"name" dynamodbav:"name"`
	Kind            string `json:"kind" dynamodbav:"kind"` // BILLING | MAINTENANCE | LEGAL | GENERAL
	SpecialistName  string `json:"specialistName" dynamodbav:"specialistName"`
	SpecialistEmail string `json:"specialistEmail" dynamodbav:"specialistEmail"`
	SlaBusinessDays int    `json:"slaBusinessDays" dynamodbav:"slaBusinessDays"`
}

// Area kinds used by the router to pick MCP tools deterministically.
const (
	AreaBilling     = "BILLING"
	AreaMaintenance = "MAINTENANCE"
	AreaLegal       = "LEGAL"
	AreaGeneral     = "GENERAL"
)

// AreaWeight is one entry of the weighted multi-department routing.
type AreaWeight struct {
	AreaID string `json:"areaId"`
	Area   string `json:"area"`
	Weight int    `json:"weight"`
}

// PqrCase is one Petición, Queja, Reclamo or Recurso.
type PqrCase struct {
	ID                    string       `json:"id" dynamodbav:"id"`
	TenantID              string       `json:"tenantId" dynamodbav:"tenantId"`
	RadicadoNumber        string       `json:"radicadoNumber" dynamodbav:"radicadoNumber"`
	Status                CaseStatus   `json:"status" dynamodbav:"status"`
	LegalType             LegalType    `json:"legalType,omitempty" dynamodbav:"legalType,omitempty"`
	RemitterName          string       `json:"remitterName" dynamodbav:"remitterName"`
	RemitterEmail         string       `json:"remitterEmail" dynamodbav:"remitterEmail"`
	CustomerRef           string       `json:"customerRef,omitempty" dynamodbav:"customerRef,omitempty"`
	Subject               string       `json:"subject" dynamodbav:"subject"`
	RawBody               string       `json:"rawBody" dynamodbav:"rawBody"`
	AttachmentKeys        []string     `json:"attachmentKeys" dynamodbav:"attachmentKeys,omitempty"`
	PrimaryAreaID         string       `json:"primaryAreaId,omitempty" dynamodbav:"primaryAreaId,omitempty"`
	AreaRouting           []AreaWeight `json:"areaRouting" dynamodbav:"-"`
	AreaRoutingJSON       string       `json:"-" dynamodbav:"areaRoutingJson,omitempty"`
	SlaDeadline           *time.Time   `json:"slaDeadline,omitempty" dynamodbav:"slaDeadline,omitempty"`
	SlaBusinessDays       int          `json:"slaBusinessDays,omitempty" dynamodbav:"slaBusinessDays,omitempty"`
	BusinessDaysRemaining int          `json:"businessDaysRemaining" dynamodbav:"businessDaysRemaining"`
	AiSummary             string       `json:"aiSummary,omitempty" dynamodbav:"aiSummary,omitempty"`
	DraftResponse         string       `json:"draftResponse,omitempty" dynamodbav:"draftResponse,omitempty"`
	FinalResponse         string       `json:"finalResponse,omitempty" dynamodbav:"finalResponse,omitempty"`
	SecurityFlags         []string     `json:"securityFlags" dynamodbav:"securityFlags,omitempty"`
	ClosedBy              string       `json:"closedBy,omitempty" dynamodbav:"closedBy,omitempty"`
	AuditReportKey        string       `json:"auditReportKey,omitempty" dynamodbav:"auditReportKey,omitempty"`
	CreatedAt             time.Time    `json:"createdAt" dynamodbav:"createdAt"`
	ClosedAt              *time.Time   `json:"closedAt,omitempty" dynamodbav:"closedAt,omitempty"`
}

// TraceStatus is the outcome of one MCP tool call.
type TraceStatus string

const (
	TraceSuccess TraceStatus = "SUCCESS"
	TraceError   TraceStatus = "ERROR"
)

// McpTraceLog records one MCP tool invocation made while investigating a case.
type McpTraceLog struct {
	ID            string      `json:"id" dynamodbav:"id"`
	PqrCaseID     string      `json:"pqrCaseId" dynamodbav:"pqrCaseId"`
	TenantID      string      `json:"tenantId" dynamodbav:"tenantId"`
	StepOrder     int         `json:"stepOrder" dynamodbav:"stepOrder"`
	ToolName      string      `json:"toolName" dynamodbav:"toolName"`
	InputPayload  string      `json:"inputPayload" dynamodbav:"inputPayload"`
	OutputPayload string      `json:"outputPayload" dynamodbav:"outputPayload"`
	LatencyMs     int64       `json:"latencyMs" dynamodbav:"latencyMs"`
	Status        TraceStatus `json:"status" dynamodbav:"status"`
	Timestamp     time.Time   `json:"timestamp" dynamodbav:"timestamp"`
}

// TransactionType classifies a BillingLedger entry.
type TransactionType string

const (
	TxTrialGrant     TransactionType = "TRIAL_GRANT"
	TxPqrConsumption TransactionType = "PQR_CONSUMPTION"
	TxTopUpSimulated TransactionType = "TOPUP_SIMULATED"
)

// BillingEntry is one immutable row of the credit ledger.
type BillingEntry struct {
	ID              string          `json:"id" dynamodbav:"id"`
	TenantID        string          `json:"tenantId" dynamodbav:"tenantId"`
	PqrCaseID       string          `json:"pqrCaseId,omitempty" dynamodbav:"pqrCaseId,omitempty"`
	TransactionType TransactionType `json:"transactionType" dynamodbav:"transactionType"`
	CreditsDelta    int             `json:"creditsDelta" dynamodbav:"creditsDelta"`
	BalanceAfter    int             `json:"balanceAfter" dynamodbav:"balanceAfter"`
	AmountUSD       float64         `json:"amountUsd" dynamodbav:"amountUsd"`
	ReferenceCode   string          `json:"referenceCode" dynamodbav:"referenceCode"`
	CreatedAt       time.Time       `json:"createdAt" dynamodbav:"createdAt"`
}

// Attachment is an uploaded file as received by the ingest webhook.
type Attachment struct {
	Filename      string `json:"filename"`
	ContentType   string `json:"contentType"`
	ContentBase64 string `json:"contentBase64"`
}

// IngestRequest is the body of POST /v1/pqr/ingest.
type IngestRequest struct {
	RemitterName  string       `json:"remitterName"`
	RemitterEmail string       `json:"remitterEmail"`
	CustomerRef   string       `json:"customerRef"`
	Subject       string       `json:"subject"`
	Body          string       `json:"body"`
	Attachments   []Attachment `json:"attachments"`
}

// SyncRoutingJSON copies AreaRouting into the AWSJSON string field persisted in DynamoDB.
func (c *PqrCase) SyncRoutingJSON() {
	if len(c.AreaRouting) == 0 {
		c.AreaRoutingJSON = ""
		return
	}
	b, _ := json.Marshal(c.AreaRouting)
	c.AreaRoutingJSON = string(b)
}

// LoadRoutingJSON restores AreaRouting from the persisted AWSJSON string.
func (c *PqrCase) LoadRoutingJSON() {
	if c.AreaRoutingJSON != "" && len(c.AreaRouting) == 0 {
		_ = json.Unmarshal([]byte(c.AreaRoutingJSON), &c.AreaRouting)
	}
	if c.AttachmentKeys == nil {
		c.AttachmentKeys = []string{}
	}
	if c.SecurityFlags == nil {
		c.SecurityFlags = []string{}
	}
}
