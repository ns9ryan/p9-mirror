package mongostore

import (
	"context"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"oa.98ent.com/p9/log-center/internal/query"
	pb "oa.98ent.com/p9/log-center/rpc/types/logcenter"
)

func (m Store) Summarize(ctx context.Context, site string, from, to time.Time, kind pb.AuditSummaryKind) (*pb.SummarizeEventsResponse, error) {
	match := mongoFilter(query.Filter{SiteCode: site, From: from, To: to, EventType: "LOGIN"})
	var groups mongo.Pipeline
	var key any
	outcome := any(bson.M{"$literal": ""})
	byDay := kind == pb.AuditSummaryKind_LOGIN_OUTCOME_BY_DAY
	switch kind {
	case pb.AuditSummaryKind_AGENTS_BY_IP, pb.AuditSummaryKind_AGENTS_BY_DEVICE:
		field := "detail.client_ip"
		if kind == pb.AuditSummaryKind_AGENTS_BY_DEVICE {
			field = "detail.udid"
		}
		match["detail.subject_type"] = "agent"
		match["detail.outcome"] = "SUCCESS"
		match["detail.actor_id"] = bson.M{"$gt": ""}
		match[field] = bson.M{"$gt": ""}
		// 同一站点下同一代理在一个 IP 或设备分组内只计一次。
		groups = append(groups, bson.D{{Key: "$group", Value: bson.M{"_id": bson.M{
			"key": "$" + field, "site": "$detail.operator_code", "actor": "$detail.actor_id",
		}}}})
		key = "$_id.key"
	case pb.AuditSummaryKind_LOGIN_OUTCOME_BY_DAY:
		key = bson.M{"$dateToString": bson.M{"format": "%Y-%m-%d", "date": "$detail.occurred_at", "timezone": "UTC"}}
		outcome = "$detail.outcome"
	case pb.AuditSummaryKind_BEHAVIOR_BY_ACTION:
		match["detail.event_type"] = "BEHAVIOR"
		match["detail.action_key"] = bson.M{"$gt": ""}
		key = "$detail.action_key"
	default:
		return nil, errors.New("invalid summary kind")
	}
	pipeline := mongo.Pipeline{bson.D{{Key: "$match", Value: match}}}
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
