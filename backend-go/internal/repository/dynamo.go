package repository

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
)

// DynamoTables names the Amplify Data tables (injected by amplify/backend.ts).
type DynamoTables struct {
	Tenant, ApiKey, Area, PqrCase, Trace, Ledger, User, Audit string
}

// DynamoTablesFromEnv reads the table names from the Lambda environment.
func DynamoTablesFromEnv() DynamoTables {
	return DynamoTables{
		Tenant:  os.Getenv("TENANT_TABLE"),
		ApiKey:  os.Getenv("APIKEY_TABLE"),
		Area:    os.Getenv("AREA_TABLE"),
		PqrCase: os.Getenv("PQRCASE_TABLE"),
		Trace:   os.Getenv("MCPTRACE_TABLE"),
		Ledger:  os.Getenv("LEDGER_TABLE"),
		User:    os.Getenv("USER_TABLE"),
		Audit:   os.Getenv("AUDIT_TABLE"),
	}
}

// GSI names declared in amplify/data/resource.ts with .name(...).
const (
	IndexByTenant  = "byTenant"
	IndexByKeyHash = "byKeyHash"
	IndexByCase    = "byPqrCase"
	// IndexByTenantKpi projects only domain.CaseFactsAttributes (INCLUDE), so KPI
	// aggregation does not pay for case bodies, responses and notices.
	IndexByTenantKpi = "byTenantKpi"
)

// DynamoStore implements Store on the DynamoDB tables provisioned by Amplify Data.
type DynamoStore struct {
	db *dynamodb.Client
	t  DynamoTables
}

// NewDynamoStore wraps a DynamoDB client.
func NewDynamoStore(db *dynamodb.Client, t DynamoTables) *DynamoStore {
	return &DynamoStore{db: db, t: t}
}

func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }

// put marshals v and adds the bookkeeping attributes AppSync expects.
func (s *DynamoStore) put(ctx context.Context, table, typename string, v any, cond *string) error {
	item, err := attributevalue.MarshalMap(v)
	if err != nil {
		return err
	}
	item["__typename"] = &types.AttributeValueMemberS{Value: typename}
	if _, ok := item["createdAt"]; !ok {
		item["createdAt"] = &types.AttributeValueMemberS{Value: now()}
	}
	item["updatedAt"] = &types.AttributeValueMemberS{Value: now()}
	_, err = s.db.PutItem(ctx, &dynamodb.PutItemInput{TableName: &table, Item: item, ConditionExpression: cond})
	return err
}

func (s *DynamoStore) get(ctx context.Context, table, id string, out any) error {
	res, err := s.db.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: &table, ConsistentRead: aws.Bool(true),
		Key: map[string]types.AttributeValue{"id": &types.AttributeValueMemberS{Value: id}},
	})
	if err != nil {
		return err
	}
	if res.Item == nil {
		return ErrNotFound
	}
	return attributevalue.UnmarshalMap(res.Item, out)
}

func (s *DynamoStore) query(ctx context.Context, table, index, key, val string, out any) error {
	var items []map[string]types.AttributeValue
	p := dynamodb.NewQueryPaginator(s.db, &dynamodb.QueryInput{
		TableName: &table, IndexName: &index,
		KeyConditionExpression:    aws.String("#k = :v"),
		ExpressionAttributeNames:  map[string]string{"#k": key},
		ExpressionAttributeValues: map[string]types.AttributeValue{":v": &types.AttributeValueMemberS{Value: val}},
	})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return err
		}
		items = append(items, page.Items...)
	}
	return attributevalue.UnmarshalListOfMaps(items, out)
}

func isCondFail(err error) bool {
	var ccf *types.ConditionalCheckFailedException
	return errors.As(err, &ccf)
}

func (s *DynamoStore) item(typename string, v any) (map[string]types.AttributeValue, error) {
	item, err := attributevalue.MarshalMap(v)
	if err != nil {
		return nil, err
	}
	item["__typename"] = &types.AttributeValueMemberS{Value: typename}
	if _, ok := item["createdAt"]; !ok {
		item["createdAt"] = &types.AttributeValueMemberS{Value: now()}
	}
	item["updatedAt"] = &types.AttributeValueMemberS{Value: now()}
	return item, nil
}

func marker(id, ref string) map[string]types.AttributeValue {
	return map[string]types.AttributeValue{
		"id": &types.AttributeValueMemberS{Value: id}, "ref": &types.AttributeValueMemberS{Value: ref},
		"__typename": &types.AttributeValueMemberS{Value: "UniqueMarker"},
	}
}

