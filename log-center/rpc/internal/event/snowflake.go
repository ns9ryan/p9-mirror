// 本文件负责审计事件的 Snowflake ID 分配。
package event

import (
	"fmt"
	"sync"
	"time"
)

// BIGINT 从高位到低位依次为 1 位符号、41 位毫秒时间、10 位节点号和 12 位序列号。
const (
	epochMillis  = 1725148800000 // 2024-09-01 UTC
	nodeBits     = 10
	sequenceBits = 12
	maxNodeID    = (1 << nodeBits) - 1
	maxSequence  = (1 << sequenceBits) - 1
	maxTimestamp = (1 << 41) - 1
)

type snowflake struct {
	mu         sync.Mutex
	nodeID     int64
	lastMillis int64
	sequence   int64
}

// next 为当前节点分配下一个 Snowflake 事件 ID。
func (s *snowflake) next() (int64, error) {
	// 同一进程串行更新时间与序列。部署多个实例时，每个实例需要独立的节点号。
	s.mu.Lock()
	defer s.mu.Unlock()

	for {
		millis := time.Now().UnixMilli() - epochMillis
		switch {
		case millis <= 0 || millis > maxTimestamp:
			return 0, fmt.Errorf("event ID timestamp out of range: %d", millis)
		// 回拨时拒绝发号，避免在已经使用过的毫秒重复使用序列。
		case millis < s.lastMillis:
			return 0, fmt.Errorf("event ID clock moved backwards by %d ms", s.lastMillis-millis)
		case millis > s.lastMillis:
			s.lastMillis = millis
			s.sequence = 0
		case s.sequence == maxSequence:
			time.Sleep(time.Millisecond)
			continue
		default:
			s.sequence++
		}
		return millis<<(nodeBits+sequenceBits) | s.nodeID<<sequenceBits | s.sequence, nil
	}
}
