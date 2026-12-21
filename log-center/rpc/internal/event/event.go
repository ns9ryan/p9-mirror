// Package event prepares sanitized log events before storage or publication.
package event

import (
	"context"
	"encoding/json"
	"fmt"
	"oa.98ent.com/p9/log-center/internal/redaction"

	"go.opentelemetry.io/otel/sdk/trace"
	oteltrace "go.opentelemetry.io/otel/trace"
)

type Input struct {
	Catalogued     bool
	Fields         json.RawMessage
	BeforeSnapshot json.RawMessage
	AfterSnapshot  json.RawMessage
}

type Event struct {
	EventID        int64           `json:"eventId,string"`
	TraceID        string          `json:"traceId"`
	Fields         json.RawMessage `json:"fields,omitempty"`
	BeforeSnapshot json.RawMessage `json:"before_snapshot,omitempty"`
	AfterSnapshot  json.RawMessage `json:"after_snapshot,omitempty"`
}

type Builder struct {
	ids snowflake
}

// A standalone event still gets an OpenTelemetry trace ID when no caller
// supplied one. This fallback span is never recorded or exported.
var fallbackTracer = trace.NewTracerProvider(trace.WithSampler(trace.NeverSample())).Tracer("p9/log-center/event")

func NewBuilder(nodeID int64) (*Builder, error) {
	if nodeID < 0 || nodeID > maxNodeID {
		return nil, fmt.Errorf("EventNodeID must be between 0 and %d, got %d", maxNodeID, nodeID)
	}
	return &Builder{ids: snowflake{nodeID: nodeID}}, nil
}

func (b *Builder) Reserve(ctx context.Context, traceID string) (int64, string, error) {
	id, err := b.ids.next()
	if err != nil {
		return 0, "", err
	}
	return id, resolveTraceID(ctx, traceID), nil
}

func Prepare(input Input) (Event, error) {
	var result Event
	var envelope struct {
		Audit struct {
			Description string `json:"descriptionKey"`
		} `json:"audit"`
	}
	_ = json.Unmarshal(input.Fields, &envelope)
	scenario := input.Catalogued || envelope.Audit.Description != ""
	for _, field := range []struct {
		name   string
		input  json.RawMessage
		output *json.RawMessage
	}{
		{"fields", input.Fields, &result.Fields},
		{"before_snapshot", input.BeforeSnapshot, &result.BeforeSnapshot},
		{"after_snapshot", input.AfterSnapshot, &result.AfterSnapshot},
	} {

		value, err := redaction.JSON(field.input, scenario && field.name == "fields", scenario)
		if err != nil {
			return Event{}, fmt.Errorf("%s: %w", field.name, err)
		}
		*field.output = value
	}

	return result, nil
}

func resolveTraceID(ctx context.Context, incoming string) string {
	if id, err := oteltrace.TraceIDFromHex(incoming); err == nil {
		return id.String()
	}
	if id := oteltrace.SpanContextFromContext(ctx).TraceID(); id.IsValid() {
		return id.String()
	}
	_, span := fallbackTracer.Start(ctx, "log-event", oteltrace.WithNewRoot())
	defer span.End()
	return span.SpanContext().TraceID().String()
}