var notExists = aws.String("attribute_not_exists(id)")

// CreateWorkspace writes tenant + NIT marker + admin + email marker in one
// transaction, so a duplicate NIT or email can never merge into another tenant.
func (s *DynamoStore) CreateWorkspace(ctx context.Context, t domain.Tenant, admin domain.UserAccount) error {
	ti, err := s.item("Tenant", t)
	if err != nil {
		return err
	}
	ui, err := s.item("UserAccount", admin)
	if err != nil {
		return err
	}
	_, err = s.db.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{TransactItems: []types.TransactWriteItem{
		{Put: &types.Put{TableName: &s.t.Tenant, Item: ti, ConditionExpression: notExists}},
		{Put: &types.Put{TableName: &s.t.Tenant, Item: marker("NIT#"+t.NitKey, t.ID), ConditionExpression: notExists}},
		{Put: &types.Put{TableName: &s.t.User, Item: ui, ConditionExpression: notExists}},
		{Put: &types.Put{TableName: &s.t.User, Item: marker("EMAIL#"+admin.EmailIndex, admin.ID), ConditionExpression: notExists}},
	}})
	return txErr(err, map[int]error{0: ErrConflict, 1: ErrNitTaken, 2: ErrConflict, 3: ErrEmailTaken})
}

// Trial markers live in the Tenant table as TRIAL#<hmac> items. PurgeTenant
// deletes only the tenant and its NIT# marker, so these outlive the account.
func (s *DynamoStore) TrialUsed(ctx context.Context, keys []string) (bool, error) {
	for _, k := range keys {
		out, err := s.db.GetItem(ctx, &dynamodb.GetItemInput{
			TableName: &s.t.Tenant, Key: map[string]types.AttributeValue{"id": &types.AttributeValueMemberS{Value: "TRIAL#" + k}},
			ConsistentRead: aws.Bool(true),
		})
		if err != nil {
			return false, err
		}
		if len(out.Item) > 0 {
			return true, nil
		}
	}
	return false, nil
}

func (s *DynamoStore) MarkTrialUsed(ctx context.Context, keys []string) error {
	for _, k := range keys {
		_, err := s.db.PutItem(ctx, &dynamodb.PutItemInput{
			TableName: &s.t.Tenant, Item: marker("TRIAL#"+k, "trial-used"), ConditionExpression: notExists, // no tenant id: it must not survive a purge
		})
		if err != nil && !isCondFail(err) {
			return err
		}
	}
	return nil
}

func txErr(err error, byIndex map[int]error) error {
	var tce *types.TransactionCanceledException
	if errors.As(err, &tce) {
		for i, r := range tce.CancellationReasons {
			if aws.ToString(r.Code) == "ConditionalCheckFailed" {
				if e, ok := byIndex[i]; ok {
					return e
				}
			}
		}
	}
	return err
}

func (s *DynamoStore) CreateUser(ctx context.Context, u domain.UserAccount) error {
	if _, err := s.GetTenant(ctx, u.TenantID); err != nil {
		return err
	}
	ui, err := s.item("UserAccount", u)
	if err != nil {
		return err
	}
	_, err = s.db.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{TransactItems: []types.TransactWriteItem{
		{Put: &types.Put{TableName: &s.t.User, Item: ui, ConditionExpression: notExists}},
		{Put: &types.Put{TableName: &s.t.User, Item: marker("EMAIL#"+u.EmailIndex, u.ID), ConditionExpression: notExists}},
	}})
	return txErr(err, map[int]error{0: ErrConflict, 1: ErrEmailTaken})
}

func (s *DynamoStore) GetUser(ctx context.Context, id string) (domain.UserAccount, error) {
	var u domain.UserAccount
	if err := s.get(ctx, s.t.User, id, &u); err != nil {
		return u, err
	}
	if u.TenantID == "" { // marker rows are not users
		return domain.UserAccount{}, ErrNotFound
	}
	return u, nil
}

func (s *DynamoStore) GetUserByEmailIndex(ctx context.Context, idx string) (domain.UserAccount, error) {
	var m struct {
		Ref string `dynamodbav:"ref"`
	}
	if err := s.get(ctx, s.t.User, "EMAIL#"+idx, &m); err != nil {
		return domain.UserAccount{}, err
	}
	return s.GetUser(ctx, m.Ref)
}

