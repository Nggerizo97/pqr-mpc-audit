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
	// StatusRejectedIrrelevant: the classifier found no customer request in the
	// content (meme, selfie, blank scan, spam). Hidden from specialist queues.
	StatusRejectedIrrelevant CaseStatus = "REJECTED_IRRELEVANT"
	// StatusAwaitingInfo: a human asked the petitioner to complete the request
	// (Ley 1755/2015 art. 17). The legal term is paused until the information arrives.
	StatusAwaitingInfo CaseStatus = "AWAITING_INFO"
	// StatusWithdrawn: closed by a human for desistimiento tácito after the
	// petitioner did not complete the request within one month (art. 17).
	StatusWithdrawn CaseStatus = "WITHDRAWN"
	// StatusProposedResolution: a specialist approved the response and it was sent.
	// The legal SLA clock is paused and the petitioner has a conformity window of
	// ConformityWindowBusinessDays to confirm or object before the case closes.
	StatusProposedResolution CaseStatus = "PROPOSED_RESOLUTION"
	// StatusObjected: the petitioner disagreed within the window. Final closure is
	// blocked until a second-level review issues a motivated supplemental response.
	StatusObjected CaseStatus = "OBJECTED"
	// StatusClosedConfirmed: closed because the petitioner confirmed satisfaction,
	// or because a second review issued its supplemental response (ClosureReason says which).
	StatusClosedConfirmed CaseStatus = "CLOSED_CONFIRMED"
	// StatusClosedExpired: the conformity window ended without an objection.
	StatusClosedExpired CaseStatus = "CLOSED_EXPIRED"
)

// ConformityWindowBusinessDays is how long the petitioner has to confirm or
// object to a proposed resolution before it closes on its own.
const ConformityWindowBusinessDays = 5

// Closure reasons (PqrCase.ClosureReason).
const (
	ClosureCitizenConfirmed = "CITIZEN_CONFIRMED"
	ClosureWindowExpired    = "WINDOW_EXPIRED"
	ClosureSecondReview     = "SECOND_REVIEW"
)

// IsFinal reports whether a status is a terminal (closed) state.
func (s CaseStatus) IsFinal() bool {
	switch s {
	case StatusClosed, StatusClosedConfirmed, StatusClosedExpired, StatusWithdrawn, StatusRejectedSecurity, StatusRejectedIrrelevant:
		return true
	}
	return false
}

// ResponseIssued reports whether the petitioner was (or is being) sent a response
// in this status, so the response emails apply.
func (s CaseStatus) ResponseIssued() bool {
	switch s {
	case StatusClosed, StatusProposedResolution, StatusObjected, StatusClosedConfirmed, StatusClosedExpired:
		return true
	}
	return false
}

// transitions is the case state machine. Final closure (CLOSED_*) is reachable
// only from PROPOSED_RESOLUTION (confirmation or expired window) or from
// OBJECTED once the second review is completed (see ClosureAllowed).
var transitions = map[CaseStatus][]CaseStatus{
	StatusReceived:           {StatusAnalyzing, StatusRejectedSecurity},
	StatusAnalyzing:          {StatusReadyForReview, StatusRejectedSecurity, StatusRejectedIrrelevant},
	StatusReadyForReview:     {StatusProposedResolution, StatusAwaitingInfo},
	StatusAwaitingInfo:       {StatusReadyForReview, StatusWithdrawn},
	StatusProposedResolution: {StatusObjected, StatusClosedConfirmed, StatusClosedExpired},
	StatusObjected:           {StatusClosedConfirmed},
}

// CanTransition reports whether the state machine allows from -> to.
func CanTransition(from, to CaseStatus) bool {
	for _, s := range transitions[from] {
		if s == to {
			return true
		}
	}
	return false
}

