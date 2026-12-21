package report

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"oa.98ent.com/p9/log-center/rpc/internal/event"
	pb "oa.98ent.com/p9/log-center/rpc/types/logcenter"

	"github.com/segmentio/kafka-go"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const testSource = "log-center-integration-test"

type publishFunc func(context.Context, ...kafka.Message) error

func (f publishFunc) WriteMessages(ctx context.Context, messages ...kafka.Message) error {
	return f(ctx, messages...)
}

func testService(t *testing.T, publisher Publisher) (*Service, context.Context) {
	t.Helper()
	events, err := event.NewBuilder(1023)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := New(events, publisher,
		"synthetic-test-signing-key-only-for-tests", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return svc, context.Background()
}

func reserve(t *testing.T, svc *Service, ctx context.Context, count uint32) []*pb.EventReservation {
	t.Helper()
	result, err := svc.Reserve(ctx, &pb.ReserveEventIdsRequest{Source: testSource, Count: count})
	if err != nil {
		t.Fatal(err)
	}
	return result.GetReservations()
}

func testEvent(reservation *pb.EventReservation) *pb.ReportEventRequest {
	return &pb.ReportEventRequest{
		Source: testSource, Reservation: reservation, EventType: "OPERATION",
		Outcome: pb.Outcome_UNKNOWN, OccurredAtUnixMs: 1700000000000,
		Fields: []byte(`{"nested":{"token":"synthetic-secret","message":"two  spaces\nnext"}}`),
	}
}

func TestReportRetryUsesSameIDAndWaitsForConfirmation(t *testing.T) {
	var messages []kafka.Message
	svc, ctx := testService(t, publishFunc(func(_ context.Context, batch ...kafka.Message) error {
		messages = append(messages, batch...)
		if len(messages) == 1 {
			return errors.New("broker acknowledgement unavailable")
		}
		return nil
	}))
	req := testEvent(reserve(t, svc, ctx, 1)[0])
	first, err := svc.Report(ctx, req)
	if status.Code(err) != codes.Unavailable || first != nil {
		t.Fatalf("unconfirmed report = %v, %v", first, err)
	}
	retry, err := svc.Report(ctx, req)
	if err != nil || !retry.GetAccepted() || retry.GetEventId() != req.GetReservation().GetEventId() || retry.GetTraceId() != req.GetReservation().GetTraceId() {
		t.Fatalf("confirmed retry = %v, %v", retry, err)
	}
	if string(messages[0].Key) != string(messages[1].Key) || string(messages[0].Value) != string(messages[1].Value) {
		t.Fatal("retry changed the Kafka record")
	}
	value := string(messages[0].Value)
	if strings.Contains(value, "synthetic-secret") || !strings.Contains(value, `"outcome":"UNKNOWN"`) {
		t.Fatalf("unexpected payload %s", value)
	}
}

func TestBatchValidationAndPartialConfirmation(t *testing.T) {
	publishes := 0
	svc, ctx := testService(t, publishFunc(func(_ context.Context, _ ...kafka.Message) error {
		publishes++
		return kafka.WriteErrors{nil, errors.New("partition write failed")}
	}))
	reservations := reserve(t, svc, ctx, 2)
	first, second := testEvent(reservations[0]), testEvent(reservations[1])
	second.Outcome = pb.Outcome_OUTCOME_UNSPECIFIED
	if _, err := svc.Batch(ctx, []*pb.ReportEventRequest{first, second}); status.Code(err) != codes.InvalidArgument || publishes != 0 {
		t.Fatalf("invalid batch published: calls=%d, error=%v", publishes, err)
	}
	if _, err := svc.Reserve(ctx, &pb.ReserveEventIdsRequest{Source: "invalid source", Count: 1}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("malformed source: %v", err)
	}
	first.Source = "another-source"
	if _, err := svc.Report(ctx, first); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("spoofed source: %v", err)
	}
	first.Source = testSource
	first.Reservation.Ticket = reservations[1].Ticket
	if _, err := svc.Report(ctx, first); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("tampered reservation: %v", err)
	}
	// Reserve a fresh event after exercising ticket tampering.
	first = testEvent(reserve(t, svc, ctx, 1)[0])
	second.Outcome = pb.Outcome_FAILED
	results, err := svc.Batch(ctx, []*pb.ReportEventRequest{first, second})
	if err != nil || len(results) != 2 || !results[0].Accepted || results[1].Accepted || publishes != 1 {
		t.Fatalf("partial result = %v, %v, publishes=%d", results, err, publishes)
	}
}