func (s *DynamoStore) ListUsers(ctx context.Context, tenantID string) ([]domain.UserAccount, error) {
	var out []domain.UserAccount
	err := s.query(ctx, s.t.User, IndexByTenant, "tenantId", tenantID, &out)
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, err
}

// SetPasswordHash stores a local-mode password hash. In AWS, passwords live in Cognito.
func (s *DynamoStore) SetPasswordHash(ctx context.Context, userID, tenantID, hash string) error {
	_, err := s.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: &s.t.User, Key: map[string]types.AttributeValue{"id": &types.AttributeValueMemberS{Value: userID}},
		UpdateExpression:    aws.String("SET passwordHash = :h, updatedAt = :n"),
		ConditionExpression: aws.String("tenantId = :t"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":h": &types.AttributeValueMemberS{Value: hash}, ":t": &types.AttributeValueMemberS{Value: tenantID},
			":n": &types.AttributeValueMemberS{Value: now()},
		},
	})
	if isCondFail(err) {
		return ErrNotFound
	}
	return err
}

func (s *DynamoStore) UpdateUser(ctx context.Context, u domain.UserAccount) error {
	vals := map[string]types.AttributeValue{
		":a": &types.AttributeValueMemberBOOL{Value: u.IsActive}, ":t": &types.AttributeValueMemberS{Value: u.TenantID},
		":area": &types.AttributeValueMemberS{Value: u.AreaID}, ":n": &types.AttributeValueMemberS{Value: now()},
	}
	expr := "SET isActive = :a, areaId = :area, updatedAt = :n"
	if u.LastLoginAt != nil {
		expr += ", lastLoginAt = :l"
		vals[":l"] = &types.AttributeValueMemberS{Value: u.LastLoginAt.UTC().Format(time.RFC3339Nano)}
	}
	_, err := s.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: &s.t.User, Key: map[string]types.AttributeValue{"id": &types.AttributeValueMemberS{Value: u.ID}},
		UpdateExpression: aws.String(expr), ConditionExpression: aws.String("tenantId = :t"), ExpressionAttributeValues: vals,
	})
	if isCondFail(err) {
		return ErrNotFound
	}
	return err
}

// AppendAudit: the Lambda role holds only PutItem/Query on this table, and the
// condition makes overwrites impossible, so entries are immutable.
func (s *DynamoStore) AppendAudit(ctx context.Context, e domain.SecurityAuditLog) error {
	return s.put(ctx, s.t.Audit, "SecurityAuditLog", e, notExists)
}

func (s *DynamoStore) ListAudit(ctx context.Context, tenantID string, limit int) ([]domain.SecurityAuditLog, error) {
	var out []domain.SecurityAuditLog
	if err := s.query(ctx, s.t.Audit, IndexByTenant, "tenantId", tenantID, &out); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Timestamp.After(out[j].Timestamp) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *DynamoStore) GetTenant(ctx context.Context, id string) (domain.Tenant, error) {
	var t domain.Tenant
	return t, s.get(ctx, s.t.Tenant, id, &t)
}

func (s *DynamoStore) UpdateTenantSettings(ctx context.Context, id, mcpEnc, mcpMasked string, auto bool) (domain.Tenant, error) {
	res, err := s.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:           &s.t.Tenant,
		Key:                 map[string]types.AttributeValue{"id": &types.AttributeValueMemberS{Value: id}},
		UpdateExpression:    aws.String("SET mcpEndpointUrl = :u, mcpEndpointUrlMasked = :m, autoTopUpEnabled = :a, updatedAt = :n"),
		ConditionExpression: aws.String("attribute_exists(id)"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":u": &types.AttributeValueMemberS{Value: mcpEnc}, ":m": &types.AttributeValueMemberS{Value: mcpMasked},
			":a": &types.AttributeValueMemberBOOL{Value: auto},
			":n": &types.AttributeValueMemberS{Value: now()},
		},
		ReturnValues: types.ReturnValueAllNew,
	})
	if isCondFail(err) {
		return domain.Tenant{}, ErrNotFound
	}
	if err != nil {
		return domain.Tenant{}, err
	}
	var t domain.Tenant
	return t, attributevalue.UnmarshalMap(res.Attributes, &t)
}

func (s *DynamoStore) PutApiKey(ctx context.Context, k domain.ApiKey) error {
	return s.put(ctx, s.t.ApiKey, "ApiKey", k, nil)
}

