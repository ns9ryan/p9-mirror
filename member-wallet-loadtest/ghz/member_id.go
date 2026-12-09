package main

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const memberIDStateFile = "member_id_start.txt" // 共用会员 ID 分配状态文件

// reserveMemberIDRange 预留测试会员 ID, 与自研工具共用分配状态和锁文件
func reserveMemberIDRange(statePath string, count int) (int64, int64, error) {
	if count <= 0 {
		return 0, 0, errors.New("member ID count must be greater than zero")
	}

	// 复用自研工具的锁文件约定, 防止两个工具重复分配 ID
	lockPath := statePath + ".lock"
	lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return 0, 0, fmt.Errorf("member ID state is locked: %s", lockPath)
		}
		return 0, 0, fmt.Errorf("lock member ID state: %w", err)
	}

	// 释放锁文件, 允许下一次分配
	defer func() {
		_ = lock.Close()
		_ = os.Remove(lockPath)
	}()

	// 必须使用已有状态文件, 禁止从默认 ID 重新分配
	data, err := os.ReadFile(statePath)
	if err != nil {
		return 0, 0, fmt.Errorf("read member ID state: %w", err)
	}

	// 去除文件中的空白字符后解析会员 ID
	start, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
	if err != nil || start <= 0 {
		return 0, 0, fmt.Errorf("invalid member ID state file: %s", statePath)
	}

	// 检查区间结束位置, 确保下一个可用起点不会发生 int64 溢出
	if int64(count) > math.MaxInt64-start {
		return 0, 0, errors.New("member ID range overflow")
	}

	// 先保存下次起始 ID, 再返回本次预留区间
	next := start + int64(count)
	if err := writeMemberIDStart(statePath, next); err != nil {
		return 0, 0, err
	}

	return start, next, nil
}

// writeMemberIDStart 通过同目录临时文件更新会员 ID 分配状态
func writeMemberIDStart(path string, next int64) error {
	dir := filepath.Dir(path)
	pattern := "." + filepath.Base(path) + "-*.tmp"

	// 在状态文件所在目录创建临时文件, 确保后续重命名在同一文件系统内
	file, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return fmt.Errorf("create member ID state file: %w", err)
	}

	tempPath := file.Name()

	// 无论更新成功与否, 都清理临时文件
	defer func() {
		_ = file.Close()
		_ = os.Remove(tempPath)
	}()

	// 写入下一个可用会员 ID
	if _, err := fmt.Fprintln(file, next); err != nil {
		return fmt.Errorf("write member ID state: %w", err)
	}

	// 将文件内容同步到磁盘, 减少异常退出时的数据丢失风险
	if err := file.Sync(); err != nil {
		return fmt.Errorf("sync member ID state: %w", err)
	}

	if err := file.Close(); err != nil {
		return fmt.Errorf("close member ID state: %w", err)
	}

	// 使用临时文件替换原状态文件, 避免直接覆盖导致文件内容不完整
	if err := os.Rename(tempPath, path); err != nil {
		return fmt.Errorf("replace member ID state: %w", err)
	}

	return nil
}
