package ingest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
	"go.mongodb.org/mongo-driver/v2/mongo/writeconcern"
	"oa.98ent.com/p9/log-center/internal/dbpool"
)

// MongoEventStore 将审计事件和 Doris 补写状态保存在同一文档中。
type MongoEventStore struct {
	client     *mongo.Client
	events     *mongo.Collection
	rejections *mongo.Collection
}

type mongoAuditEvent struct {
	ID           int64     `bson:"_id"`
	Fingerprint  []byte    `bson:"fingerprint"`
	DorisWritten bool      `bson:"doris_written"`
	IngestedAt   time.Time `bson:"ingested_at"`
	Source       string    `bson:"source"`
	Event        []byte    `bson:"event_json"`
	Detail       apiEvent  `bson:"detail"`
}

func OpenMongoEventStore(ctx context.Context, uri, database string, pool dbpool.MongoConfig) (*MongoEventStore, error) {
	if err := pool.Validate(); err != nil {
		return nil, err
	}
	// 首写、目录查询和补写状态共用同一个 Client。显式池参数优先于 URI 中的同名参数。
	client, err := mongo.Connect(options.Client().ApplyURI(uri).
		SetMaxPoolSize(pool.MaxPoolSize).
		SetMinPoolSize(pool.MinPoolSize).
		SetMaxConnIdleTime(pool.MaxConnIdleTime).
		SetWriteConcern(writeconcern.Majority()).
		SetBSONOptions(&options.BSONOptions{UseJSONStructTags: true}))
	if err != nil {
		return nil, errors.New("invalid audit MongoDB configuration")
	}
	db := client.Database(database)
	store := &MongoEventStore{
		client: client, events: db.Collection("audit_events"),
		rejections: db.Collection("ingest_rejections"),
	}
	if err := client.Ping(ctx, readpref.Primary()); err != nil {
		_ = client.Disconnect(context.Background())
		return nil, fmt.Errorf("cannot connect to audit MongoDB (%s)", databaseErrorCode(err))
	}
	if err := store.ensureIndexes(ctx); err != nil {
		_ = client.Disconnect(context.Background())
		return nil, fmt.Errorf("cannot initialize audit MongoDB indexes (%s)", databaseErrorCode(err))
	}
	if err := ensureRetentionCollection(ctx, db); err != nil {
		_ = client.Disconnect(context.Background())
		return nil, fmt.Errorf("cannot initialize audit MongoDB retention (%s)", databaseErrorCode(err))
	}
	return store, nil
}

func (s *MongoEventStore) Close(ctx context.Context) error { return s.client.Disconnect(ctx) }

func (s *MongoEventStore) Database() *mongo.Database { return s.events.Database() }

func (s *MongoEventStore) ensureIndexes(ctx context.Context) error {
	// 创建索引时会补建缺失的集合。服务重启时重复执行不会删除已有数据。
	indexes := []mongo.IndexModel{
		{Keys: bson.D{{Key: "doris_written", Value: 1}, {Key: "_id", Value: 1}},
			Options: options.Index().SetName("doris_pending").SetPartialFilterExpression(bson.M{"doris_written": false})},
		{Keys: bson.D{{Key: "detail.event_type", Value: 1}, {Key: "detail.occurred_at", Value: -1}, {Key: "_id", Value: -1}},
			Options: options.Index().SetName("event_type_time")},
		{Keys: bson.D{{Key: "detail.occurred_at", Value: 1}, {Key: "_id", Value: 1}},
			Options: options.Index().SetName("event_time")},
		{Keys: bson.D{{Key: "detail.operator_code", Value: 1}, {Key: "detail.event_type", Value: 1}, {Key: "detail.occurred_at", Value: -1}, {Key: "_id", Value: -1}},
			Options: options.Index().SetName("site_type_time")},
		// 站点、事件类型、模块先做等值匹配，再按时间范围和事件 ID 倒序分页。
		// realm 在单个部署内区分度低，站点权限仍由查询条件校验。
		{Keys: bson.D{{Key: "detail.operator_code", Value: 1}, {Key: "detail.event_type", Value: 1}, {Key: "detail.module_code", Value: 1}, {Key: "detail.occurred_at", Value: -1}, {Key: "_id", Value: -1}},
			Options: options.Index().SetName("site_type_module_time")},
		{Keys: bson.D{{Key: "detail.operator_code", Value: 1}, {Key: "detail.account", Value: 1}},
			Options: options.Index().SetName("site_login_account").SetPartialFilterExpression(bson.M{"detail.event_type": "LOGIN"})},
		{Keys: bson.D{{Key: "detail.operator_code", Value: 1}, {Key: "detail.target_id", Value: 1}},
			Options: options.Index().SetName("site_target")},
	}
	if _, err := s.events.Indexes().CreateMany(ctx, indexes); err != nil {
		return err
	}
	_, err := s.rejections.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "topic", Value: 1}, {Key: "partition", Value: 1}, {Key: "message_offset", Value: 1}},
		Options: options.Index().SetName("kafka_position").SetUnique(true),
	})
	return err
}

