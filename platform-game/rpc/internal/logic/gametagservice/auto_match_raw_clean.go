package gametagservicelogic

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

// CleanedGameData 清洗后的游戏数据
type CleanedGameData struct {
	GameType   string   `json:"game_type,omitempty"`  // 游戏类型: fish, slot, live, table, arcade, crash, card, lottery, sports
	Features   []string `json:"features,omitempty"`   // 特性列表
	Tags       []string `json:"tags,omitempty"`       // 标签列表
	RTP        string   `json:"rtp,omitempty"`        // RTP: 30-100
	Volatility string   `json:"volatility,omitempty"` // 波动率: 1-5 或评级词
}

// 已知功能正则表达式映射
var featureRegexMap = map[string]string{
	"promo_spin":    `(?i)(promo.*spin|promotional.*spin|促销.*旋转)`,
	"buy_feature":   `(?i)(buy.*feature|购买.*特性|购买.*功能|buy.*spin)`,
	"free_spin":     `(?i)(free.*spin|free.*game|免费旋转|free.*turn|freespin)`,
	"jackpot":       `(?i)(jackpot|彩金|大奖)`,
	"bonus_game":    `(?i)(bonus.*game|bonus.*round|奖励.*游戏|bonus.*feature)`,
	"hold_and_spin": `(?i)(hold.*spin|hold.*win|hold.*and|hold.*turn)`,
	"respin":        `(?i)(re-?spin|respin|重新旋转)`,
	"megaways":      `(?i)(megaways|mega.*ways)`,
	"wild":          `(?i)(wild|百搭|万能)`,
	"auto_play":     `(?i)(auto.*play|自动播放|自动旋转)`,
	"gamble":        `(?i)(gamble|赌博|冒险模式)`,
	"scatter":       `(?i)(scatter|分散符|散射)`,
	"multiplier":    `(?i)(multiplier|倍增|倍数)`,
	"lucky_draw":    `(?i)(lucky.*draw|幸运抽签|抽奖)`,
}

// 游戏类型正则表达式映射（按优先级顺序）
var gameTypeRegexMap = []struct {
	name    string
	pattern string
}{
	{"fish", `(?i)(fish|捕鱼|钓鱼)`},
	{"slot", `(?i)(slot|老虎机|视频老虎机|slots|mach|老虎|slot.*machine)`},
	{"live", `(?i)(live|真人|视讯)`},
	{"table", `(?i)(table|桌子|桌面|百家乐|轮盘|21点|table.*game)`},
	{"arcade", `(?i)(arcade|街机|弹球)`},
	{"crash", `(?i)(crash|飞行|坠机|爆炸|crash.*game)`},
	{"card", `(?i)(card|卡|扑克|blackjack|poker|德州)`},
	{"lottery", `(?i)(lottery|彩票|乐透|lotto)`},
	{"sports", `(?i)(sports|体育|足球|篮球|棒球)`},
}

// 表头分类正则
var rtpHeaderRegex = regexp.MustCompile(`(?i)(rtp|返回率|回报率)`)
var volatilityHeaderRegex = regexp.MustCompile(`(?i)(volatility|volatility|波动|波动率|volatility.*level|risk)`)
var gameTypeHeaderRegex = regexp.MustCompile(`(?i)(game.*type|type|类型|分类|game.*class)`)
var tagHeaderRegex = regexp.MustCompile(`(?i)(tag|标签|玩法|特色|theme|主题|feature|特征)`)

// 肯定标记值
var positiveMarks = []string{"✓", "●", "Y", "YES", "1", "是", "支持", "true", "TRUE"}

// 否定标记值
var negativeMarks = []string{"N", "NO", "0", "-", "否", "不支持", "false", "FALSE"}

// NormalizeToken 标准化Token
func NormalizeToken(s string) string {
	if s == "" {
		return ""
	}

	// 转小写
	s = strings.ToLower(s)

	// 去除特殊字符，只保留字母、数字、中文
	var result strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Han, r) {
			result.WriteRune(r)
		}
	}

	normalized := result.String()

	// 丢弃空串、纯数字、>64字符
	if normalized == "" || len(normalized) > 64 {
		return ""
	}

	// 检查是否为纯数字
	allDigits := true
	for _, r := range normalized {
		if !unicode.IsDigit(r) {
			allDigits = false
			break
		}
	}
	if allDigits {
		return ""
	}

	return normalized
}

// IsPositiveMark 检查是否为肯定标记
func IsPositiveMark(value string) bool {
	value = strings.TrimSpace(value)
	for _, mark := range positiveMarks {
		if strings.EqualFold(value, mark) {
			return true
		}
	}
	return false
}

// IsNegativeMark 检查是否为否定标记
func IsNegativeMark(value string) bool {
	value = strings.TrimSpace(value)
	for _, mark := range negativeMarks {
		if strings.EqualFold(value, mark) {
			return true
		}
	}
	return false
}

// ExtractGameType 提取游戏类型
func ExtractGameType(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}

	for _, gt := range gameTypeRegexMap {
		if regexp.MustCompile(gt.pattern).MatchString(value) {
			return gt.name
		}
	}
	return ""
}

