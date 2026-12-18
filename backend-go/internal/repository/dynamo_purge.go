package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
)

func (s *DynamoStore) SetAccountStatus(ctx context.Context, id, status string) (domain.Tenant, error) {
	res, err := s.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:           &s.t.Tenant,
		Key:                 map[string]types.AttributeValue{"id": &types.AttributeValueMemberS{Value: id}},
		UpdateExpression:    aws.String("SET accountStatus = :s, autoTopUpEnabled = :f, updatedAt = :n"),
		ConditionExpression: aws.String("attribute_exists(id)"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":s": &types.AttributeValueMemberS{Value: status}, ":f": &types.AttributeValueMemberBOOL{Value: false},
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

// batchDelete removes items by id, 25 per BatchWriteItem, retrying unprocessed items.
func (s *DynamoStore) batchDelete(ctx context.Context, table string, ids []string) error {
	for i := 0; i < len(ids); i += 25 {
		reqs := make([]types.WriteRequest, 0, 25)
		for _, id := range ids[i:min(i+25, len(ids))] {
			reqs = append(reqs, types.WriteRequest{DeleteRequest: &types.DeleteRequest{
				Key: map[string]types.AttributeValue{"id": &types.AttributeValueMemberS{Value: id}}}})
		}
		pending := map[string][]types.WriteRequest{table: reqs}
		for attempt := 0; len(pending[table]) > 0; attempt++ {
			if attempt == 6 {
				return fmt.Errorf("batch delete on %s: %d items left unprocessed", table, len(pending[table]))
			}
			if attempt > 0 {
				time.Sleep(time.Duration(50<<attempt) * time.Millisecond)
			}
			out, err := s.db.BatchWriteItem(ctx, &dynamodb.BatchWriteItemInput{RequestItems: pending})
			if err != nil {
				return err
			}
			pending = out.UnprocessedItems
		}
	}
	return nil
}

type idOnly struct {
	ID string `dynamodbav:"id"`
}

func (s *DynamoStore) idsByTenant(ctx context.Context, table, tenantID string) ([]string, error) {
	var rows []idOnly
	if err := s.query(ctx, table, IndexByTenant, "tenantId", tenantID, &rows); err != nil {
		return nil, err
	}
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	return ids, nil
}

func (s *DynamoStore) anonymize(ctx context.Context, table, tenantID, anonRef, expr string, extra map[string]types.AttributeValue) (int, error) {
	ids, err := s.idsByTenant(ctx, table, tenantID)
	if err != nil {
		return 0, err
	}
	vals := map[string]types.AttributeValue{":anon": &types.AttributeValueMemberS{Value: anonRef}, ":t": &types.AttributeValueMemberS{Value: tenantID}}
	for k, v := range extra {
		vals[k] = v
	}
	for _, id := range ids {
		_, err := s.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
			TableName: &table, Key: map[string]types.AttributeValue{"id": &types.AttributeValueMemberS{Value: id}},
			UpdateExpression: aws.String(expr), ConditionExpression: aws.String("tenantId = :t"), ExpressionAttributeValues: vals,
		})
		if err != nil && !isCondFail(err) {
			return 0, err
		}
	}
	return len(ids), nil
}

// PurgeTenant deletes the tenant's records and anonymizes its ledger and audit
// entries. Users and the tenant itself go last, so an interrupted purge can be
// retried by the same administrator.
func (s *DynamoStore) PurgeTenant(ctx context.Context, tenantID, anonRef string) (domain.PurgeReport, error) {
	var r domain.PurgeReport
	keys, err := s.idsByTenant(ctx, s.t.ApiKey, tenantID)
	if err != nil {
		return r, err
	}
	if err := s.batchDelete(ctx, s.t.ApiKey, keys); err != nil {
		return r, err
	}
	r.ApiKeys = len(keys)

	var caseRows []struct {
		ID        string `dynamodbav:"id"`
		LookupKey string `dynamodbav:"lookupKey"`
	}
	if err := s.query(ctx, s.t.PqrCase, IndexByTenant, "tenantId", tenantID, &caseRows); err != nil {
		return r, err
	}
	cases, lookups := make([]string, 0, len(caseRows)), []string{}
	for _, c := range caseRows {
		cases = append(cases, c.ID)
		if c.LookupKey != "" {
			lookups = append(lookups, "LOOKUP#"+c.LookupKey)
		}
	}
	// Public lookup markers first: once a case is gone its PIN must resolve to nothing.
	if err := s.batchDelete(ctx, s.t.Tenant, lookups); err != nil {
		return r, err
	}
	for _, c := range cases {
		var traces []idOnly
		if err := s.query(ctx, s.t.Trace, IndexByCase, "pqrCaseId", c, &traces); err != nil {
			return r, err
		}
		ids := make([]string, len(traces))
		for i, t := range traces {
			ids[i] = t.ID
		}
		if err := s.batchDelete(ctx, s.t.Trace, ids); err != nil {
			return r, err
		}
		r.Traces += len(ids)
	}
	if err := s.batchDelete(ctx, s.t.PqrCase, cases); err != nil {
		return r, err
	}
	r.Cases = len(cases)

	areas, err := s.idsByTenant(ctx, s.t.Area, tenantID)
	if err != nil {
		return r, err
	}
	if err := s.batchDelete(ctx, s.t.Area, areas); err != nil {
		return r, err
	}
	r.Areas = len(areas)

	// Financial totals stay (amount, credits, type, date); identifiers go.
	if r.LedgerAnonymized, err = s.anonymize(ctx, s.t.Ledger, tenantID, anonRef,
		"SET tenantId = :anon, referenceCode = :r REMOVE pqrCaseId",
		map[string]types.AttributeValue{":r": &types.AttributeValueMemberS{Value: AnonymizedRef}}); err != nil {
		return r, err
	}
	if r.AuditAnonymized, err = s.anonymize(ctx, s.t.Audit, tenantID, anonRef,
		"SET tenantId = :anon, actorUserId = :r, actorMaskedEmail = :e, targetResourceId = :e, ipOrSource = :r REMOVE reason",
		map[string]types.AttributeValue{":r": &types.AttributeValueMemberS{Value: AnonymizedRef}, ":e": &types.AttributeValueMemberS{Value: ""}}); err != nil {
		return r, err
	}

	var users []struct {
		ID         string `dynamodbav:"id"`
		EmailIndex string `dynamodbav:"emailIndex"`
	}
	if err := s.query(ctx, s.t.User, IndexByTenant, "tenantId", tenantID, &users); err != nil {
		return r, err
	}
	uids := make([]string, 0, 2*len(users))
	for _, u := range users {
		uids = append(uids, u.ID, "EMAIL#"+u.EmailIndex)
	}
	if err := s.batchDelete(ctx, s.t.User, uids); err != nil {
		return r, err
	}
	r.Users = len(users)

	t, err := s.GetTenant(ctx, tenantID)
	if err == nil {
		if err := s.batchDelete(ctx, s.t.Tenant, []string{tenantID, "NIT#" + t.NitKey, kpiSnapshotID(tenantID)}); err != nil {
			return r, err
		}
	} else if err != ErrNotFound {
		return r, err
	}
	return r, nil
}
