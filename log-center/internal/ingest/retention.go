package ingest

import (
	"context"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const retentionCollection = "audit_retention"

func ensureRetentionCollection(ctx context.Context, db *mongo.Database) error {
	err := db.CreateCollection(ctx, retentionCollection)
	var commandError mongo.CommandError
	if errors.As(err, &commandError) && commandError.Code == 48 {
		return nil
	}
	return err
}

// AdvanceRetention records the oldest retained event for an already verified cutoff.
func (s *MongoEventStore) AdvanceRetention(ctx context.Context, cutoff time.Time) error {
	_, err := s.Database().Collection(retentionCollection).UpdateOne(ctx, bson.M{"_id": "singleton"},
		bson.M{"$max": bson.M{"retained_from": cutoff.UTC()}}, options.UpdateOne().SetUpsert(true))
	return err
}

// ImportPending saves the original delivery snapshot so normal recovery can write it to Doris.
func (s *MongoEventStore) ImportPending(ctx context.Context, id int64, fingerprint, raw []byte, createdAt time.Time) error {
	var event row
	if err := unmarshalJournalEvent(raw, &event); err != nil {
		return err
	}
	if id <= 0 || id != event.EventID || len(fingerprint) != 32 {
		return errors.New("invalid legacy pending event")
	}
	doc := mongoAuditEvent{
		ID: id, Fingerprint: fingerprint, IngestedAt: createdAt,
		Source: event.Source, Event: raw, Detail: event.mongoDetail(),
	}
	_, err := s.events.UpdateOne(ctx, bson.M{"_id": id, "fingerprint": fingerprint},
		bson.M{"$setOnInsert": doc}, options.UpdateOne().SetUpsert(true))
	return err
}