// ExtractFeatures 从值中提取特性
func ExtractFeatures(value string) []string {
	var features []string
	value = strings.TrimSpace(value)

	for featureName, pattern := range featureRegexMap {
		if regexp.MustCompile(pattern).MatchString(value) {
			features = append(features, featureName)
		}
	}

	return features
}

// SplitTags 拆分标签字符串
func SplitTags(value string) []string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}

	// 按分隔符拆分
	var tags []string
	separators := []string{"、", ",", "，", "/", ";", "；", "|", "\n"}

	parts := []string{value}
	for _, sep := range separators {
		var newParts []string
		for _, part := range parts {
			newParts = append(newParts, strings.Split(part, sep)...)
		}
		parts = newParts
	}

	for _, tag := range parts {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			continue
		}

		// 长度 2-40，排除纯数字和 URL
		if len(tag) < 2 || len(tag) > 40 {
			continue
		}

		// 检查是否为纯数字
		allDigits := true
		for _, r := range tag {
			if !unicode.IsDigit(r) {
				allDigits = false
				break
			}
		}
		if allDigits {
			continue
		}

		// 检查是否为URL
		if strings.Contains(tag, "://") || strings.Contains(tag, "http") {
			continue
		}

		tags = append(tags, strings.ToLower(tag))
	}

	return tags
}

// CleanRawRow 清洗原始数据行
// rawJSON 格式: {表头: 单元格值}
func CleanRawRow(rawJSON string) *CleanedGameData {
	if rawJSON == "" {
		return &CleanedGameData{}
	}

	var rawData map[string]interface{}
	if err := json.Unmarshal([]byte(rawJSON), &rawData); err != nil {
		return &CleanedGameData{}
	}

	cleaned := &CleanedGameData{
		Features: []string{},
		Tags:     []string{},
	}

	// 创建表头列表，按名称排序
	var headers []string
	for header := range rawData {
		headers = append(headers, header)
	}

	// 处理每一列
	for _, header := range headers {
		value := rawData[header]
		if value == nil {
			continue
		}

		// 转为字符串
		valueStr := ""
		switch v := value.(type) {
		case string:
			valueStr = v
		case float64:
			valueStr = json.Number(fmt.Sprintf("%v", v)).String()
		case bool:
			valueStr = fmt.Sprintf("%v", v)
		default:
			valueStr = fmt.Sprintf("%v", v)
		}

		valueStr = strings.TrimSpace(valueStr)
		headerLower := strings.ToLower(header)

		// 跳过表头以 _ 开头或值为空的列
		if strings.HasPrefix(headerLower, "_") || valueStr == "" {
			continue
		}

		// 1. RTP 表头（优先级最高）
		if cleaned.RTP == "" && rtpHeaderRegex.MatchString(header) {
			// 验证RTP值在 30-100 范围
			if isValidRTP(valueStr) {
				cleaned.RTP = valueStr
				continue
			}
		}

		// 2. 波动率表头
		if cleaned.Volatility == "" && volatilityHeaderRegex.MatchString(header) {
			cleaned.Volatility = valueStr
			continue
		}

		// 3. 类型表头
		if cleaned.GameType == "" && gameTypeHeaderRegex.MatchString(header) {
			gameType := ExtractGameType(valueStr)
			if gameType != "" {
				cleaned.GameType = gameType
				continue
			}
		}

		// 4. 功能/标签处理
		// 4a. 肯定标记 - 列名作为功能
		if IsPositiveMark(valueStr) {
			features := ExtractFeatures(header)
			if len(features) > 0 {
				cleaned.Features = append(cleaned.Features, features...)
				continue
			}
		}

		// 4b. 否定标记 - 忽略
		if IsNegativeMark(valueStr) {
			continue
		}

		// 4c. 其它文字，且表头是标签类
		if tagHeaderRegex.MatchString(header) {
			tags := SplitTags(valueStr)
			cleaned.Tags = append(cleaned.Tags, tags...)

			// 认得的功能词同时写入 features
			features := ExtractFeatures(valueStr)
			if len(features) > 0 {
				cleaned.Features = append(cleaned.Features, features...)
			}
		}
	}

	// 去重
	cleaned.Features = removeDuplicates(cleaned.Features)
	cleaned.Tags = removeDuplicates(cleaned.Tags)

	return cleaned
}

// isValidRTP 验证 RTP 值是否在 30-100 范围
func isValidRTP(value string) bool {
	value = strings.TrimSpace(value)

	// 尝试解析为数字
	var rtpVal float64
	if _, err := fmt.Sscanf(value, "%f", &rtpVal); err != nil {
		return false
	}

	return rtpVal >= 30 && rtpVal <= 100
}

// removeDuplicates 移除数组中的重复元素
func removeDuplicates(arr []string) []string {
	seen := make(map[string]bool)
	var result []string

	for _, item := range arr {
		if !seen[item] {
			seen[item] = true
			result = append(result, item)
		}
	}

	return result
}
