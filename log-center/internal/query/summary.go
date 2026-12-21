package query

import (
	"context"
	"errors"
	"time"

	pb "oa.98ent.com/p9/log-center/rpc/types/logcenter"
)

func (d Doris) Summarize(ctx context.Context, site string, from, to time.Time, kind pb.AuditSummaryKind) (*pb.SummarizeEventsResponse, error) {
	key, outcome, count := "", "''", "COUNT(*)"
	eventType, predicates := "LOGIN", ""
	switch kind {
	case pb.AuditSummaryKind_AGENTS_BY_IP, pb.AuditSummaryKind_AGENTS_BY_DEVICE:
		key = "client_ip"
		if kind == pb.AuditSummaryKind_AGENTS_BY_DEVICE {
			key = "udid"
		}
		count = "COUNT(DISTINCT operator_code, actor_id)"
		predicates = " AND subject_type = 'agent' AND outcome = 'SUCCESS' AND actor_id <> '' AND " + key + " <> ''"
	case pb.AuditSummaryKind_LOGIN_OUTCOME_BY_DAY:
		key, outcome = "DATE_FORMAT(event_time, '%Y-%m-%d')", "outcome"
	case pb.AuditSummaryKind_BEHAVIOR_BY_ACTION:
		key, eventType = "action_key", "BEHAVIOR"
		predicates = " AND action_key <> ''"
	default:
		return nil, errors.New("invalid summary kind")
	}
	args := []any{eventType, formatTime(from), formatTime(to)}
	if site != "" {
		predicates += " AND operator_code = ?"
		args = append(args, site)
	}
	statement := "SELECT " + key + " AS bucket_key, " + outcome + " AS bucket_outcome, " + count + " AS bucket_count" +
		" FROM api_events WHERE event_type = ? AND event_time >= ? AND event_time < ?" + predicates +
		" GROUP BY bucket_key"
	if kind == pb.AuditSummaryKind_LOGIN_OUTCOME_BY_DAY {
		statement += ", bucket_outcome ORDER BY bucket_key, bucket_outcome"
	} else {
		statement += " ORDER BY bucket_count DESC, bucket_key LIMIT 100"
	}
	rows, err := d.DB.QueryContext(ctx, statement, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := &pb.SummarizeEventsResponse{}
	for rows.Next() {
		bucket := &pb.AuditSummaryBucket{}
		if err := rows.Scan(&bucket.Key, &bucket.Outcome, &bucket.Count); err != nil {
			return nil, err
		}
		result.Buckets = append(result.Buckets, bucket)
	}
	return result, rows.Err()
}