// Notice kinds: emails to the petitioner other than the final response.
const (
	NoticeReceipt       = "RECEIPT"       // constancia de radicación, after classification
	NoticeClarification = "CLARIFICATION" // request to complete the petition (art. 17)
	NoticeWithdrawn     = "WITHDRAWN"     // closure for desistimiento tácito
	// NoticeObjectionAlert goes to the routed department, not the petitioner:
	// the petitioner objected to the proposed resolution.
	NoticeObjectionAlert = "OBJECTION_ALERT"
	// NoticeSmsFallbackReady records that an E.164 petitioner phone is on file when email
	// bounces/fails (or in a demo workspace), without invoking live SNS/Pinpoint SMS.
	NoticeSmsFallbackReady = "SMS_FALLBACK_READY"
)

// ObjectionReview is the automated comparison of an objection against the
// response it disputes, prepared for the second-level reviewer.
type ObjectionReview struct {
	UnresolvedPoints []string  `json:"unresolvedPoints" dynamodbav:"unresolvedPoints"`
	Summary          string    `json:"summary" dynamodbav:"summary"`
	Source           string    `json:"source" dynamodbav:"source"` // bedrock:<model> | heuristic
	GeneratedAt      time.Time `json:"generatedAt" dynamodbav:"generatedAt"`
	ForReopenCount   int       `json:"forReopenCount" dynamodbav:"forReopenCount"`
}

// IssuedResponse is a response sent to the petitioner, kept when a second
// review replaces it.
type IssuedResponse struct {
	Kind     string    `json:"kind" dynamodbav:"kind"` // PROPOSED | SUPPLEMENTAL
	Text     string    `json:"text" dynamodbav:"text"`
	IssuedAt time.Time `json:"issuedAt" dynamodbav:"issuedAt"`
	IssuedBy string    `json:"issuedBy" dynamodbav:"issuedBy"`
}

// CaseNotice records one email to the petitioner. Never holds an address.
type CaseNotice struct {
	Kind   string    `json:"kind" dynamodbav:"kind"`
	Status string    `json:"status" dynamodbav:"status"` // SENT | FAILED | SKIPPED_NO_EMAIL
	At     time.Time `json:"at" dynamodbav:"at"`
	Detail string    `json:"detail,omitempty" dynamodbav:"detail,omitempty"`
}

// ClarificationRound is one request to complete the petition (art. 17).
type ClarificationRound struct {
	Message        string     `json:"message" dynamodbav:"message"`
	RequestedAt    time.Time  `json:"requestedAt" dynamodbav:"requestedAt"`
	RequestedBy    string     `json:"requestedBy" dynamodbav:"requestedBy"` // masked email
	RespondBy      time.Time  `json:"respondBy" dynamodbav:"respondBy"`     // one month after the request
	PausedDaysLeft int        `json:"pausedDaysLeft" dynamodbav:"pausedDaysLeft"`
	ReceivedAt     *time.Time `json:"receivedAt,omitempty" dynamodbav:"receivedAt,omitempty"`
	ReceivedBy     string     `json:"receivedBy,omitempty" dynamodbav:"receivedBy,omitempty"`
}

// LegalType is the legal nature of the request under Colombian law
// (Ley 1755 de 2015, Ley 142 de 1994).
type LegalType string

const (
	LegalPeticion           LegalType = "PETICION"
	LegalPeticionDocumentos LegalType = "PETICION_DOCUMENTOS"
	LegalConsulta           LegalType = "CONSULTA"
	LegalQueja              LegalType = "QUEJA"
	LegalReclamo            LegalType = "RECLAMO"
	LegalRecurso            LegalType = "RECURSO"
)

// ValidLegalType reports whether t is one of the supported statutory types.
func ValidLegalType(t LegalType) bool {
	switch t {
	case LegalPeticion, LegalPeticionDocumentos, LegalConsulta, LegalQueja, LegalReclamo, LegalRecurso:
		return true
	}
	return false
}

