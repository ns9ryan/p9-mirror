package resourceupload

import (
	"errors"
	"net/http"
	"strconv"

	"oa.98ent.com/p9/common/xerr"
)

// LimitError 将OSS的限流状态与等待秒数传回后台HTTP层，不暴露下游内部错误。
type LimitError struct {
	Cause      *xerr.Error // 原统一错误响应格式，HTTP429。
	RetryAfter int64       // OSS要求的等待秒数。
}

func (e *LimitError) Error() string { return e.Cause.Error() }
func (e *LimitError) Unwrap() error { return e.Cause }

// SetRetryAfter 只给图片限流错误加响应头；参数、认证和其他上传错误继续原处理。
func SetRetryAfter(w http.ResponseWriter, err error) {
	var limited *LimitError
	if errors.As(err, &limited) {
		w.Header().Set("Retry-After", strconv.FormatInt(limited.RetryAfter, 10))
		w.Header().Add("Access-Control-Expose-Headers", "Retry-After") // 允许跨域前端读取秒数。
	}
}

// limitReply 只信任合理的整数秒，非法或缺失的头回退1秒，避免透传任意响应头。
func limitReply(response *http.Response) error {
	wait, err := strconv.ParseInt(response.Header.Get("Retry-After"), 10, 64)
	if err != nil || wait < 1 || wait > 86400 {
		wait = 1
	}
	return &LimitError{
		Cause:      xerr.Err(http.StatusTooManyRequests, "resource.uploadLimit"), // 统一429提示。
		RetryAfter: wait,                                                         // 频率等待或距离下次零点的秒数。
	}
}
