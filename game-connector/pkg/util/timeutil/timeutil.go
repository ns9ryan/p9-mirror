// Package timeutil reads the time strings vendors send. It ports the legacy gateway's StringToMillis, which every
// callback that takes a time as text relied on, so the same strings are accepted.
package timeutil

import (
	"fmt"
	"strconv"
	"time"
)

var layouts = []string{
	"2006-01-02 15:04:05",
	"2006-01-02 15:04:05.000",
	"2006-01-02 15:04:05.000000",
	"2006-01-02",
	"2006-01-02T15:04:05Z07:00",
	"2006-01-02T15:04:05Z",
	"2006-01-02T15:04:05.000Z07:00",
	"2006-01-02T15:04:05.000Z",
	"2006-01-02 15:04:05 +00:00",
	"2006-01-02 15:04:05.000 +00:00",
	"2006-01-02T15:04:05",
	"2006-01-02T15:04:05.000",
	"2006-01-02T15:04:05.000000",
	"2006-01-02T15:04:05.000000Z",
	"2006-01-02 15:04:05.000000 +00:00",
	"2006-01-02T15:04:05+00:00",
	"2006-01-02T15:04:05.000+00:00",
	"2006-01-02T15:04:05.000000+00:00",
	time.RFC3339,
	time.RFC3339Nano,
}

// StringToMillis turns a unix time in seconds (10 digits) or milliseconds (13 digits), or one of the usual date
// strings (read as UTC when they carry no zone), into unix milliseconds.
func StringToMillis(s string) (int64, error) {
	if s == "" {
		return 0, fmt.Errorf("empty time string")
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		if n < 10000000000 {
			return n * 1000, nil
		}
		if n < 10000000000000 {
			return n, nil
		}
	}
	for _, l := range layouts {
		if t, err := time.Parse(l, s); err == nil {
			return t.UnixMilli(), nil
		}
	}
	return 0, fmt.Errorf("cannot read time %q", s)
}