// Tenant is a client company of the SaaS.
type Tenant struct {
	ID string `json:"id" dynamodbav:"id"`
	// OwnerID duplicates ID as the Amplify Data owner field (tenantId).
	OwnerID        string `json:"-" dynamodbav:"tenantId,omitempty"`
	CompanyName    string `json:"companyName" dynamodbav:"companyName"`
	NitOrTaxID     string `json:"nitOrTaxId" dynamodbav:"nitOrTaxId"`
	NitKey         string `json:"nitKey" dynamodbav:"nitKey"` // digits-only NIT, unique across tenants
	Plan           Plan   `json:"plan" dynamodbav:"plan"`
	CreditsBalance int    `json:"creditsBalance" dynamodbav:"creditsBalance"`
	TotalProcessed int    `json:"totalProcessed" dynamodbav:"totalProcessed"`
	// McpEndpointEnc is the tenant MCP URL encrypted at rest (enc:v1...);
	// McpEndpointMasked is the only form ever shown in the console.
	McpEndpointEnc    string `json:"mcpEndpointEnc" dynamodbav:"mcpEndpointUrl,omitempty"`
	McpEndpointMasked string `json:"mcpEndpointMasked" dynamodbav:"mcpEndpointUrlMasked,omitempty"`
	AutoTopUpEnabled  bool   `json:"autoTopUpEnabled" dynamodbav:"autoTopUpEnabled"`
	// AccountStatus is ACTIVE (empty for older records), CANCELED (read-only
	// history, no ingestion) or DELETING (purge in progress).
	AccountStatus string    `json:"accountStatus,omitempty" dynamodbav:"accountStatus,omitempty"`
	CreatedAt     time.Time `json:"createdAt" dynamodbav:"createdAt"`
}

// Account lifecycle states.
const (
	AccountActive   = "ACTIVE"
	AccountCanceled = "CANCELED"
	AccountDeleting = "DELETING"
)

// Status returns the effective account status.
func (t Tenant) Status() string {
	if t.AccountStatus == "" {
		return AccountActive
	}
	return t.AccountStatus
}

// Role is a user's permission level inside a tenant.
type Role string

const (
	// RoleAdmin manages API keys, MCP, billing, team and audit logs.
	RoleAdmin Role = "ADMIN"
	// RoleSpecialist sees and approves only PQRs routed to their area.
	RoleSpecialist Role = "SPECIALIST"
)

// UserAccount is an individual employee of a tenant. Email and name are
// encrypted at rest; EmailIndex is an HMAC-SHA3-512 blind index for sign-in.
type UserAccount struct {
	ID             string     `json:"id" dynamodbav:"id"`
	TenantID       string     `json:"tenantId" dynamodbav:"tenantId"`
	Role           Role       `json:"role" dynamodbav:"role"`
	AreaID         string     `json:"areaId,omitempty" dynamodbav:"areaId,omitempty"`
	EmailEnc       string     `json:"emailEnc" dynamodbav:"email"`
	EmailMasked    string     `json:"emailMasked" dynamodbav:"emailMasked"`
	EmailIndex     string     `json:"emailIndex" dynamodbav:"emailIndex"`
	FullNameEnc    string     `json:"fullNameEnc" dynamodbav:"fullName"`
	FullNameMasked string     `json:"fullNameMasked" dynamodbav:"fullNameMasked"`
	PasswordHash   string     `json:"passwordHash,omitempty" dynamodbav:"passwordHash,omitempty"` // local mode only; Cognito holds it in AWS
	IsActive       bool       `json:"isActive" dynamodbav:"isActive"`
	CreatedAt      time.Time  `json:"createdAt" dynamodbav:"createdAt"`
	LastLoginAt    *time.Time `json:"lastLoginAt,omitempty" dynamodbav:"lastLoginAt,omitempty"`
}

// AuditAction enumerates the sensitive actions recorded in SecurityAuditLog.
type AuditAction string

