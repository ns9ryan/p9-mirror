package ingest

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/segmentio/kafka-go"
)

type Reader interface {
	FetchMessage(context.Context) (kafka.Message, error)
	CommitMessages(context.Context, ...kafka.Message) error
}

type batchStore interface {
	writeBatch(context.Context, []row) error
}

type Settings struct {
	BatchSize        int
	BatchWait        time.Duration
	RetryDelay       time.Duration
	OperationTimeout time.Duration
	Enrichment       *Enrichment
}

// 数据库错误文本可能带有事件内容，日志只记录错误类型或错误码。
func databaseErrorCode(err error) string {
	var mysqlError *mysql.MySQLError
	if errors.As(err, &mysqlError) {
		return fmt.Sprintf("MySQL error %d, SQLSTATE %s", mysqlError.Number, mysqlError.SQLState[:])
	}
	var sqlError interface{ SQLState() string }
	if errors.As(err, &sqlError) {
		return "SQLSTATE " + sqlError.SQLState()
	}
	return fmt.Sprintf("%T", err)
}

func wait(ctx context.Context, delay time.Duration) {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}