func (s *DynamoStore) GetTenantByApiKeyHash(ctx context.Context, hash string) (domain.Tenant, domain.ApiKey, error) {
	var keys []domain.ApiKey
	if err := s.query(ctx, s.t.ApiKey, IndexByKeyHash, "keyHash", hash, &keys); err != nil {
		return domain.Tenant{}, domain.ApiKey{}, err
	}
	for _, k := range keys {
		if k.IsActive {
			t, err := s.GetTenant(ctx, k.TenantID)
			return t, k, err
		}
	}
	return domain.Tenant{}, domain.ApiKey{}, ErrNotFound
}

func (s *DynamoStore) ListApiKeys(ctx context.Context, tenantID string) ([]domain.ApiKey, error) {
	var keys []domain.ApiKey
	err := s.query(ctx, s.t.ApiKey, IndexByTenant, "tenantId", tenantID, &keys)
	sort.Slice(keys, func(i, j int) bool { return keys[i].CreatedAt.After(keys[j].CreatedAt) })
	return keys, err
}

func (s *DynamoStore) SetApiKeyActive(ctx context.Context, tenantID, keyID string, active bool) error {
	_, err := s.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:           &s.t.ApiKey,
		Key:                 map[string]types.AttributeValue{"id": &types.AttributeValueMemberS{Value: keyID}},
		UpdateExpression:    aws.String("SET isActive = :a, updatedAt = :n"),
		ConditionExpression: aws.String("tenantId = :t"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":a": &types.AttributeValueMemberBOOL{Value: active}, ":t": &types.AttributeValueMemberS{Value: tenantID},
			":n": &types.AttributeValueMemberS{Value: now()},
		},
	})
	if isCondFail(err) {
		return ErrNotFound
	}
	return err
}

func (s *DynamoStore) TouchApiKey(ctx context.Context, keyID string) error {
	_, err := s.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                 &s.t.ApiKey,
		Key:                       map[string]types.AttributeValue{"id": &types.AttributeValueMemberS{Value: keyID}},
		UpdateExpression:          aws.String("SET lastUsedAt = :n"),
		ExpressionAttributeValues: map[string]types.AttributeValue{":n": &types.AttributeValueMemberS{Value: now()}},
	})
	return err
}

func (s *DynamoStore) PutArea(ctx context.Context, a domain.DepartmentArea) error {
	item, err := attributevalue.MarshalMap(a)
	if err != nil {
		return err
	}
	item["__typename"] = &types.AttributeValueMemberS{Value: "DepartmentArea"}
	item["createdAt"] = &types.AttributeValueMemberS{Value: now()}
	item["updatedAt"] = &types.AttributeValueMemberS{Value: now()}
	_, err = s.db.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: &s.t.Area, Item: item,
		ConditionExpression:       aws.String("attribute_not_exists(id) OR tenantId = :t"),
		ExpressionAttributeValues: map[string]types.AttributeValue{":t": &types.AttributeValueMemberS{Value: a.TenantID}},
	})
	if isCondFail(err) {
		return ErrNotFound
	}
	return err
}

func (s *DynamoStore) ListAreas(ctx context.Context, tenantID string) ([]domain.DepartmentArea, error) {
	active, _, err := s.areasByTenant(ctx, tenantID)
	return active, err
}

func (s *DynamoStore) ListRetiredAreas(ctx context.Context, tenantID string) ([]domain.DepartmentArea, error) {
	_, retired, err := s.areasByTenant(ctx, tenantID)
	return retired, err
}

func (s *DynamoStore) areasByTenant(ctx context.Context, tenantID string) (active, retired []domain.DepartmentArea, err error) {
	var all []domain.DepartmentArea
	if err = s.query(ctx, s.t.Area, IndexByTenant, "tenantId", tenantID, &all); err != nil {
		return nil, nil, err
	}
	active, retired = splitRetired(all)
	return active, retired, nil
}

func (s *DynamoStore) DeleteArea(ctx context.Context, tenantID, areaID string) error {
	_, err := s.db.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName:                 &s.t.Area,
		Key:                       map[string]types.AttributeValue{"id": &types.AttributeValueMemberS{Value: areaID}},
		ConditionExpression:       aws.String("tenantId = :t"),
		ExpressionAttributeValues: map[string]types.AttributeValue{":t": &types.AttributeValueMemberS{Value: tenantID}},
	})
	if isCondFail(err) {
		return ErrNotFound
	}
	return err
}