const (
	AuditUserLogin              AuditAction = "USER_LOGIN"
	AuditWorkspaceCreated       AuditAction = "WORKSPACE_CREATED"
	AuditUserInvited            AuditAction = "USER_INVITED"
	AuditUserDeactivated        AuditAction = "USER_DEACTIVATED"
	AuditApiKeyMinted           AuditAction = "API_KEY_MINTED"
	AuditApiKeyRevoked          AuditAction = "API_KEY_REVOKED"
	AuditMcpURLUpdated          AuditAction = "MCP_URL_UPDATED"
	AuditAreaChanged            AuditAction = "AREA_CHANGED"
	AuditPqrApproved            AuditAction = "PQR_APPROVED"
	AuditCreditsToppedUp        AuditAction = "CREDITS_TOPPED_UP"
	AuditServiceCanceled        AuditAction = "SERVICE_CANCELED"
	AuditAccountDeleted         AuditAction = "ACCOUNT_DELETED"
	AuditPasswordReset          AuditAction = "PASSWORD_RESET"
	AuditClarificationRequested AuditAction = "CLARIFICATION_REQUESTED"
	AuditClarificationReceived  AuditAction = "CLARIFICATION_RECEIVED"
	AuditCaseWithdrawn          AuditAction = "CASE_WITHDRAWN"
	AuditCitizenConfirmed       AuditAction = "CITIZEN_CONFIRMED"
	AuditCitizenObjected        AuditAction = "CITIZEN_OBJECTED"
	AuditSecondReviewCompleted  AuditAction = "SECOND_REVIEW_COMPLETED"
	AuditConformityExpired      AuditAction = "CONFORMITY_EXPIRED"
	// Amazon SES reported a delivery problem after accepting an email (actor: "Amazon SES").
	AuditEmailBounced   AuditAction = "EMAIL_BOUNCED"
	AuditEmailComplaint AuditAction = "EMAIL_COMPLAINT"
	// Break-glass decryption of petitioner email/phone after delivery failure or admin justification.
	AuditContactRevealed AuditAction = "CONTACT_REVEALED"
)

// PurgeReport summarizes a tenant purge (counts only, no identifiers).
type PurgeReport struct {
	ApiKeys           int      `json:"apiKeysDeleted"`
	Areas             int      `json:"areasDeleted"`
	Cases             int      `json:"casesDeleted"`
	Traces            int      `json:"mcpTracesDeleted"`
	Users             int      `json:"usersDeleted"`
	LedgerAnonymized  int      `json:"ledgerEntriesAnonymized"`
	AuditAnonymized   int      `json:"auditEntriesAnonymized"`
	StorageObjects    int      `json:"storageObjectsDeleted"`
	IdentitiesDeleted int      `json:"identityLoginsDeleted"`
	Warnings          []string `json:"warnings"`
}

// SecurityAuditLog is an append-only record of a sensitive action.
type SecurityAuditLog struct {
	ID               string      `json:"id" dynamodbav:"id"`
	TenantID         string      `json:"tenantId" dynamodbav:"tenantId"`
	ActorUserID      string      `json:"actorUserId" dynamodbav:"actorUserId"`
	ActorMaskedEmail string      `json:"actorMaskedEmail" dynamodbav:"actorMaskedEmail"`
	Action           AuditAction `json:"action" dynamodbav:"action"`
	TargetResourceID string      `json:"targetResourceId" dynamodbav:"targetResourceId"`
	IPOrSource       string      `json:"ipOrSource" dynamodbav:"ipOrSource"`
	Reason           string      `json:"reason,omitempty" dynamodbav:"reason,omitempty"`
	Timestamp        time.Time   `json:"timestamp" dynamodbav:"timestamp"`
}

// ApiKey is a webhook credential. Only the SHA-256 hash of the raw key is stored.
type ApiKey struct {
	ID         string     `json:"id" dynamodbav:"id"`
	TenantID   string     `json:"tenantId" dynamodbav:"tenantId"`
	KeyPrefix  string     `json:"keyPrefix" dynamodbav:"keyPrefix"`
	KeyHash    string     `json:"keyHash" dynamodbav:"keyHash"` // HMAC-SHA3-512, never the raw key
	Label      string     `json:"label" dynamodbav:"label"`
	IsActive   bool       `json:"isActive" dynamodbav:"isActive"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty" dynamodbav:"lastUsedAt,omitempty"`
	CreatedAt  time.Time  `json:"createdAt" dynamodbav:"createdAt"`
}

