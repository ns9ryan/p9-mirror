package ingest

import (
	"context"
	"encoding/json"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func (r row) mongoDetail() apiEvent {
	detail := r.detail()
	var payload struct {
		Audit map[string]json.RawMessage
	}
	_ = json.Unmarshal(r.Payload, &payload)
	detail.Realm = auditString(payload.Audit, "realm")
	if rawString(detail.MenuCode) == "" {
		detail.MenuCode = optionalCode(auditString(payload.Audit, "menuCode"))
	}
	if rawString(detail.ModuleCode) == "" {
		detail.ModuleCode = optionalCode(auditString(payload.Audit, "moduleCode"))
	}
	if rawString(detail.ActionKey) == "" {
		detail.ActionKey = optionalCode(auditString(payload.Audit, "actionKey"))
	}
	return detail
}

// PrepareAuditQuery 从原文补齐旧 MongoDB 文档的查询明细，不改变原文和 Doris 状态。
func (s *MongoEventStore) PrepareAuditQuery(ctx context.Context) error {
	missing := bson.M{"detail.realm": bson.M{"$exists": false}}
	cursor, err := s.events.Find(ctx, missing, options.Find().
		SetProjection(bson.M{"event_json": 1}).SetBatchSize(200))
	if err != nil {
		return err
	}
	defer cursor.Close(ctx)
	writes := make([]mongo.WriteModel, 0, 200)
	for cursor.Next(ctx) {
		var doc mongoAuditEvent
		if err := cursor.Decode(&doc); err != nil {
			return err
		}
		var event row
		if err := unmarshalJournalEvent(doc.Event, &event); err != nil {
			return err
		}
		writes = append(writes, mongo.NewUpdateOneModel().
			SetFilter(bson.M{"_id": doc.ID, "detail.realm": missing["detail.realm"]}).
			SetUpdate(bson.M{"$set": bson.M{"detail": event.mongoDetail()}}))
		if len(writes) == cap(writes) {
			if _, err := s.events.BulkWrite(ctx, writes); err != nil {
				return err
			}
			writes = writes[:0]
		}
	}
	if err := cursor.Err(); err != nil {
		return err
	}
	if len(writes) > 0 {
		_, err = s.events.BulkWrite(ctx, writes)
	}
	return err
}
