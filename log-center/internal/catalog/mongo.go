package catalog

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"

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

func NewMongoRepository(db *mongo.Database) *MongoRepository {
	return &MongoRepository{
		entries: db.Collection("api_event_catalog"), counters: db.Collection("catalog_counters"),
	}
}

func (r *MongoRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.entries.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "source", Value: 1}, {Key: "action_key", Value: 1}},
		Options: options.Index().SetName("source_action").SetUnique(true),
	})
	return err
}

func (r *MongoRepository) SeedDefaults(ctx context.Context) error {
	var docs []Document
	if err := json.Unmarshal(defaultEntries, &docs); err != nil {
		return err
	}
	for _, doc := range docs {
		key := actionFilter(doc.Source, doc.ActionKey)
		err := r.entries.FindOne(ctx, key, options.FindOne().SetProjection(bson.M{"_id": 1})).Err()
		if err == nil {
			continue
		}
		if !errors.Is(err, mongo.ErrNoDocuments) {
			return err
		}
		var counter struct{ Next int64 }
		err = r.counters.FindOneAndUpdate(ctx, bson.M{"_id": "api_event_catalog"}, bson.M{"$inc": bson.M{"next": int64(1)}},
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

// ImportSnapshot keeps existing catalog IDs and detects conflicting target data.
func (r *MongoRepository) ImportSnapshot(ctx context.Context, docs []Document) error {
	var maxID int64
	for _, doc := range docs {
		if doc.ID <= 0 || doc.Source == "" || doc.ActionKey == "" {
			return fmt.Errorf("invalid catalog snapshot entry %d", doc.ID)
		}
		maxID = max(maxID, doc.ID)
	}
	if maxID > 0 {
		if _, err := r.counters.UpdateOne(ctx, bson.M{"_id": "api_event_catalog"}, bson.M{"$max": bson.M{"next": maxID}},
			options.UpdateOne().SetUpsert(true)); err != nil {
			return err
		}
	}
	for _, doc := range docs {
		key := actionFilter(doc.Source, doc.ActionKey)
		key["_id"] = doc.ID
		if _, err := r.entries.UpdateOne(ctx, key, bson.M{"$setOnInsert": doc}, options.UpdateOne().SetUpsert(true)); err != nil {
			return fmt.Errorf("import catalog ID %d: %w", doc.ID, err)
		}
	}
	return nil
}

func actionFilter(source, action string) bson.M {
	return bson.M{"source": source, "action_key": action}
}

func (r *MongoRepository) Lookup(ctx context.Context, ids []int64) (map[int64]Entry, error) {
	entries := make(map[int64]Entry, len(ids))
	if len(ids) == 0 {
		return entries, nil
	}
	docs, err := r.find(ctx, bson.M{"_id": bson.M{"$in": ids}})
	for _, doc := range docs {
		entries[doc.ID] = doc.entry()
	}
	return entries, err
}

func (r *MongoRepository) LookupActions(ctx context.Context, refs []ActionRef) (map[ActionRef]Entry, error) {
	entries := make(map[ActionRef]Entry, len(refs))
	if len(refs) == 0 {
		return entries, nil
	}
	filters := make([]bson.M, len(refs))
	for i, ref := range refs {
		filters[i] = actionFilter(ref.Source, ref.ActionKey)
	}
	docs, err := r.find(ctx, bson.M{"$or": filters})
	for _, doc := range docs {
		entries[ActionRef{Source: doc.Source, ActionKey: doc.ActionKey}] = doc.entry()
	}
	return entries, err
}

func (r *MongoRepository) find(ctx context.Context, filter bson.M) ([]Document, error) {
	cursor, err := r.entries.Find(ctx, filter)
	if err != nil {
		return nil, err
	}
	var docs []Document
	err = cursor.All(ctx, &docs)
	return docs, err
}

func (d Document) entry() Entry {
	return Entry{Source: d.Source, EventType: d.EventType, Enabled: d.Enabled, Classification: Classification{
		ID: d.ID, ModuleCode: d.ModuleCode, MenuCode: d.MenuCode, ActionKey: d.ActionKey, ActionName: d.ActionName,
		DisplayKey: d.DisplayKey, DisplayRules: d.DisplayRules, IngestRules: d.IngestRules,
	}}
}