// DepartmentArea is an internal department a PQR can be routed to.
type DepartmentArea struct {
	ID                    string `json:"id" dynamodbav:"id"`
	TenantID              string `json:"tenantId" dynamodbav:"tenantId"`
	Name                  string `json:"name" dynamodbav:"name"`
	Kind                  string `json:"kind" dynamodbav:"kind"` // BILLING | MAINTENANCE | LEGAL | GENERAL
	SpecialistName        string `json:"specialistName" dynamodbav:"specialistName"`
	SpecialistEmailEnc    string `json:"specialistEmailEnc" dynamodbav:"specialistEmail"`
	SpecialistEmailMasked string `json:"specialistEmailMasked" dynamodbav:"specialistEmailMasked"`
	SlaBusinessDays       int    `json:"slaBusinessDays" dynamodbav:"slaBusinessDays"`
	// DisabledKpis lists the catalog KPIs (kpi.Catalog) this department hides.
	// Stored as the exclusions so records written before KPIs existed (no
	// attribute) keep every KPI active.
	DisabledKpis []string `json:"disabledKpis,omitempty" dynamodbav:"disabledKpis,omitempty"`
	// RetiredAt marks a department removed from the console. Only its id, name
	// and kind are kept so historical KPIs can still name it; ListAreas hides it.
	RetiredAt *time.Time `json:"retiredAt,omitempty" dynamodbav:"retiredAt,omitempty"`
}

