// 本文件负责MongoDB 审计目录、默认条目和计数器持久化。
package catalog

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"

	"github.com/xpwu/go-mongodb/fields"
	"github.com/xpwu/go-mongodb/filter"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

//go:embed default_entries.json
var defaultEntries []byte

type MongoRepository struct {
	entries  *mongo.Collection
	counters *mongo.Collection
}

type Document struct {
	ID           int64           `bson:"_id" json:"catalog_id"`
	Source       string          `bson:"source" json:"source"`
	EventType    string          `bson:"event_type" json:"event_type"`
	ActionKey    string          `bson:"action_key" json:"action_key"`
	ModuleCode   string          `bson:"module_code" json:"module_code"`
	MenuCode     string          `bson:"menu_code" json:"menu_code"`
	ActionName   string          `bson:"action_name" json:"action_name"`
	DisplayKey   string          `bson:"display_key" json:"display_key"`
	DisplayRules json.RawMessage `bson:"display_rules" json:"display_rules"`
	IngestRules  json.RawMessage `bson:"ingest_rules" json:"ingest_rules"`
	Enabled      bool            `bson:"enabled" json:"enabled"`
}

// 目录先按来源和动作键查找，首次写入时才分配目录 ID。
var (
	catalogID     = fields.NewBaseField[int64]("_id")
	catalogSource = fields.NewBaseField[string]("source")
	catalogAction = fields.NewBaseField[string]("action_key")
	counterID     = fields.NewBaseField[string]("_id")
	counterNext   = fields.NewBaseField[int64]("next")
)

// NewMongoRepository 绑定审计目录和计数器集合。
func NewMongoRepository(db *mongo.Database) *MongoRepository {
	return &MongoRepository{
		entries: db.Collection("api_event_catalog"), counters: db.Collection("catalog_counters"),
	}
}

// EnsureIndexes 在审计目录中建立来源与动作键的唯一索引。
func (r *MongoRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.entries.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: catalogSource.FullName(), Value: 1}, {Key: catalogAction.FullName(), Value: 1}},
		Options: options.Index().SetName("source_action").SetUnique(true),
	})
	return err
}

// SeedDefaults 为缺失的默认目录项分配 ID 并写入。
func (r *MongoRepository) SeedDefaults(ctx context.Context) error {
	var docs []Document
	if err := json.Unmarshal(defaultEntries, &docs); err != nil {
		return err
	}
	for _, doc := range docs {
		key := actionFilter(doc.Source, doc.ActionKey).ToBsonD()
		err := r.entries.FindOne(ctx, key, options.FindOne().SetProjection(bson.M{catalogID.FullName(): 1})).Err()
		if err == nil {
			continue
		}
		if !errors.Is(err, mongo.ErrNoDocuments) {
			return err
		}
		var counter struct{ Next int64 }
		err = r.counters.FindOneAndUpdate(ctx, counterID.Eq("api_event_catalog").ToBsonD(), counterNext.Inc(1).ToBsonM(),
			options.FindOneAndUpdate().SetUpsert(true).SetReturnDocument(options.After)).Decode(&counter)
		if err != nil {
			return err
		}
		doc.ID = counter.Next
		_, err = r.entries.UpdateOne(ctx, key, bson.M{"$setOnInsert": doc}, options.UpdateOne().SetUpsert(true))
		if mongo.IsDuplicateKeyError(err) && r.entries.FindOne(ctx, key).Err() == nil {
			continue
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// actionFilter 构造来源和动作键的组合查询条件。
func actionFilter(source, action string) filter.Filter {
	return filter.And(catalogSource.Eq(source), catalogAction.Eq(action))
}

// Lookup 按目录 ID 批量查找审计目录项。
func (r *MongoRepository) Lookup(ctx context.Context, ids []int64) (map[int64]Entry, error) {
	entries := make(map[int64]Entry, len(ids))
	if len(ids) == 0 {
		return entries, nil
	}
	docs, err := r.find(ctx, catalogID.In(ids).ToBsonD())
	for _, doc := range docs {
		entries[doc.ID] = doc.entry()
	}
	return entries, err
}

// LookupActions 按来源和动作键批量查找审计目录项。
func (r *MongoRepository) LookupActions(ctx context.Context, refs []ActionRef) (map[ActionRef]Entry, error) {
	entries := make(map[ActionRef]Entry, len(refs))
	if len(refs) == 0 {
		return entries, nil
	}
	filters := make([]filter.Filter, len(refs))
	for i, ref := range refs {
		filters[i] = actionFilter(ref.Source, ref.ActionKey)
	}
	docs, err := r.find(ctx, filter.Or(filters...).ToBsonD())
	for _, doc := range docs {
		entries[ActionRef{Source: doc.Source, ActionKey: doc.ActionKey}] = doc.entry()
	}
	return entries, err
}

// find 执行目录查询并解码匹配的文档。
func (r *MongoRepository) find(ctx context.Context, filter bson.D) ([]Document, error) {
	cursor, err := r.entries.Find(ctx, filter)
	if err != nil {
		return nil, err
	}
	var docs []Document
	err = cursor.All(ctx, &docs)
	return docs, err
}

// entry 把目录文档转换为摄取流程使用的分类信息。
func (d Document) entry() Entry {
	return Entry{Source: d.Source, EventType: d.EventType, Enabled: d.Enabled, Classification: Classification{
		ID: d.ID, ModuleCode: d.ModuleCode, MenuCode: d.MenuCode, ActionKey: d.ActionKey, ActionName: d.ActionName,
		DisplayKey: d.DisplayKey, DisplayRules: d.DisplayRules, IngestRules: d.IngestRules,
	}}
}
