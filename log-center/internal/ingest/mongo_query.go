// 本文件负责基于审计原文生成 MongoDB 查询字段。
package ingest

import (
	"context"
	"encoding/json"

	"github.com/xpwu/go-mongodb/filter"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"oa.98ent.com/p9/log-center/internal/mongomodel"
)

// mongoDetail 生成 MongoDB 查询明细并兼容历史分类字段。
func (r row) mongoDetail() mongomodel.Detail {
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
	return mongomodel.Detail(detail)
}

// PrepareAuditQuery 从原文补齐旧 MongoDB 文档的查询明细，不改变原文和 Doris 状态。
func (s *MongoEventStore) PrepareAuditQuery(ctx context.Context) error {
	f := mongomodel.EventColl
	missing := f.DetailF().RealmF().NotExist()
	cursor, err := s.events.Find(ctx, missing.ToBsonD(), options.Find().
		SetProjection(bson.M{f.EventF().FullName(): 1}).SetBatchSize(200))
	if err != nil {
		return err
	}
	defer cursor.Close(ctx)
	writes := make([]mongo.WriteModel, 0, 200)
	for cursor.Next(ctx) {
		var doc mongomodel.Event
		if err := cursor.Decode(&doc); err != nil {
			return err
		}
		var event row
		if err := unmarshalJournalEvent(doc.Event, &event); err != nil {
			return err
		}
		writes = append(writes, mongo.NewUpdateOneModel().
			SetFilter(filter.And(f.IDF().Eq(doc.ID), missing).ToBsonD()).
			SetUpdate(f.DetailF().Set(event.mongoDetail()).ToBsonM()))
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