// Retired is the record left when a department is removed: its contact data
// is dropped, its name and kind stay for history.
func (a DepartmentArea) Retired(at time.Time) DepartmentArea {
	return DepartmentArea{ID: a.ID, TenantID: a.TenantID, Name: a.Name, Kind: a.Kind, RetiredAt: &at}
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
	ID                    string               `json:"id" dynamodbav:"id"`
	TenantID              string               `json:"tenantId" dynamodbav:"tenantId"`
	RadicadoNumber        string               `json:"radicadoNumber" dynamodbav:"radicadoNumber"`
	Status                CaseStatus           `json:"status" dynamodbav:"status"`
	LegalType             LegalType            `json:"legalType,omitempty" dynamodbav:"legalType,omitempty"`
	RemitterNameEnc       string               `json:"remitterNameEnc" dynamodbav:"remitterName"`
	RemitterNameMasked    string               `json:"remitterNameMasked" dynamodbav:"remitterNameMasked"`
	RemitterEmailEnc      string               `json:"remitterEmailEnc" dynamodbav:"remitterEmail"`
	RemitterEmailMasked   string               `json:"remitterEmailMasked" dynamodbav:"remitterEmailMasked"`
	RemitterPhoneEnc      string               `json:"remitterPhoneEnc,omitempty" dynamodbav:"remitterPhone,omitempty"`
	RemitterPhoneMasked   string               `json:"remitterPhoneMasked,omitempty" dynamodbav:"remitterPhoneMasked,omitempty"`
	CustomerRef           string               `json:"customerRef,omitempty" dynamodbav:"customerRef,omitempty"`
	SourceChannel         string               `json:"sourceChannel,omitempty" dynamodbav:"sourceChannel,omitempty"`   // webhook | document-upload | test-console
	SourceUploadID        string               `json:"sourceUploadId,omitempty" dynamodbav:"sourceUploadId,omitempty"` // S3 inbox upload id
	SourceFormat          string               `json:"sourceFormat,omitempty" dynamodbav:"sourceFormat,omitempty"`     // pdf | docx | xlsx | txt
	Subject               string               `json:"subject" dynamodbav:"subject"`
	RawBody               string               `json:"rawBody" dynamodbav:"rawBody"`
	AttachmentKeys        []string             `json:"attachmentKeys" dynamodbav:"attachmentKeys,omitempty"`
	PrimaryAreaID         string               `json:"primaryAreaId,omitempty" dynamodbav:"primaryAreaId,omitempty"`
	AreaRouting           []AreaWeight         `json:"areaRouting" dynamodbav:"-"`
	AreaRoutingJSON       string               `json:"-" dynamodbav:"areaRoutingJson,omitempty"`
	SlaDeadline           *time.Time           `json:"slaDeadline,omitempty" dynamodbav:"slaDeadline,omitempty"`
	SlaBusinessDays       int                  `json:"slaBusinessDays,omitempty" dynamodbav:"slaBusinessDays,omitempty"`
	BusinessDaysRemaining int                  `json:"businessDaysRemaining" dynamodbav:"businessDaysRemaining"`
	AiSummary             string               `json:"aiSummary,omitempty" dynamodbav:"aiSummary,omitempty"`
	DraftResponse         string               `json:"draftResponse,omitempty" dynamodbav:"draftResponse,omitempty"`
	FinalResponse         string               `json:"finalResponse,omitempty" dynamodbav:"finalResponse,omitempty"`
	SecurityFlags         []string             `json:"securityFlags" dynamodbav:"securityFlags,omitempty"`
	ClosedByUserID        string               `json:"closedByUserId,omitempty" dynamodbav:"closedByUserId,omitempty"`
	ClosedByLabel         string               `json:"closedByLabel,omitempty" dynamodbav:"closedByLabel,omitempty"`
	AuditReportKey        string               `json:"auditReportKey,omitempty" dynamodbav:"auditReportKey,omitempty"`
	NotificationStatus    string               `json:"notificationStatus,omitempty" dynamodbav:"notificationStatus,omitempty"` // QUEUED | SENT | PARTIAL | FAILED
	NotifiedAt            *time.Time           `json:"notifiedAt,omitempty" dynamodbav:"notifiedAt,omitempty"`
	Notices               []CaseNotice         `json:"notices" dynamodbav:"notices,omitempty"`
	Clarifications        []ClarificationRound `json:"clarifications" dynamodbav:"clarifications,omitempty"`
	// IsAnonymous: the petitioner withheld their identity (Ley 1755/2015 art. 16 núm. 2, C-951/2014) or
	// gave no email. No placeholder address is ever stored; the petitioner follows the
	// case on the public lookup portal with RadicadoNumber + LookupPin.
	IsAnonymous bool `json:"isAnonymous" dynamodbav:"isAnonymous,omitempty"`
	// LookupPin is the 6-character public lookup PIN; LookupKey is the keyed hash of
	// radicado+PIN that indexes the case for the public portal (LOOKUP#<key> marker).
	LookupPin string `json:"lookupPin,omitempty" dynamodbav:"lookupPin,omitempty"`
	LookupKey string `json:"lookupKey,omitempty" dynamodbav:"lookupKey,omitempty"`
	// Conformity window (PROPOSED_RESOLUTION) and objection handling.
	ProposedAt            *time.Time       `json:"proposedAt,omitempty" dynamodbav:"proposedAt,omitempty"`
	ConformityDeadline    *time.Time       `json:"conformityDeadline,omitempty" dynamodbav:"conformityDeadline,omitempty"`
	ReopenCount           int              `json:"reopenCount" dynamodbav:"reopenCount,omitempty"`
	ObjectionReason       string           `json:"objectionReason,omitempty" dynamodbav:"objectionReason,omitempty"`
	ObjectedAt            *time.Time       `json:"objectedAt,omitempty" dynamodbav:"objectedAt,omitempty"`
	SecondReviewCompleted bool             `json:"secondReviewCompleted" dynamodbav:"secondReviewCompleted,omitempty"`
	ObjectionReview       *ObjectionReview `json:"objectionReview,omitempty" dynamodbav:"objectionReview,omitempty"`
	PriorResponses        []IssuedResponse `json:"priorResponses" dynamodbav:"priorResponses,omitempty"`
	ClosureReason         string           `json:"closureReason,omitempty" dynamodbav:"closureReason,omitempty"`
	// PiiRedactions counts the identifiers (emails, phones, national IDs, account and
	// card numbers) masked by privacy.SanitizePII before the text reached the AI.
	// A count only: it feeds the pii_redaction_events KPI and holds no personal data.
	PiiRedactions int `json:"piiRedactions,omitempty" dynamodbav:"piiRedactions,omitempty"`
	// SlaAlertsSent holds the SLA reminder thresholds already claimed for this case
	// (WARNING_3D, URGENT_1D, OVERDUE; "R<n>_" prefix for objection round n). A
	// string set, so pqr-sla-alerter can claim a threshold atomically (ADD + contains).
	SlaAlertsSent []string `json:"slaAlertsSent,omitempty" dynamodbav:"slaAlertsSent,stringset,omitempty"`
	// ExpiresAt is the DynamoDB TTL (Unix epoch seconds): set when the case reaches a
	// terminal state, CASE_RETENTION_DAYS later; DynamoDB then deletes the item.
	ExpiresAt int64 `json:"expiresAt,omitempty" dynamodbav:"expiresAt,omitempty"`
	// Version is bumped on every save; UpdatePqrCase only writes over the version it read
	// (optimistic locking), so concurrent writers cannot silently drop each other's changes.
	Version   int        `json:"-" dynamodbav:"version"`
	CreatedAt time.Time  `json:"createdAt" dynamodbav:"createdAt"`
	ClosedAt  *time.Time `json:"closedAt,omitempty" dynamodbav:"closedAt,omitempty"`
}

