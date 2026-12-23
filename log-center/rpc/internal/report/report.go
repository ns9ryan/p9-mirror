// 本文件负责上报校验、凭证签名和消息发布。
package report

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"oa.98ent.com/p9/log-center/rpc/internal/event"
	pb "oa.98ent.com/p9/log-center/rpc/types/logcenter"

	"github.com/segmentio/kafka-go"
	"github.com/zeromicro/go-zero/core/logx"
	oteltrace "go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	maxBatch     = 100
	maxDataBytes = 64 << 10
)

var identifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)

type Publisher interface {
	WriteMessages(context.Context, ...kafka.Message) error
}

type Service struct {
	events         *event.Builder
	publisher      Publisher
	signingKey     []byte
	publishTimeout time.Duration
}

// New 校验签名配置并创建审计上报服务。
func New(events *event.Builder, publisher Publisher, signingKey string, timeout time.Duration) (*Service, error) {
	if len(signingKey) < 32 {
		return nil, errors.New("reporting requires a reservation signing key of at least 32 bytes")
	}
	return &Service{events: events, publisher: publisher, signingKey: []byte(signingKey), publishTimeout: timeout}, nil
}

// signature 为来源、事件 ID 和链路追踪 ID 计算签名。
func (s *Service) signature(source string, id int64, traceID string) []byte {
	mac := hmac.New(sha256.New, s.signingKey)
	fmt.Fprintf(mac, "log-center:v1\n%s\n%d\n%s", source, id, traceID)
	return mac.Sum(nil)
}

// Reserve 预分配事件 ID，并签发绑定来源、事件 ID 和 Trace ID 的凭证，供上报重试复用。
func (s *Service) Reserve(ctx context.Context, req *pb.ReserveEventIdsRequest) (*pb.ReserveEventIdsResponse, error) {
	if !identifier.MatchString(req.GetSource()) {
		return nil, status.Error(codes.InvalidArgument, "invalid event source")
	}
	if req.GetCount() == 0 || req.GetCount() > maxBatch {
		return nil, status.Errorf(codes.InvalidArgument, "count must be between 1 and %d", maxBatch)
	}
	traceID := req.GetTraceId()
	if traceID != "" {
		if _, err := oteltrace.TraceIDFromHex(traceID); err != nil {
			return nil, status.Error(codes.InvalidArgument, "invalid trace ID")
		}
	}
	reservations := make([]*pb.EventReservation, 0, req.GetCount())
	for range req.GetCount() {
		id, trace, err := s.events.Reserve(ctx, traceID)
		if err != nil {
			logx.WithContext(ctx).Errorf("reserve event ID: %v", err)
			return nil, status.Error(codes.Unavailable, "cannot reserve event IDs")
		}
		reservations = append(reservations, &pb.EventReservation{
			EventId: id, TraceId: trace, Ticket: hex.EncodeToString(s.signature(req.GetSource(), id, trace)),
		})
	}
	return &pb.ReserveEventIdsResponse{Reservations: reservations}, nil
}

type envelope struct {
	event.Event
	Version          int    `json:"version,omitempty"`
	CatalogID        int64  `json:"catalogId,omitempty"`
	CatalogAction    string `json:"actionKey,omitempty"`
	DescriptionKey   string `json:"descriptionKey,omitempty"`
	Source           string `json:"source"`
	SiteCode         string `json:"siteCode,omitempty"`
	EventType        string `json:"eventType"`
	Outcome          string `json:"outcome"`
	OccurredAtUnixMS int64  `json:"occurredAtUnixMs"`
}

