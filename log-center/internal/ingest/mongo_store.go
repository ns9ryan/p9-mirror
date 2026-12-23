// 本文件负责MongoDB 审计事件首写、去重和索引。
package ingest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/xpwu/go-mongodb/fields"
	"github.com/xpwu/go-mongodb/filter"
	"github.com/xpwu/go-mongodb/updater"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
	"go.mongodb.org/mongo-driver/v2/mongo/writeconcern"
	"oa.98ent.com/p9/log-center/internal/dbpool"
	"oa.98ent.com/p9/log-center/internal/mongomodel"
)

// MongoEventStore 将审计事件和 Doris 补写状态保存在同一文档中。
type MongoEventStore struct {
	client     *mongo.Client
	events     *mongo.Collection
	rejections *mongo.Collection
}

// OpenMongoEventStore 连接 MongoDB 并准备审计集合和索引。
func OpenMongoEventStore(ctx context.Context, clientOptions *options.ClientOptions, database string, pool dbpool.MongoConfig) (*MongoEventStore, error) {
	if err := pool.Validate(); err != nil {
		return nil, err
	}
	// 首写、目录查询和补写状态共用同一个 Client。显式池参数优先于 URI 中的同名参数。
	client, err := mongo.Connect(clientOptions.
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
	return store, nil
}

// Close 断开事件存储的 MongoDB 客户端连接。
func (s *MongoEventStore) Close(ctx context.Context) error { return s.client.Disconnect(ctx) }

// Database 返回事件存储使用的 MongoDB 数据库。
func (s *MongoEventStore) Database() *mongo.Database { return s.events.Database() }

// ensureIndexes 建立审计查询、待写扫描和拒绝记录去重所需的索引。
func (s *MongoEventStore) ensureIndexes(ctx context.Context) error {
	// 创建索引时会补建缺失的集合。服务重启时重复执行不会删除已有数据。
	event := mongomodel.EventColl
	detail := event.DetailF()
	indexes := []mongo.IndexModel{
		{Keys: bson.D{{Key: event.DorisWrittenF().FullName(), Value: 1}, {Key: event.IDF().FullName(), Value: 1}},
			Options: options.Index().SetName("doris_pending").SetPartialFilterExpression(mongomodel.EventColl.DorisWrittenF().Eq(false).ToBsonD())},
		{Keys: bson.D{{Key: detail.EventTypeF().FullName(), Value: 1}, {Key: detail.OccurredAtF().FullName(), Value: -1}, {Key: event.IDF().FullName(), Value: -1}},
			Options: options.Index().SetName("event_type_time")},
		{Keys: bson.D{{Key: detail.OccurredAtF().FullName(), Value: 1}, {Key: event.IDF().FullName(), Value: 1}},
			Options: options.Index().SetName("event_time")},
		{Keys: bson.D{{Key: detail.OperatorCodeF().FullName(), Value: 1}, {Key: detail.EventTypeF().FullName(), Value: 1}, {Key: detail.OccurredAtF().FullName(), Value: -1}, {Key: event.IDF().FullName(), Value: -1}},
			Options: options.Index().SetName("site_type_time")},
		// 站点、事件类型、模块先做等值匹配，再按时间范围和事件 ID 倒序分页。
		// realm 在单个部署内区分度低，站点权限仍由查询条件校验。
		{Keys: bson.D{{Key: detail.OperatorCodeF().FullName(), Value: 1}, {Key: detail.EventTypeF().FullName(), Value: 1}, {Key: detail.ModuleCodeF().FullName(), Value: 1}, {Key: detail.OccurredAtF().FullName(), Value: -1}, {Key: event.IDF().FullName(), Value: -1}},
			Options: options.Index().SetName("site_type_module_time")},
		{Keys: bson.D{{Key: detail.OperatorCodeF().FullName(), Value: 1}, {Key: detail.AccountF().FullName(), Value: 1}},
			Options: options.Index().SetName("site_login_account").SetPartialFilterExpression(detail.EventTypeF().Eq("LOGIN").ToBsonD())},
		{Keys: bson.D{{Key: detail.OperatorCodeF().FullName(), Value: 1}, {Key: detail.TargetIDF().FullName(), Value: 1}},
			Options: options.Index().SetName("site_target")},
	}
	if _, err := s.events.Indexes().CreateMany(ctx, indexes); err != nil {
		return err
	}
	_, err := s.rejections.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: rejectionTopic.FullName(), Value: 1}, {Key: rejectionPartition.FullName(), Value: 1}, {Key: rejectionOffset.FullName(), Value: 1}},
		Options: options.Index().SetName("kafka_position").SetUnique(true),
	})
	return err
}

