package ingest

import (
	"context"
	"fmt"

	"github.com/segmentio/kafka-go"
)

func testMessage(id int64, kind string, offset int64) kafka.Message {
	return kafka.Message{
		Topic: "test-audit-events", Partition: 0, Offset: offset,
		Key:   []byte(fmt.Sprint(id)),
		Value: []byte(fmt.Sprintf(`{"eventId":"%d","eventType":%q,"source":"test","traceId":"11223344556677889900aabbccddeeff","outcome":"UNKNOWN","occurredAtUnixMs":1700000000123,"siteCode":"test-site","fields":{"audit":{"menuCode":"MemberManageList","moduleCode":"MemberManage","actionKey":"member.create"}},"beforeData":{"message":"two  spaces\nnext"}}`, id, kind)),
	}
}

type testReader struct {
	commit func(context.Context, ...kafka.Message) error
}

func (r *testReader) FetchMessage(ctx context.Context) (kafka.Message, error) {
	<-ctx.Done()
	return kafka.Message{}, ctx.Err()
}

func (r *testReader) CommitMessages(ctx context.Context, messages ...kafka.Message) error {
	return r.commit(ctx, messages...)
}

type storeFunc func(context.Context, []row) error

func (f storeFunc) writeBatch(ctx context.Context, rows []row) error {
	return f(ctx, rows)
}
