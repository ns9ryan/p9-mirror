package report

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/segmentio/kafka-go"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	pb "oa.98ent.com/p9/log-center/rpc/types/logcenter"
)

func TestReportPublishesCatalogReferenceAndOriginalDescription(t *testing.T) {
	var messages []kafka.Message
	svc, ctx := testService(t, publishFunc(func(_ context.Context, batch ...kafka.Message) error {
		messages = append(messages, batch...)
		return nil
	}))
	const description = "  Bearer exact-value  \n"
	req := &pb.ReportEventRequest{CatalogId: 41, Source: testSource, EventType: "OPERATION", Outcome: pb.Outcome_SUCCESS,
		OccurredAtUnixMs: 1700000000000, DescriptionKey: description,
		Fields: []byte(`{"audit":{"sessionId":"opaque"},"password":"hidden"}`)}
	if result, err := svc.Report(ctx, req); err != nil || !result.GetAccepted() {
		t.Fatalf("catalog report = %v, %v", result, err)
	}
	var published envelope
	if err := json.Unmarshal(messages[0].Value, &published); err != nil {
		t.Fatal(err)
	}
	if published.Version != 2 || published.CatalogID != 41 || published.DescriptionKey != description ||
		string(published.Fields) != `{"audit":{"sessionId":"opaque"},"password":"***"}` {
		t.Fatalf("unexpected event: %s", messages[0].Value)
	}
	req.CatalogId, req.ActionKey = 0, "member.create"
	if _, err := svc.Report(ctx, req); err != nil {
		t.Fatal(err)
	}
	published = envelope{}
	if err := json.Unmarshal(messages[1].Value, &published); err != nil {
		t.Fatal(err)
	}
	if published.CatalogID != 0 || published.CatalogAction != "member.create" || published.DescriptionKey != description {
		t.Fatalf("unexpected action-key envelope: %s", messages[1].Value)
	}

	req.CatalogId = -1
	if _, err := svc.Report(ctx, req); status.Code(err) != codes.InvalidArgument || len(messages) != 2 {
		t.Fatalf("invalid catalog ID was published: %v", err)
	}
}