// DecrementCreditAtomic: one UpdateItem guarded by creditsBalance >= :one and
// active account status, so concurrent webhooks can never spend the same credit
// twice or charge a canceled/deleting workspace.
func (s *DynamoStore) DecrementCreditAtomic(ctx context.Context, tenantID string) (int, int, error) {
	res, err := s.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:           &s.t.Tenant,
		Key:                 map[string]types.AttributeValue{"id": &types.AttributeValueMemberS{Value: tenantID}},
		UpdateExpression:    aws.String("SET creditsBalance = creditsBalance - :one, totalProcessed = if_not_exists(totalProcessed, :zero) + :one, updatedAt = :n"),
		ConditionExpression: aws.String("attribute_exists(id) AND (attribute_not_exists(accountStatus) OR accountStatus = :empty OR accountStatus = :active) AND creditsBalance >= :one"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":one": &types.AttributeValueMemberN{Value: "1"}, ":zero": &types.AttributeValueMemberN{Value: "0"},
			":active": &types.AttributeValueMemberS{Value: domain.AccountActive}, ":empty": &types.AttributeValueMemberS{Value: ""},
			":n": &types.AttributeValueMemberS{Value: now()},
		},
		ReturnValues: types.ReturnValueAllNew,
	})
	if isCondFail(err) {
		if tn, gerr := s.GetTenant(ctx, tenantID); gerr == nil && tn.Status() != domain.AccountActive {
			return 0, 0, ErrConflict
		}
		return 0, 0, ErrInsufficientCredits
	}
	if err != nil {
		return 0, 0, err
	}
	var t domain.Tenant
	if err := attributevalue.UnmarshalMap(res.Attributes, &t); err != nil {
		return 0, 0, err
	}
	return t.CreditsBalance, t.TotalProcessed, nil
}

// AddCreditsAtomic records the payment reference in a string set inside the
// same conditional UpdateItem, which makes gateway retries idempotent and refuses
// crediting canceled or deleting workspaces.
func (s *DynamoStore) AddCreditsAtomic(ctx context.Context, tenantID string, delta int, ref string) (int, error) {
	res, err := s.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                &s.t.Tenant,
		Key:                      map[string]types.AttributeValue{"id": &types.AttributeValueMemberS{Value: tenantID}},
		UpdateExpression:         aws.String("SET creditsBalance = creditsBalance + :d, #plan = :payg, updatedAt = :n ADD topUpRefs :refset"),
		ConditionExpression:      aws.String("attribute_exists(id) AND (attribute_not_exists(accountStatus) OR accountStatus = :empty OR accountStatus = :active) AND (attribute_not_exists(topUpRefs) OR NOT contains(topUpRefs, :ref))"),
		ExpressionAttributeNames: map[string]string{"#plan": "plan"},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":d":      &types.AttributeValueMemberN{Value: fmt.Sprint(delta)},
			":payg":   &types.AttributeValueMemberS{Value: string(domain.PlanPAYG)},
			":active": &types.AttributeValueMemberS{Value: domain.AccountActive},
			":empty":  &types.AttributeValueMemberS{Value: ""},
			":ref":    &types.AttributeValueMemberS{Value: ref},
			":refset": &types.AttributeValueMemberSS{Value: []string{ref}},
			":n":      &types.AttributeValueMemberS{Value: now()},
		},
		ReturnValues: types.ReturnValueAllNew,
	})
	if isCondFail(err) {
		tn, gerr := s.GetTenant(ctx, tenantID)
		if errors.Is(gerr, ErrNotFound) {
			return 0, ErrNotFound
		}
		if gerr == nil && tn.Status() != domain.AccountActive {
			return 0, ErrConflict
		}
		return 0, ErrDuplicateReference
	}
	if err != nil {
		return 0, err
	}
	var t domain.Tenant
	if err := attributevalue.UnmarshalMap(res.Attributes, &t); err != nil {
		return 0, err
	}
	return t.CreditsBalance, nil
}

func (s *DynamoStore) AppendLedger(ctx context.Context, e domain.BillingEntry) error {
	return s.put(ctx, s.t.Ledger, "BillingLedger", e, aws.String("attribute_not_exists(id)"))
}

func (s *DynamoStore) ListLedger(ctx context.Context, tenantID string) ([]domain.BillingEntry, error) {
	var out []domain.BillingEntry
	err := s.query(ctx, s.t.Ledger, IndexByTenant, "tenantId", tenantID, &out)
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, err
}

func (s *DynamoStore) SavePqrCase(ctx context.Context, c domain.PqrCase) error {
	c.SyncRoutingJSON()
	err := s.put(ctx, s.t.PqrCase, "PqrCase", c, notExists)
	if isCondFail(err) {
		return ErrConflict
	}
	return err
}

