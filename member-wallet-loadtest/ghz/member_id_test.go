package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestReserveMemberIDRange 测试会员 ID 预留及状态保护
func TestReserveMemberIDRange(t *testing.T) {
	path := filepath.Join(t.TempDir(), memberIDStateFile)

	// 状态文件不存在时, 禁止分配
	if _, _, err := reserveMemberIDRange(path, 10); err == nil {
		t.Fatal("expected missing state file error")
	}

	if err := os.WriteFile(path, []byte("100\n"), 0600); err != nil {
		t.Fatal(err)
	}

	// 已有锁文件时, 禁止重复分配
	lockPath := path + ".lock"
	if err := os.WriteFile(lockPath, nil, 0600); err != nil {
		t.Fatal(err)
	}

	if _, _, err := reserveMemberIDRange(path, 10); err == nil {
		t.Fatal("expected locked state error")
	}

	if err := os.Remove(lockPath); err != nil {
		t.Fatal(err)
	}

	// 连续预留两次, 确认 ID 区间不重叠
	for i := range int64(2) {
		start, next, err := reserveMemberIDRange(path, 10)
		if err != nil {
			t.Fatal(err)
		}

		if start != 100+i*10 || next != 110+i*10 {
			t.Fatalf("unexpected ID range: start=%d next=%d", start, next)
		}
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if string(data) != "120\n" {
		t.Fatalf("unexpected state: %q", data)
	}
}