// existing 批量查询已持久化的事件 ID。
func (s *MongoEventStore) existing(ctx context.Context, ids []int64) (map[int64]bool, error) {
	cursor, err := s.events.Find(ctx, mongomodel.EventColl.IDF().In(ids).ToBsonD(), options.Find().SetProjection(bson.M{mongomodel.EventColl.IDF().FullName(): 1}))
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

// Kafka 拒绝记录以消息位置为键，重放时沿用已持久化的拒绝原因。
var (
	rejectionTopic     = fields.NewBaseField[string]("topic")
	rejectionPartition = fields.NewBaseField[int]("partition")
	rejectionOffset    = fields.NewBaseField[int64]("message_offset")
	rejectionReason    = fields.NewBaseField[string]("reason")
	rejectedAt         = fields.NewBaseField[time.Time]("rejected_at")
)

// stage 持久化一批审计事件及需要保留的消息拒绝结果。
func (s *MongoEventStore) stage(ctx context.Context, batch []delivery, recordRejections bool) error {
	for i := range batch {
		d := &batch[i]
		var position bson.D
		if recordRejections {
			position = filter.And(rejectionTopic.Eq(d.position.topic), rejectionPartition.Eq(d.position.partition), rejectionOffset.Eq(d.position.offset)).ToBsonD()
			var rejected struct{ Reason string }
			err := s.rejections.FindOne(ctx, position).Decode(&rejected)
			if err == nil {
				d.rejection = rejected.Reason
				continue
			}
			if !errors.Is(err, mongo.ErrNoDocuments) {
				return err
			}
		}
		if d.event.EventID > 0 {
			doc, err := s.loadOrInsert(ctx, *d)
			switch {
			case errors.Is(err, mongo.ErrNoDocuments):
			case err != nil:
				return err
			case !bytes.Equal(doc.Fingerprint, d.fingerprint[:]):
				d.rejection = "event_id_conflict"
			default:
				d.rejection = ""
			}
		}
		if recordRejections && d.rejection != "" {
			_, err := s.rejections.UpdateOne(ctx, position, updater.Batch(rejectionReason.SetOnInsert(d.rejection), rejectedAt.SetOnInsert(time.Now().UTC())).ToBsonM(), options.UpdateOne().SetUpsert(true))
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// loadOrInsert 以事件 ID 首次写入审计快照或读取已存在的记录。
func (s *MongoEventStore) loadOrInsert(ctx context.Context, d delivery) (mongomodel.Event, error) {
	filter := mongomodel.EventColl.IDF().Eq(d.event.EventID).ToBsonD()
	var doc mongomodel.Event
	if d.rejection == "" {
		raw, err := json.Marshal(d.event)
		if err != nil {
			return doc, err
		}
		initial := mongomodel.Event{
			ID: d.event.EventID, Fingerprint: d.fingerprint[:], IngestedAt: time.Now().UTC(),
			Source: d.event.Source, Event: raw, Detail: d.event.mongoDetail(),
		}
		err = s.events.FindOneAndUpdate(ctx, filter, insertEventUpdate(initial),
			options.FindOneAndUpdate().SetUpsert(true).SetReturnDocument(options.After)).Decode(&doc)
		if !mongo.IsDuplicateKeyError(err) {
			return doc, err
		}
	}
	err := s.events.FindOne(ctx, filter).Decode(&doc)
	return doc, err
}

// insertEventUpdate 只在首次落库时保存事件。重放继续使用原始快照、指纹和补写状态。
func insertEventUpdate(doc mongomodel.Event) bson.M {
	f := mongomodel.EventColl
	// 明确使用 []byte，保持现有 BSON Binary 编码。
	fingerprint := fields.NewBaseField[[]byte](f.FingerprintF().FullName())
	eventJSON := fields.NewBaseField[[]byte](f.EventF().FullName())
	return updater.Batch(
		f.IDF().SetOnInsert(doc.ID),
		fingerprint.SetOnInsert(doc.Fingerprint),
		f.DorisWrittenF().SetOnInsert(doc.DorisWritten),
		f.IngestedAtF().SetOnInsert(doc.IngestedAt),
		f.SourceF().SetOnInsert(doc.Source),
		eventJSON.SetOnInsert(doc.Event),
		f.DetailF().SetOnInsert(doc.Detail),
	).ToBsonM()
}