func (s *DynamoStore) UpdatePqrCase(ctx context.Context, c *domain.PqrCase, expected domain.CaseStatus) error {
	c.SyncRoutingJSON()
	next := *c
	next.Version = c.Version + 1
	item, err := attributevalue.MarshalMap(next)
	if err != nil {
		return err
	}
	item["__typename"] = &types.AttributeValueMemberS{Value: "PqrCase"}
	item["updatedAt"] = &types.AttributeValueMemberS{Value: now()}
	cond := "tenantId = :t AND #s = :s AND #v = :v"
	if c.Version == 0 { // cases written before versioning have no version attribute
		cond = "tenantId = :t AND #s = :s AND (attribute_not_exists(#v) OR #v = :v)"
	}
	_, err = s.db.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: &s.t.PqrCase, Item: item,
		ConditionExpression:      aws.String(cond),
		ExpressionAttributeNames: map[string]string{"#s": "status", "#v": "version"},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":t": &types.AttributeValueMemberS{Value: c.TenantID}, ":s": &types.AttributeValueMemberS{Value: string(expected)},
			":v": &types.AttributeValueMemberN{Value: strconv.Itoa(c.Version)},
		},
	})
	if err == nil {
		c.Version = next.Version
	}
	if isCondFail(err) {
		return ErrConflict
	}
	return err
}

func (s *DynamoStore) GetPqrCase(ctx context.Context, tenantID, caseID string) (domain.PqrCase, error) {
	var c domain.PqrCase
	if err := s.get(ctx, s.t.PqrCase, caseID, &c); err != nil {
		return c, err
	}
	if c.TenantID != tenantID {
		return domain.PqrCase{}, ErrNotFound
	}
	c.LoadRoutingJSON()
	return c, nil
}

func (s *DynamoStore) ListPqrCases(ctx context.Context, tenantID string) ([]domain.PqrCase, error) {
	var out []domain.PqrCase
	if err := s.query(ctx, s.t.PqrCase, IndexByTenant, "tenantId", tenantID, &out); err != nil {
		return nil, err
	}
	for i := range out {
		out[i].LoadRoutingJSON()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (s *DynamoStore) queryFacts(ctx context.Context, index string) func(tenantID string) ([]domain.CaseFacts, error) {
	return func(tenantID string) ([]domain.CaseFacts, error) {
		names := map[string]string{"#k": "tenantId", "#id": "id"}
		proj := []string{"#id"}
		for i, a := range domain.CaseFactsAttributes {
			ph := fmt.Sprintf("#a%d", i) // status and others are reserved words
			names[ph] = a
			proj = append(proj, ph)
		}
		var items []map[string]types.AttributeValue
		p := dynamodb.NewQueryPaginator(s.db, &dynamodb.QueryInput{
			TableName: &s.t.PqrCase, IndexName: aws.String(index),
			KeyConditionExpression:    aws.String("#k = :v"),
			ProjectionExpression:      aws.String(strings.Join(proj, ", ")),
			ExpressionAttributeNames:  names,
			ExpressionAttributeValues: map[string]types.AttributeValue{":v": &types.AttributeValueMemberS{Value: tenantID}},
		})
		for p.HasMorePages() {
			page, err := p.NextPage(ctx)
			if err != nil {
				return nil, err
			}
			items = append(items, page.Items...)
		}
		var out []domain.CaseFacts
		return out, attributevalue.UnmarshalListOfMaps(items, &out)
	}
}

// shortcut: the projection list is duplicated in amplify/data/resource.ts; a new KPI attribute means recreating the index.
// ListCaseFacts reads the lean byTenantKpi index. While that index is being
// created or backfilled (first deploy) the query fails, and it falls back to the
// byTenant index with the same projection: correct, only more read units.
func (s *DynamoStore) ListCaseFacts(ctx context.Context, tenantID string) ([]domain.CaseFacts, error) {
	out, err := s.queryFacts(ctx, IndexByTenantKpi)(tenantID)
	if err != nil {
		return s.queryFacts(ctx, IndexByTenant)(tenantID)
	}
	return out, nil
}

// ListSlaCandidates scans the case table once (projected, filtered on the open
// statuses).
// shortcut: a daily Scan reads every case item; add a sparse open-cases index if the table outgrows that.
func (s *DynamoStore) ListSlaCandidates(ctx context.Context) ([]domain.SlaCandidate, error) {
	names := map[string]string{}
	proj := make([]string, 0, len(domain.SlaCandidateAttributes))
	for i, a := range domain.SlaCandidateAttributes {
		ph := fmt.Sprintf("#a%d", i)
		names[ph] = a
		proj = append(proj, ph)
	}
	names["#s"] = "status"
	values := map[string]types.AttributeValue{}
	var in []string
	for _, st := range []domain.CaseStatus{domain.StatusReceived, domain.StatusAnalyzing, domain.StatusReadyForReview, domain.StatusObjected} {
		k := ":s" + strconv.Itoa(len(in))
		values[k] = &types.AttributeValueMemberS{Value: string(st)}
		in = append(in, k)
	}
	var items []map[string]types.AttributeValue
	p := dynamodb.NewScanPaginator(s.db, &dynamodb.ScanInput{
		TableName: &s.t.PqrCase, ProjectionExpression: aws.String(strings.Join(proj, ", ")),
		FilterExpression:          aws.String("#s IN (" + strings.Join(in, ", ") + ")"),
		ExpressionAttributeNames:  names,
		ExpressionAttributeValues: values,
	})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return nil, err
		}
		items = append(items, page.Items...)
	}
	var out []domain.SlaCandidate
	return out, attributevalue.UnmarshalListOfMaps(items, &out)
}

