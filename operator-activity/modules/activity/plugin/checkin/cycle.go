package checkin

import (
	"strconv"
	"time"

	"oa.98ent.com/p9/operator-activity/modules/activity/types"
)

// DayDuration 返回一"天"的时长；durSec=0 或 ≥86400 时使用自然日（86400 秒）
// 导出供 logic 层使用
func DayDuration(durSec int64) time.Duration {
	if durSec > 0 && durSec < 86400 {
		return time.Duration(durSec) * time.Second
	}
	return 24 * time.Hour
}

// CalendarDay 返回 now 对应的"天标识"（作为 calendar_day 幂等键写入 DB）
// 自然日模式：返回 "2006-01-02"（按分站时区格式化）
// 测试模式（durSec 有效）：返回整数桶编号字符串，如 "29166667"
// 导出供 logic 层使用
func CalendarDay(now time.Time, tz *time.Location, durSec int64) string {
	dur := DayDuration(durSec)
	if dur == 24*time.Hour {
		if tz == nil {
			tz = time.UTC
		}
		return now.In(tz).Format("2006-01-02")
	}
	return strconv.FormatInt(now.Unix()/int64(dur.Seconds()), 10)
}

// IsPreviousDay 判断 prev 是否是 curr 的"前一天"（桶编号差 = 1）
// 导出供 logic 层使用
func IsPreviousDay(prev, curr string, tz *time.Location, durSec int64) bool {
	return parseDayBucket(curr, tz, durSec)-parseDayBucket(prev, tz, durSec) == 1
}

// parseDayBucket 将 calendar_day 字符串解析为整数桶编号
func parseDayBucket(day string, tz *time.Location, durSec int64) int64 {
	if DayDuration(durSec) == 24*time.Hour {
		if tz == nil {
			tz = time.UTC
		}
		t, _ := time.ParseInLocation("2006-01-02", day, tz)
		return t.Unix() / 86400
	}
	n, _ := strconv.ParseInt(day, 10, 64)
	return n
}

// MonthlyWindowIndex 计算当前月度窗口是自 openAt 起的第几个窗口（1-based）
// openAt 所在窗口为第 1 个；用于月度重置模式的轮次编号（窗口序号而非时间除法）
func MonthlyWindowIndex(openAt, windowStart time.Time, forceResetDay int, tz *time.Location) int {
	if tz == nil {
		tz = time.UTC
	}
	openWinStart, _ := MonthlyResetWindow(openAt, forceResetDay, tz)
	y1, m1, _ := openWinStart.In(tz).Date()
	y2, m2, _ := windowStart.In(tz).Date()
	idx := (y2-y1)*12 + int(m2-m1) + 1
	if idx < 1 {
		return 1
	}
	return idx
}

// MonthlyResetWindow 计算 ForceResetDay 月度重置的当前窗口 [start, end)
// 以活动时区当月 forceResetDay 日 0 点为窗口起点
// 导出供 logic 层使用
func MonthlyResetWindow(now time.Time, forceResetDay int, tz *time.Location) (windowStart, windowEnd time.Time) {
	if tz == nil {
		tz = time.UTC
	}
	loc := now.In(tz)
	year, month, _ := loc.Date()
	thisReset := time.Date(year, month, forceResetDay, 0, 0, 0, 0, tz)
	if !now.Before(thisReset) {
		// 已过本月重置日：窗口 = [本月重置日, 下月重置日)
		windowStart = thisReset
		windowEnd = time.Date(year, month+1, forceResetDay, 0, 0, 0, 0, tz)
		return
	}
	// 未到本月重置日：窗口 = [上月重置日, 本月重置日)
	windowStart = time.Date(year, month-1, forceResetDay, 0, 0, 0, 0, tz)
	windowEnd = thisReset
	return
}

// DailyWindow 返回 now 所在"天"的时间窗口 [start, end)（额外奖励判定当日充值/投注用）
// 导出供 logic 层使用
func DailyWindow(now time.Time, tz *time.Location, durSec int64) types.TimeWindow {
	dur := DayDuration(durSec)
	durSecs := int64(dur.Seconds())
	if dur == 24*time.Hour {
		if tz == nil {
			tz = time.UTC
		}
		loc := now.In(tz)
		y, m, d := loc.Date()
		start := time.Date(y, m, d, 0, 0, 0, 0, tz)
		return types.TimeWindow{Start: start, End: start.Add(dur)}
	}
	bucket := now.Unix() / durSecs
	return types.TimeWindow{
		Start: time.Unix(bucket*durSecs, 0),
		End:   time.Unix((bucket+1)*durSecs, 0),
	}
}