// CaseFacts is the PII-free projection of a case that the KPI engine reads. In
// DynamoDB it is served by the byTenantKpi index, which projects only these
// attributes, so aggregating thousands of cases reads a few hundred bytes per
// case instead of the full item (body, responses, notices).
type CaseFacts struct {
	ID                    string     `dynamodbav:"id"`
	Status                CaseStatus `dynamodbav:"status"`
	LegalType             LegalType  `dynamodbav:"legalType,omitempty"`
	PrimaryAreaID         string     `dynamodbav:"primaryAreaId,omitempty"`
	IsAnonymous           bool       `dynamodbav:"isAnonymous,omitempty"`
	CreatedAt             time.Time  `dynamodbav:"createdAt"`
	SlaDeadline           *time.Time `dynamodbav:"slaDeadline,omitempty"`
	ProposedAt            *time.Time `dynamodbav:"proposedAt,omitempty"`
	ConformityDeadline    *time.Time `dynamodbav:"conformityDeadline,omitempty"`
	ClosedAt              *time.Time `dynamodbav:"closedAt,omitempty"`
	ReopenCount           int        `dynamodbav:"reopenCount,omitempty"`
	SecondReviewCompleted bool       `dynamodbav:"secondReviewCompleted,omitempty"`
	PiiRedactions         int        `dynamodbav:"piiRedactions,omitempty"`
}

// CaseFactsAttributes are the DynamoDB attribute names of CaseFacts (the
// byTenantKpi projection, besides the id and tenantId keys).
var CaseFactsAttributes = []string{
	"status", "legalType", "primaryAreaId", "isAnonymous", "createdAt", "slaDeadline", "proposedAt",
	"conformityDeadline", "closedAt", "reopenCount", "secondReviewCompleted", "piiRedactions",
}

// SlaCandidate is the projection pqr-sla-alerter reads to decide reminders (no PII).
type SlaCandidate struct {
	ID             string     `dynamodbav:"id"`
	TenantID       string     `dynamodbav:"tenantId"`
	RadicadoNumber string     `dynamodbav:"radicadoNumber"`
	Status         CaseStatus `dynamodbav:"status"`
	LegalType      LegalType  `dynamodbav:"legalType,omitempty"`
	PrimaryAreaID  string     `dynamodbav:"primaryAreaId,omitempty"`
	CreatedAt      time.Time  `dynamodbav:"createdAt"`
	SlaDeadline    *time.Time `dynamodbav:"slaDeadline,omitempty"`
	ObjectedAt     *time.Time `dynamodbav:"objectedAt,omitempty"`
	ReopenCount    int        `dynamodbav:"reopenCount,omitempty"`
	SlaAlertsSent  []string   `dynamodbav:"slaAlertsSent,stringset,omitempty"`
}

// SlaCandidateAttributes are the DynamoDB attributes of SlaCandidate.
var SlaCandidateAttributes = []string{
	"id", "tenantId", "radicadoNumber", "status", "legalType", "primaryAreaId", "createdAt", "slaDeadline", "objectedAt", "reopenCount", "slaAlertsSent",
}