func (s *DynamoStore) ClaimSlaAlert(ctx context.Context, tenantID, caseID string, status domain.CaseStatus, key string, blockers []string) error {
	values := map[string]types.AttributeValue{
		":t": &types.AttributeValueMemberS{Value: tenantID}, ":s": &types.AttributeValueMemberS{Value: string(status)},
		":k":    &types.AttributeValueMemberSS{Value: []string{key}},
		":zero": &types.AttributeValueMemberN{Value: "0"}, ":one": &types.AttributeValueMemberN{Value: "1"},
	}
	cond := []string{"tenantId = :t", "#s = :s"}
	for i, b := range append([]string{key}, blockers...) {
		ph := ":b" + strconv.Itoa(i)
		values[ph] = &types.AttributeValueMemberS{Value: b}
		cond = append(cond, "NOT contains(#a, "+ph+")")
	}
	_, err := s.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: &s.t.PqrCase, Key: map[string]types.AttributeValue{"id": &types.AttributeValueMemberS{Value: caseID}},
		UpdateExpression:          aws.String("ADD #a :k SET #v = if_not_exists(#v, :zero) + :one"),
		ConditionExpression:       aws.String(strings.Join(cond, " AND ")),
		ExpressionAttributeNames:  map[string]string{"#a": "slaAlertsSent", "#s": "status", "#v": "version"},
		ExpressionAttributeValues: values,
	})
	if isCondFail(err) {
		return ErrConflict
	}
	return err
}

// KPI snapshots live in the Tenant table as KPI#<tenantId> items (no tenantId
// attribute, like the other markers); expiresAt lets DynamoDB drop abandoned ones.
func kpiSnapshotID(tenantID string) string { return "KPI#" + tenantID }

func (s *DynamoStore) GetKpiSnapshot(ctx context.Context, tenantID string) ([]byte, time.Time, error) {
	out, err := s.db.GetItem(ctx, &dynamodb.GetItemInput{ // eventually consistent: half the read cost, staleness is fine
		TableName: &s.t.Tenant, Key: map[string]types.AttributeValue{"id": &types.AttributeValueMemberS{Value: kpiSnapshotID(tenantID)}},
	})
	if err != nil {
		return nil, time.Time{}, err
	}
	var row struct {
		Payload     []byte    `dynamodbav:"payload"`
		GeneratedAt time.Time `dynamodbav:"generatedAt"`
	}
	if len(out.Item) == 0 {
		return nil, time.Time{}, ErrNotFound
	}
	if err := attributevalue.UnmarshalMap(out.Item, &row); err != nil {
		return nil, time.Time{}, err
	}
	return row.Payload, row.GeneratedAt, nil
}

func (s *DynamoStore) PutKpiSnapshot(ctx context.Context, tenantID string, payload []byte, generatedAt time.Time) error {
	_, err := s.db.PutItem(ctx, &dynamodb.PutItemInput{TableName: &s.t.Tenant, Item: map[string]types.AttributeValue{
		"id":          &types.AttributeValueMemberS{Value: kpiSnapshotID(tenantID)},
		"__typename":  &types.AttributeValueMemberS{Value: "KpiSnapshot"},
		"payload":     &types.AttributeValueMemberB{Value: payload},
		"generatedAt": &types.AttributeValueMemberS{Value: generatedAt.UTC().Format(time.RFC3339Nano)},
		"expiresAt":   &types.AttributeValueMemberN{Value: strconv.FormatInt(generatedAt.Add(7*24*time.Hour).Unix(), 10)},
	}})
	return err
}

