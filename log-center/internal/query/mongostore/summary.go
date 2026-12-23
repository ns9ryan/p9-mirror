// 本文件负责MongoDB 的审计汇总查询。
package mongostore

import (
	"context"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"oa.98ent.com/p9/log-center/internal/mongomodel"
	"oa.98ent.com/p9/log-center/internal/query"
	pb "oa.98ent.com/p9/log-center/rpc/types/logcenter"
)

// Summarize 在 MongoDB 执行聚合，字段引用与列表筛选共用 BSON 模型。
func (m Store) Summarize(ctx context.Context, site string, from, to time.Time, kind pb.AuditSummaryKind) (*pb.SummarizeEventsResponse, error) {
	detail := mongomodel.EventColl.DetailF()
	eventType := "LOGIN"
	if kind == pb.AuditSummaryKind_BEHAVIOR_BY_ACTION {
		eventType = "BEHAVIOR"
	}
	match := mongoFilters(query.Filter{SiteCode: site, From: from, To: to, EventType: eventType})
	var groups mongo.Pipeline
	var key any
	outcome := any(bson.M{"$literal": ""})
	byDay := kind == pb.AuditSummaryKind_LOGIN_OUTCOME_BY_DAY
	switch kind {
	case pb.AuditSummaryKind_AGENTS_BY_IP, pb.AuditSummaryKind_AGENTS_BY_DEVICE:
		field := detail.ClientIPF()
		if kind == pb.AuditSummaryKind_AGENTS_BY_DEVICE {
			field = detail.UDIDF()
		}
		match = append(match, detail.SubjectTypeF().Eq("agent"), detail.OutcomeF().Eq("SUCCESS"),
			detail.ActorIDF().Gt(""), field.Gt(""))
		// 同一站点下同一代理在一个 IP 或设备分组内只计一次。
		groups = append(groups, bson.D{{Key: "$group", Value: bson.M{"_id": bson.M{
			"key": "$" + field.FullName(), "site": "$" + detail.OperatorCodeF().FullName(), "actor": "$" + detail.ActorIDF().FullName(),
		}}}})
		key = "$_id.key"
	case pb.AuditSummaryKind_LOGIN_OUTCOME_BY_DAY:
		key = bson.M{"$dateToString": bson.M{"format": "%Y-%m-%d", "date": "$" + detail.OccurredAtF().FullName(), "timezone": "UTC"}}
		outcome = "$" + detail.OutcomeF().FullName()
	case pb.AuditSummaryKind_BEHAVIOR_BY_ACTION:
		match = append(match, detail.ActionKeyF().Gt(""))
		key = "$" + detail.ActionKeyF().FullName()
	default:
		return nil, errors.New("invalid summary kind")
	}
	pipeline := mongo.Pipeline{bson.D{{Key: "$match", Value: matchDocument(match)}}}
	pipeline = append(pipeline, groups...)
	pipeline = append(pipeline, bson.D{{Key: "$group", Value: bson.M{
		"_id": bson.M{"key": key, "outcome": outcome}, "count": bson.M{"$sum": 1},
	}}})
	if byDay {
		pipeline = append(pipeline, bson.D{{Key: "$sort", Value: bson.D{{Key: "_id.key", Value: 1}, {Key: "_id.outcome", Value: 1}}}})
	} else {
		pipeline = append(pipeline, bson.D{{Key: "$sort", Value: bson.D{{Key: "count", Value: -1}, {Key: "_id.key", Value: 1}}}},
			bson.D{{Key: "$limit", Value: 100}})
	}
	cursor, err := m.Events.Aggregate(ctx, pipeline)
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)
	result := &pb.SummarizeEventsResponse{}
	for cursor.Next(ctx) {
		var row struct {
			ID    struct{ Key, Outcome string } `bson:"_id"`
			Count int64                         `bson:"count"`
		}
		if err := cursor.Decode(&row); err != nil {
			return nil, err
		}
		result.Buckets = append(result.Buckets, &pb.AuditSummaryBucket{Key: row.ID.Key, Outcome: row.ID.Outcome, Count: row.Count})
	}
	return result, cursor.Err()
}
