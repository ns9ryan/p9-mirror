// 本文件负责MongoDB 中 Doris 待写快照及完成状态的存取。
package ingest

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"oa.98ent.com/p9/log-center/internal/mongomodel"
)

// MongoDB 提供待写事件快照并记录 Doris 补写进度。
func (s *MongoEventStore) unwritten(ctx context.Context, limit int) ([]row, error) {
	cursor, err := s.events.Find(ctx, mongomodel.EventColl.DorisWrittenF().Eq(false).ToBsonD(), options.Find().
		SetSort(bson.D{{Key: mongomodel.EventColl.IDF().FullName(), Value: 1}}).SetLimit(int64(limit)).SetProjection(bson.M{mongomodel.EventColl.EventF().FullName(): 1}))
	if err != nil {
		return nil, err
	}
	var docs []mongomodel.Event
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

// markWritten 在 MongoDB 批量标记已经完成 Doris 补写的事件。
func (s *MongoEventStore) markWritten(ctx context.Context, events []row) error {
	ids := make([]int64, len(events))
	for i, event := range events {
		ids[i] = event.EventID
	}
	_, err := s.events.UpdateMany(ctx, mongomodel.EventColl.IDF().In(ids).ToBsonD(),
		mongomodel.EventColl.DorisWrittenF().Set(true).ToBsonM())
	return err
}