func (s *MongoEventStore) existing(ctx context.Context, ids []int64) (map[int64]bool, error) {
	cursor, err := s.events.Find(ctx, bson.M{"_id": bson.M{"$in": ids}}, options.Find().SetProjection(bson.M{"_id": 1}))
	if err != nil {
		return nil, err
	}
	var docs []struct {
		ID int64 `bson:"_id"`
	}
	if err := cursor.All(ctx, &docs); err != nil {
		return nil, err
	}
	existing := make(map[int64]bool, len(docs))
	for _, doc := range docs {
		existing[doc.ID] = true
	}
	return existing, nil
}

func (s *MongoEventStore) stage(ctx context.Context, batch []delivery, kafkaMode bool) ([]row, error) {
	pending := make([]row, 0, len(batch))
	queued := make(map[int64]bool, len(batch))
	for i := range batch {
		d := &batch[i]
		position := bson.M{"topic": d.message.Topic, "partition": d.message.Partition, "message_offset": d.message.Offset}
		if kafkaMode {
			var rejected struct{ Reason string }
			err := s.rejections.FindOne(ctx, position).Decode(&rejected)
			if err == nil {
				d.rejection = rejected.Reason
				continue
			}
			if !errors.Is(err, mongo.ErrNoDocuments) {
				return nil, err
			}
		}
		if d.event.EventID > 0 {
			doc, err := s.loadOrInsert(ctx, *d)
			switch {
			case errors.Is(err, mongo.ErrNoDocuments):
			case err != nil:
				return nil, err
			case !bytes.Equal(doc.Fingerprint, d.fingerprint[:]):
				d.rejection = "event_id_conflict"
			default:
				d.rejection = ""
				if !doc.DorisWritten && !queued[doc.ID] {
					var event row
					if err := unmarshalJournalEvent(doc.Event, &event); err != nil {
						return nil, err
					}
					pending = append(pending, event)
					queued[doc.ID] = true
				}
			}
		}
		if kafkaMode && d.rejection != "" {
			_, err := s.rejections.UpdateOne(ctx, position, bson.M{"$setOnInsert": bson.M{
				"reason": d.rejection, "rejected_at": time.Now().UTC(),
			}}, options.UpdateOne().SetUpsert(true))
			if err != nil {
				return nil, err
			}
		}
	}
	return pending, nil
}

func (s *MongoEventStore) loadOrInsert(ctx context.Context, d delivery) (mongoAuditEvent, error) {
	filter := bson.M{"_id": d.event.EventID}
	var doc mongoAuditEvent
	if d.rejection == "" {
		raw, err := json.Marshal(d.event)
		if err != nil {
			return doc, err
		}
		initial := mongoAuditEvent{
			ID: d.event.EventID, Fingerprint: d.fingerprint[:], IngestedAt: time.Now().UTC(),
			Source: d.event.Source, Event: raw, Detail: d.event.mongoDetail(),
		}
		err = s.events.FindOneAndUpdate(ctx, filter, bson.M{"$setOnInsert": initial},
			options.FindOneAndUpdate().SetUpsert(true).SetReturnDocument(options.After)).Decode(&doc)
		if !mongo.IsDuplicateKeyError(err) {
			return doc, err
		}
	}
	err := s.events.FindOne(ctx, filter).Decode(&doc)
	return doc, err
}

func (s *MongoEventStore) unwritten(ctx context.Context, limit int) ([]row, error) {
	cursor, err := s.events.Find(ctx, bson.M{"doris_written": false}, options.Find().
		SetSort(bson.D{{Key: "_id", Value: 1}}).SetLimit(int64(limit)).SetProjection(bson.M{"event_json": 1}))
	if err != nil {
		return nil, err
	}
	var docs []mongoAuditEvent
	if err := cursor.All(ctx, &docs); err != nil {
		return nil, err
	}
	events := make([]row, len(docs))
	for i, doc := range docs {
		if err := unmarshalJournalEvent(doc.Event, &events[i]); err != nil {
			return nil, err
		}
	}
	return events, nil
}

func (s *MongoEventStore) markWritten(ctx context.Context, events []row) error {
	ids := make([]int64, len(events))
	for i, event := range events {
		ids[i] = event.EventID
	}
	_, err := s.events.UpdateMany(ctx, bson.M{"_id": bson.M{"$in": ids}},
		bson.M{"$set": bson.M{"doris_written": true}})
	return err
}