func (s *DynamoStore) AppendMcpTrace(ctx context.Context, t domain.McpTraceLog) error {
	return s.put(ctx, s.t.Trace, "McpTraceLog", t, nil)
}

func (s *DynamoStore) ListMcpTraces(ctx context.Context, tenantID, caseID string) ([]domain.McpTraceLog, error) {
	var all, out []domain.McpTraceLog
	if err := s.query(ctx, s.t.Trace, IndexByCase, "pqrCaseId", caseID, &all); err != nil {
		return nil, err
	}
	for _, t := range all {
		if t.TenantID == tenantID {
			out = append(out, t)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StepOrder < out[j].StepOrder })
	return out, nil
}

// Lookup markers live in the Tenant table as LOOKUP#<key> items with no tenantId
// attribute (so tenant queries never see them); PurgeTenant deletes them per case.
func (s *DynamoStore) PutLookupMarker(ctx context.Context, key, tenantID, caseID string) error {
	_, err := s.db.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: &s.t.Tenant, Item: marker("LOOKUP#"+key, tenantID+"/"+caseID), ConditionExpression: notExists,
	})
	if isCondFail(err) {
		return ErrConflict
	}
	return err
}

func (s *DynamoStore) GetLookupMarker(ctx context.Context, key string) (string, string, error) {
	out, err := s.db.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: &s.t.Tenant, Key: map[string]types.AttributeValue{"id": &types.AttributeValueMemberS{Value: "LOOKUP#" + key}},
		ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return "", "", err
	}
	var m struct {
		Ref string `dynamodbav:"ref"`
	}
	if len(out.Item) == 0 {
		return "", "", ErrNotFound
	}
	if err := attributevalue.UnmarshalMap(out.Item, &m); err != nil {
		return "", "", err
	}
	t, c, ok := strings.Cut(m.Ref, "/")
	if !ok {
		return "", "", ErrNotFound
	}
	return t, c, nil
}

func rateLimitBucketID(key string, window time.Duration, at time.Time) (string, int64) {
	w := int64(window.Seconds())
	if w <= 0 {
		w = 900
	}
	bucket := at.Unix() / w
	return fmt.Sprintf("RL#%s#%d", key, bucket), (bucket + 2) * w
}

func (s *DynamoStore) RateLimitBlocked(ctx context.Context, key string, maxFails int, window time.Duration, at time.Time) (bool, error) {
	id, _ := rateLimitBucketID(key, window, at)
	out, err := s.db.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: &s.t.Tenant, Key: map[string]types.AttributeValue{"id": &types.AttributeValueMemberS{Value: id}},
		ConsistentRead: aws.Bool(true),
	})
	if err != nil || len(out.Item) == 0 {
		return false, err
	}
	var row struct {
		Fails int `dynamodbav:"fails"`
	}
	if err := attributevalue.UnmarshalMap(out.Item, &row); err != nil {
		return false, err
	}
	return row.Fails >= maxFails, nil
}

func (s *DynamoStore) RateLimitFail(ctx context.Context, key string, window time.Duration, at time.Time) (int, error) {
	id, exp := rateLimitBucketID(key, window, at)
	res, err := s.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: &s.t.Tenant, Key: map[string]types.AttributeValue{"id": &types.AttributeValueMemberS{Value: id}},
		UpdateExpression:         aws.String("ADD fails :one SET expiresAt = if_not_exists(expiresAt, :exp), #tn = if_not_exists(#tn, :kind)"),
		ExpressionAttributeNames: map[string]string{"#tn": "__typename"},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":one":  &types.AttributeValueMemberN{Value: "1"},
			":exp":  &types.AttributeValueMemberN{Value: strconv.FormatInt(exp, 10)},
			":kind": &types.AttributeValueMemberS{Value: "RateLimitBucket"},
		},
		ReturnValues: types.ReturnValueUpdatedNew,
	})
	if err != nil {
		return 0, err
	}
	var row struct {
		Fails int `dynamodbav:"fails"`
	}
	_ = attributevalue.UnmarshalMap(res.Attributes, &row)
	return row.Fails, nil
}

var _ Store = (*DynamoStore)(nil)
var _ Store = (*MemoryStore)(nil)