// prepare 校验上报凭证，清洗快照和扩展字段，再以事件 ID 作为 Kafka 消息键。
func (s *Service) prepare(ctx context.Context, req *pb.ReportEventRequest) (kafka.Message, *pb.ReportEventResponse, error) {
	source := req.GetSource()
	if !identifier.MatchString(source) {
		return kafka.Message{}, nil, status.Error(codes.InvalidArgument, "invalid event source")
	}
	action := req.GetActionKey()
	catalogued := req.GetCatalogId() > 0 || action != ""
	if req.GetCatalogId() < 0 || (!catalogued && req.GetDescriptionKey() != "") ||
		(action != "" && !identifier.MatchString(action)) {
		return kafka.Message{}, nil, status.Error(codes.InvalidArgument, "invalid audit catalog reference")
	}
	if catalogued {
		description := req.GetDescriptionKey()
		if !utf8.ValidString(description) || utf8.RuneCountInString(description) > 255 || strings.ContainsRune(description, 0) {
			return kafka.Message{}, nil, status.Error(codes.InvalidArgument, "invalid audit description")
		}
	}
	reservation := req.GetReservation()
	id, traceID := reservation.GetEventId(), reservation.GetTraceId()
	ticket := reservation.GetTicket()
	var err error
	if reservation == nil && catalogued {
		id, traceID, err = s.events.Reserve(ctx, req.GetTraceId())
		if err != nil {
			return kafka.Message{}, nil, status.Error(codes.Unavailable, "cannot allocate event ID")
		}
	} else if id <= 0 || len(traceID) != 32 || len(ticket) != 2*sha256.Size {
		return kafka.Message{}, nil, status.Error(codes.InvalidArgument, "missing or malformed event reservation")
	}
	if reservation != nil {
		proof, err := hex.DecodeString(ticket)
		if err != nil || !hmac.Equal(proof, s.signature(source, id, traceID)) {
			return kafka.Message{}, nil, status.Error(codes.PermissionDenied, "invalid event reservation for source")
		}
	}
	switch req.GetEventType() {
	case "LOGIN", "OPERATION", "BEHAVIOR":
	default:
		return kafka.Message{}, nil, status.Error(codes.InvalidArgument, "invalid event type")
	}
	if req.GetOccurredAtUnixMs() <= 0 || time.UnixMilli(req.GetOccurredAtUnixMs()).Year() > 9999 {
		return kafka.Message{}, nil, status.Error(codes.InvalidArgument, "invalid occurrence timestamp in Unix milliseconds")
	}
	if site := req.GetSiteCode(); site != "" && !identifier.MatchString(site) {
		return kafka.Message{}, nil, status.Error(codes.InvalidArgument, "invalid site code")
	}
	switch req.GetOutcome() {
	case pb.Outcome_SUCCESS, pb.Outcome_FAILED, pb.Outcome_UNKNOWN:
	default:
		return kafka.Message{}, nil, status.Error(codes.InvalidArgument, "outcome must be SUCCESS, FAILED, or UNKNOWN")
	}
	if len(req.GetFields())+len(req.GetBeforeSnapshot())+len(req.GetAfterSnapshot()) > maxDataBytes {
		return kafka.Message{}, nil, status.Errorf(codes.InvalidArgument, "event JSON data exceeds %d bytes", maxDataBytes)
	}
	cleaned, err := event.Prepare(event.Input{
		Catalogued: catalogued, Fields: req.GetFields(), BeforeSnapshot: req.GetBeforeSnapshot(), AfterSnapshot: req.GetAfterSnapshot(),
	})
	if err != nil {
		return kafka.Message{}, nil, status.Error(codes.InvalidArgument, err.Error())
	}
	cleaned.EventID, cleaned.TraceID = id, traceID
	value, err := json.Marshal(envelope{
		Version: 2, CatalogID: req.GetCatalogId(), CatalogAction: action, DescriptionKey: req.GetDescriptionKey(),
		Event: cleaned, Source: source, EventType: req.GetEventType(), SiteCode: req.GetSiteCode(),
		Outcome: req.GetOutcome().String(), OccurredAtUnixMS: req.GetOccurredAtUnixMs(),
	})
	if err != nil {
		return kafka.Message{}, nil, status.Error(codes.Internal, "cannot encode event")
	}
	return kafka.Message{Key: []byte(strconv.FormatInt(id, 10)), Value: value},
		&pb.ReportEventResponse{EventId: id, TraceId: traceID}, nil
}

// Report 使用统一校验和发布流程处理单条事件。
func (s *Service) Report(ctx context.Context, req *pb.ReportEventRequest) (*pb.ReportEventResponse, error) {
	results, err := s.Batch(ctx, []*pb.ReportEventRequest{req})
	if err != nil {
		return nil, err
	}
	if !results[0].Accepted {
		return nil, status.Error(codes.Unavailable, "event acceptance unconfirmed")
	}
	return results[0], nil
}

// Batch 准备并发布审计事件批次，按发布结果生成接收状态。
func (s *Service) Batch(ctx context.Context, requests []*pb.ReportEventRequest) ([]*pb.ReportEventResponse, error) {
	if len(requests) == 0 || len(requests) > maxBatch {
		return nil, status.Errorf(codes.InvalidArgument, "batch size must be between 1 and %d", maxBatch)
	}
	// 整批先校验再发送，任一条非法或批内 ID 重复都会拒绝整批。
	messages := make([]kafka.Message, 0, len(requests))
	results := make([]*pb.ReportEventResponse, 0, len(requests))
	seen := make(map[int64]struct{}, len(requests))
	for i, req := range requests {
		message, result, err := s.prepare(ctx, req)
		if err != nil {
			return nil, status.Errorf(status.Code(err), "event[%d]: %s", i, status.Convert(err).Message())
		}
		if _, exists := seen[result.EventId]; exists {
			return nil, status.Errorf(codes.InvalidArgument, "event[%d]: duplicate event ID", i)
		}
		seen[result.EventId] = struct{}{}
		messages = append(messages, message)
		results = append(results, result)
	}

	publishCtx, cancel := context.WithTimeout(ctx, s.publishTimeout)
	defer cancel()
	// accepted 表示消息已入内存队列或已由 Kafka 确认，数据库写入由 worker 异步完成。
	err := s.publisher.WriteMessages(publishCtx, messages...)
	var writeErrors kafka.WriteErrors
	switch {
	case err == nil:
		for _, result := range results {
			result.Accepted = true
		}
	case status.Code(err) == codes.ResourceExhausted || status.Code(err) == codes.Unavailable:
		return nil, err
	case errors.As(err, &writeErrors) && len(writeErrors) == len(results):
		for i, result := range results {
			result.Accepted = writeErrors[i] == nil
		}
		logx.WithContext(ctx).Errorf("Kafka audit publish failed for %d of %d events", writeErrors.Count(), len(results))
	default:
		logx.WithContext(ctx).Errorf("Kafka audit publish unconfirmed: %v", err)
	}
	return results, nil
}