// SlaActionable reports whether the legal term is running and the team owes
// work: AWAITING_INFO is paused (Ley 1755 art. 17), PROPOSED_RESOLUTION waits
// for the petitioner, and final states are done.
func (s CaseStatus) SlaActionable() bool {
	switch s {
	case StatusReceived, StatusAnalyzing, StatusReadyForReview, StatusObjected:
		return true
	}
	return false
}

// SlaCandidate returns the SLA reminder projection of a case.
func (c PqrCase) SlaCandidate() SlaCandidate {
	return SlaCandidate{
		ID: c.ID, TenantID: c.TenantID, RadicadoNumber: c.RadicadoNumber, Status: c.Status, LegalType: c.LegalType,
		PrimaryAreaID: c.PrimaryAreaID, CreatedAt: c.CreatedAt, SlaDeadline: c.SlaDeadline, ObjectedAt: c.ObjectedAt,
		ReopenCount: c.ReopenCount, SlaAlertsSent: c.SlaAlertsSent,
	}
}

// Facts returns the KPI projection of a case.
func (c PqrCase) Facts() CaseFacts {
	return CaseFacts{
		ID: c.ID, Status: c.Status, LegalType: c.LegalType, PrimaryAreaID: c.PrimaryAreaID, IsAnonymous: c.IsAnonymous,
		CreatedAt: c.CreatedAt, SlaDeadline: c.SlaDeadline, ProposedAt: c.ProposedAt, ConformityDeadline: c.ConformityDeadline,
		ClosedAt: c.ClosedAt, ReopenCount: c.ReopenCount, SecondReviewCompleted: c.SecondReviewCompleted, PiiRedactions: c.PiiRedactions,
	}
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
	// TxCreditRetained is a zero-delta annotation recording why the credit
	// already consumed for a case is kept (the ledger is append-only).
	TxCreditRetained TransactionType = "CREDIT_RETAINED"
)

// LedgerReasonIrrelevant marks credits retained for irrelevant submissions (anti-spam).
const LedgerReasonIrrelevant = "IRRELEVANT_DOCUMENT"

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
	Reason          string          `json:"reason,omitempty" dynamodbav:"reason,omitempty"`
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
	// IsAnonymous withholds the petitioner's identity (Ley 1755/2015 art. 16 núm. 2, C-951/2014): name,
	// email and phone are discarded even if sent. Only subject and body are required.
	IsAnonymous   bool         `json:"isAnonymous"`
	RemitterName  string       `json:"remitterName"`
	RemitterEmail string       `json:"remitterEmail"`
	RemitterPhone string       `json:"remitterPhone,omitempty"`
	CustomerRef   string       `json:"customerRef"`
	Subject       string       `json:"subject"`
	Body          string       `json:"body"`
	Attachments   []Attachment `json:"attachments"`
}

// SyncRoutingJSON copies AreaRouting into the AWSJSON string field persisted in
// DynamoDB, and drops an empty slaAlertsSent (it would marshal as NULL, on which
// the alerter's ADD fails). Every case write calls it.
func (c *PqrCase) SyncRoutingJSON() {
	if len(c.SlaAlertsSent) == 0 {
		c.SlaAlertsSent = nil
	}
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

// ClosureAllowed reports whether a case may reach a final CLOSED_* state now,
// and why not otherwise: only after the petitioner confirmed, the conformity
// window expired, or a second-level review was completed after an objection.
func (c *PqrCase) ClosureAllowed(now time.Time) (bool, string) {
	switch c.Status {
	case StatusProposedResolution:
		if c.ConformityDeadline != nil && now.After(*c.ConformityDeadline) {
			return true, ""
		}
		return false, "conformity_window_open"
	case StatusObjected:
		if c.SecondReviewCompleted {
			return true, ""
		}
		return false, "second_review_required"
	}
	return false, "invalid_state"
}

// RoutedTo reports whether the case is routed (with any weight) to areaID.
func (c *PqrCase) RoutedTo(areaID string) bool {
	for _, r := range c.AreaRouting {
		if r.AreaID == areaID {
			return true
		}
	}
	return false
}
