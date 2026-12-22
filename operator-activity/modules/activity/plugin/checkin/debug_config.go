package checkin

import (
	"context"
	"strconv"

	"github.com/redis/go-redis/v9"
)

// RedisKeyDayDurSec 是测试环境下动态调整"一天时长"的 Redis key。
// 用 Redis CLI 写入：SET checkin:debug:day_duration_sec 60
// 清除（恢复自然日）：DEL checkin:debug:day_duration_sec
const RedisKeyDayDurSec = "checkin:debug:day_duration_sec"

// NewDayDurSecProvider 返回一个读取"一天时长（秒）"的函数。
//
//   - isDebug=false 时直接返回 staticVal，不访问 Redis（生产安全）。
//   - isDebug=true 且 rdb 非空时，每次调用先查 Redis；key 不存在或解析失败则回退到 staticVal。
//   - rdb 为 nil 时等同于 isDebug=false。
func NewDayDurSecProvider(rdb redis.Cmdable, isDebug bool, staticVal int64) func() int64 {
	if !isDebug || rdb == nil {
		return func() int64 { return staticVal }
	}
	return func() int64 {
		raw, err := rdb.Get(context.Background(), RedisKeyDayDurSec).Result()
		if err != nil {
			// key 不存在（redis.Nil）或其他错误，均回退静态值
			return staticVal
		}
		val, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || val <= 0 {
			return staticVal
		}
		return val
	}
}
