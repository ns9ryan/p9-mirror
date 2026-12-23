// 本文件负责摄取和补写共用的超时与重试逻辑。
package ingest

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/go-sql-driver/mysql"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// MongoDB 命令错误码。权限不足和身份验证失败需要分别排查。
const (
	mongoUnauthorizedCode         = 13
	mongoAuthenticationFailedCode = 18
)

type Settings struct {
	BatchSize        int
	BatchWait        time.Duration
	RetryDelay       time.Duration
	OperationTimeout time.Duration
	Enrichment       *Enrichment
}

// databaseErrorCode 仅返回错误类型、错误码和排查提示，避免原始错误泄露凭据或事件内容。
func databaseErrorCode(err error) string {
	var commandError mongo.CommandError
	if errors.As(err, &commandError) {
		switch commandError.Code {
		case mongoUnauthorizedCode:
			return fmt.Sprintf("MongoDB error %d Unauthorized: check Ingest.MongoDB.Auth and database permissions", commandError.Code)
		case mongoAuthenticationFailedCode:
			return fmt.Sprintf("MongoDB error %d AuthenticationFailed: check Ingest.MongoDB.Auth and AuthSource", commandError.Code)
		default:
			return fmt.Sprintf("MongoDB error %d (%s)", commandError.Code, commandError.Name)
		}
	}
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

// wait 等待退避间隔，收到上下文取消时提前退出。
func wait(ctx context.Context, delay time.Duration) {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}

type retryPolicy struct {
	delay    time.Duration
	timeout  time.Duration
	maxDelay time.Duration
}

// newRetryPolicy 从摄取配置构造单次超时与退避参数。
func newRetryPolicy(settings Settings, maxDelay time.Duration) retryPolicy {
	return retryPolicy{delay: settings.RetryDelay, timeout: settings.OperationTimeout, maxDelay: maxDelay}
}

// run 为每次尝试设置超时，并按有上限的指数退避重试，直到成功或外层上下文结束。
func (p retryPolicy) run(ctx context.Context, stage string, operation func(context.Context) error) bool {
	delay := p.delay
	for ctx.Err() == nil {
		op, cancel := context.WithTimeout(ctx, p.timeout)
		err := operation(op)
		cancel()
		if err == nil {
			return true
		}
		slog.Warn("audit ingest retry", "stage", stage, "error_code", databaseErrorCode(err))
		wait(ctx, delay)
		delay += min(delay, p.maxDelay-delay)
	}
	return false
}
