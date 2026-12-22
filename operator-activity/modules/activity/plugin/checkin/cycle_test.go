package checkin

import (
	"fmt"
	"testing"
	"time"
)

func TestCalendarDay(t *testing.T) {
	dayDurSec := 60
	//tz是东京的时区
	tz, _ := time.LoadLocation("Asia/Tokyo")
	//2026-11-09 09:28:01.150263+00
	now := time.Date(2026, 11, 9, 8, 28, 1, 0, time.UTC)
	today := CalendarDay(now, tz, int64(dayDurSec))
	fmt.Println(today)

	//2026-11-09 09:27:01.150263+00
	now = time.Date(2026, 11, 9, 8, 27, 1, 0, time.UTC)
	today = CalendarDay(now, tz, int64(dayDurSec))
	fmt.Println(today)

	//2026-11-09 09:26:01.150263+00
	now = time.Date(2026, 11, 9, 8, 26, 1, 0, time.UTC)
	today = CalendarDay(now, tz, int64(dayDurSec))
	fmt.Println(today)
}
