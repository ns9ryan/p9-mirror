package command

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	memberIDStateFile    = "member_id_start.txt" // 本地会员 ID 分配状态文件
	initialMemberIDStart = int64(9000016002)     // 首次分配的会员 ID 起点
)

// reserveMemberIDRange 预留一段未使用的测试会员 ID
func reserveMemberIDRange(statePath string, count int, requestedStart int64, manual bool) (int64, int64, error) {
	if count <= 0 {
		return 0, 0, errors.New("member ID count must be greater than zero")
	}

	// 防止多个测试命令同时读取到相同的起始 ID
	lockPath := statePath + ".lock"
	lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return 0, 0, fmt.Errorf(
				"member ID state is locked: %s; check for another running test or a stale lock file",
				lockPath,
			)
		}
		return 0, 0, fmt.Errorf("lock member ID state: %w", err)
	}

	// 释放锁文件, 允许下一次分配
	defer func() {
		_ = lock.Close()
		_ = os.Remove(lockPath)
	}()

	// 读取下一个可用会员 ID
	current, err := readMemberIDStart(statePath)
	if err != nil {
		return 0, 0, err
	}

	start := current

	// 手动指定起点时, 只允许向前调整, 避免重复使用已预留的 ID
	if manual {
		if requestedStart <= 0 {
			return 0, 0, errors.New("member ID start must be greater than zero")
		}
		if requestedStart < current {
			return 0, 0, fmt.Errorf("member ID start %d is lower than next available ID %d", requestedStart, current)
		}

		start = requestedStart
	}

	// 检查区间结束位置, 确保下一个可用起点不会发生 int64 溢出
	if int64(count) > math.MaxInt64-start {
		return 0, 0, errors.New("member ID range overflow")
	}

	next := start + int64(count)

	// 先持久化下一个可用起点, 再将预留区间返回给调用方
	if err := writeMemberIDStart(statePath, next); err != nil {
		return 0, 0, err
	}

	return start, next, nil
}

// readMemberIDStart 读取下一个可用会员 ID
func readMemberIDStart(path string) (int64, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		// 状态文件不存在时, 使用默认起点
		return initialMemberIDStart, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read member ID state: %w", err)
	}

	// 去除文件中的空白字符后解析会员 ID
	start, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
	if err != nil || start <= 0 {
		return 0, fmt.Errorf("invalid member ID state file: %s", path)
	}

	return start, nil
}

// writeMemberIDStart 原子更新下一个可用会员 ID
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
