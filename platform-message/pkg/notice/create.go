package notice

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const MaxReceivers = 10000 // 单次创建最多接收一万个分站，全部发送也受此限制。

var requestNoPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)              // 请求编号只接受指定字符，最长64位。
var languagePattern = regexp.MustCompile(`^[A-Za-z]{2,8}(-[A-Za-z0-9]{1,8})*$`) // 支持en、zh-CN等语言标签。

// PrepareCreate 校验官方通知并复制、排序请求；摘要不包含实时查询的分站信息。
func PrepareCreate(in CreateRequest) (*CreateRequest, string, error) {
	// 先校验请求编号和通知类型；此处只整理参数，不查询或写入数据库。
	if !requestNoPattern.MatchString(in.RequestNo) || in.Type != TypeOfficial {
		return nil, "", errors.New("请求编号须为 1～64 位字母、数字、下划线或短横线，类型须为 official")
	}
	in.Receivers.OperatorIDs = slices.Clone(in.Receivers.OperatorIDs) // 复制底层数组，后续排序不改变调用方数据。
	// 核对全部与指定分站不能混用，并检查指定ID的数量、正数和重复限制。
	if err := validateScope(in.Receivers); err != nil {
		return nil, "", err
	}
	slices.Sort(in.Receivers.OperatorIDs) // 分站选择顺序不影响请求摘要，重试交换顺序仍视为同一内容。
	if in.Receivers.IsAll {
		in.Receivers.OperatorIDs = nil // 全部发送时，未传与空数组使用同一摘要。
	}
	var err error
	// 分别校验并复制标题、正文，保留原文，仅按语言排序以稳定后续摘要。
	in.Titles, err = normalizeTexts(in.Titles, 200)
	if err != nil {
		return nil, "", err
	}
	in.Contents, err = normalizeTexts(in.Contents, 20000)
	if err != nil {
		return nil, "", err
	}
	// 两组均已按语言排序；数量相同后逐项核对语言，避免标题和正文错配。
	if len(in.Titles) != len(in.Contents) {
		return nil, "", errors.New("标题和正文的语言须一一对应")
	}
	for i := range in.Titles {
		if in.Titles[i].LanguageCode != in.Contents[i].LanguageCode {
			return nil, "", errors.New("标题和正文的语言须一一对应")
		}
	}
	// 这里只校验时间戳范围；是否晚于当前时间由首次创建流程另行核对。
	if !validTimestamp(in.ScheduledAt) || !validTimestamp(in.ExpiresAt) {
		return nil, "", errors.New("时间须为 0 或有效的 Unix 毫秒时间戳")
	}
	data, err := json.Marshal(in) // 将整理后的完整请求编码为JSON，接收分站快照不参与此摘要。
	if err != nil {
		return nil, "", err
	}
	hash := sha256.Sum256(data) // 计算请求内容摘要，用于识别同编号重试或内容冲突，不是加密正文。
	return &in, hex.EncodeToString(hash[:]), nil
}

// validTimestamp 限制为 0 或公元 9999 年以内的 Unix 毫秒时间戳。
func validTimestamp(value int64) bool {
	return value >= 0 && value <= 253402300799999
}

// validateScope 限制接收范围；站点是否存在由 API 查询分站服务核对。
func validateScope(scope ReceiverScope) error {
	if scope.IsAll {
		if len(scope.OperatorIDs) != 0 {
			return errors.New("选择全部分站时不能再指定分站 ID")
		}
		return nil
	}
	if len(scope.OperatorIDs) == 0 || len(scope.OperatorIDs) > MaxReceivers {
		return errors.New("指定分站数量须为 1～10000")
	}
	seen := make(map[int64]bool, len(scope.OperatorIDs)) // 记录本次请求已出现的分站ID。
	for _, id := range scope.OperatorIDs {
		if id <= 0 || seen[id] {
			return errors.New("分站 ID 须为正整数且不能重复")
		}
		seen[id] = true
	}
	return nil
}

// normalizeTexts 校验语言和文字长度，保留正文原文，按语言排序使重试摘要稳定。
func normalizeTexts(in []LocalizedText, limit int) ([]LocalizedText, error) {
	if len(in) == 0 || len(in) > 20 {
		return nil, errors.New("标题和正文各须提供 1～20 种语言")
	}
	out := slices.Clone(in) // 保留调用方数组顺序，校验和排序在副本上完成。
	seen := make(map[string]bool, len(out))
	for _, text := range out {
		if len(text.LanguageCode) > 35 || !languagePattern.MatchString(text.LanguageCode) {
			return nil, errors.New("语言编码格式错误")
		}
		key := strings.ToLower(text.LanguageCode) // 仅用于忽略大小写去重，不改写返回的语言编码。
		if seen[key] || strings.TrimSpace(text.Text) == "" ||
			!utf8.ValidString(text.Text) || strings.ContainsRune(text.Text, 0) {
			return nil, errors.New("语言不能重复，文字须为非空 UTF-8 内容")
		}
		// 按Unicode字符数限制长度，不能用UTF-8字节数代替中文字数。
		if utf8.RuneCountInString(text.Text) > limit {
			return nil, errors.New("标题最多 200 字，正文最多 20000 字")
		}
		seen[key] = true
	}
	// 固定语言排列顺序，使相同多语言内容的请求摘要不受输入顺序影响。
	slices.SortFunc(out, func(a, b LocalizedText) int {
		return strings.Compare(a.LanguageCode, b.LanguageCode)
	})
	return out, nil
}

// ValidateCreateTime 只校验首次创建的时间，已创建请求即使过期也可以重复查询结果。
func ValidateCreateTime(in *CreateRequest, now time.Time) error {
	start := now.UnixMilli() // 默认立即发送，以当前时间作为过期时间的比较基准。
	if in.ScheduledAt > 0 {
		if in.ScheduledAt <= start {
			return errors.New("计划发送时间须晚于当前时间")
		}
		start = in.ScheduledAt // 定时发送改用计划时间，过期时间必须晚于计划发送时间。
	}
	if in.ExpiresAt > 0 && in.ExpiresAt <= start {
		return errors.New("有效期须晚于发送时间")
	}
	return nil
}
