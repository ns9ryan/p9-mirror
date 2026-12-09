package command

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// TestReserveMemberIDRange 测试会员 ID 区间预留与手动调整
func TestReserveMemberIDRange(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), memberIDStateFile)

	// 首次分配, 从默认起点预留 128 个会员 ID
	start, next, err := reserveMemberIDRange(statePath, 128, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if start != initialMemberIDStart {
		t.Fatalf("expected start %d, got %d", initialMemberIDStart, start)
	}
	if next != start+128 {
		t.Fatalf("expected next %d, got %d", start+128, next)
	}

	// 再次分配, 自动从上次预留区间的末尾继续
	start, next, err = reserveMemberIDRange(statePath, 500, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if start != initialMemberIDStart+128 {
		t.Fatalf("unexpected second start: %d", start)
	}

	// 手动指定更大的起点, 跳过中间未使用的 ID
	manualStart := next + 100

	start, next, err = reserveMemberIDRange(statePath, 10, manualStart, true)
	if err != nil {
		t.Fatal(err)
	}
	if start != manualStart || next != manualStart+10 {
		t.Fatalf("unexpected manual range: start=%d next=%d", start, next)
	}

	// 不允许回退到已预留的区间，避免重复分配会员 ID
	_, _, err = reserveMemberIDRange(statePath, 10, start, true)
	if err == nil {
		t.Fatal("expected error when reusing an allocated range")
	}
}

// TestReserveMemberIDRangeRejectsInvalidState 测试状态文件内容无效时拒绝分配
func TestReserveMemberIDRangeRejectsInvalidState(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), memberIDStateFile)

	// 写入无法解析的状态数据
	if err := os.WriteFile(statePath, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}

	if _, _, err := reserveMemberIDRange(statePath, 10, 0, false); err == nil {
		t.Fatal("expected error for invalid state file")
	}
}

// TestReserveMemberIDRangeRejectsLockedState 测试状态文件被锁定时拒绝分配
func TestReserveMemberIDRangeRejectsLockedState(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), memberIDStateFile)

	// 创建锁文件, 模拟状态文件正在被其他进程使用
	if err := os.WriteFile(statePath+".lock", nil, 0600); err != nil {
		t.Fatal(err)
	}

	if _, _, err := reserveMemberIDRange(statePath, 10, 0, false); err == nil {
		t.Fatal("expected error for locked state")
	}
}

// TestReserveMemberIDRangeRejectsOverflow 测试会员 ID 超出 int64 范围时拒绝分配
func TestReserveMemberIDRangeRejectsOverflow(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), memberIDStateFile)

	// 将状态设置为 int64 最大值, 模拟 ID 分配即将溢出
	if err := os.WriteFile(statePath, []byte(strconv.FormatInt(math.MaxInt64, 10)), 0600); err != nil {
		t.Fatal(err)
	}

	if _, _, err := reserveMemberIDRange(statePath, 1, 0, false); err == nil {
		t.Fatal("expected error for member ID overflow")
	}
}
