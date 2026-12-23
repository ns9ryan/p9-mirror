package membernotice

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

const MaxMembers = 1000 // 单次指定最多1000名会员，避免无限查询和写入。

var requestPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
var languagePattern = regexp.MustCompile(`^[A-Za-z]{2,8}(-[A-Za-z0-9]{1,8})*$`)

// Text 保存一种语言的标题或正文，不自动翻译。
type Text struct {
	LanguageCode string `json:"language_code"` // 语言编码，同组不能重复。
	Text         string `json:"text"`          // 保留原始文字和空白。
}

// CreateRequest 只包含创建内容，分站和发送人必须从认证上下文取得。
type CreateRequest struct {
	RequestNo   string  `json:"request_no"`   // 同一分站、管理员的请求编号，重试不变。
	MemberIDs   []int64 `json:"member_ids"`   // 当前分站接收会员的数据库ID。
	Titles      []Text  `json:"titles"`       // 1～20种语言，标题最多200字。
	Contents    []Text  `json:"contents"`     // 对应语言正文，最多20000字。
	ScheduledAt int64   `json:"scheduled_at"` // Unix毫秒，0立即处理。
	ExpiresAt   int64   `json:"expires_at"`   // Unix毫秒，0不过期。
}

// Prepare 校验并复制请求，返回稳定摘要；不检查会员归属、不写库、不发送消息。
func Prepare(in CreateRequest) (*CreateRequest, string, error) {
	if !requestPattern.MatchString(in.RequestNo) {
		return nil, "", errors.New("请求编号须为1～64位字母、数字、下划线或短横线")
	}
	var err error
	in.MemberIDs, err = prepareMembers(in.MemberIDs) // 校验数量、正整数及重复，排序副本供稳定去重。
	if err != nil {
		return nil, "", err
	}
	in.Titles, err = prepareTexts(in.Titles, 200)
	if err != nil {
		return nil, "", err
	}
	in.Contents, err = prepareTexts(in.Contents, 20000)
	if err != nil {
		return nil, "", err
	}
	if len(in.Titles) != len(in.Contents) {
		return nil, "", errors.New("标题和正文的语言须一一对应")
	}
	for index, title := range in.Titles {
		if title.LanguageCode != in.Contents[index].LanguageCode {
			return nil, "", errors.New("标题和正文的语言须一一对应")
		}
	}
	if in.ScheduledAt < 0 || in.ExpiresAt < 0 || in.ScheduledAt > 253402300799999 || in.ExpiresAt > 253402300799999 {
		return nil, "", errors.New("时间须为0或有效的Unix毫秒时间戳")
	}
	data, err := json.Marshal(in) // 编码完整规范化请求，时间和接收人也参与去重。
	if err != nil {
		return nil, "", err
	}
	hash := sha256.Sum256(data) // 摘要用于判断内容是否一致，不加密或改写正文。
	return &in, hex.EncodeToString(hash[:]), nil
}

// prepareMembers 核对指定会员范围并排序副本，不改变调用方数组，不检查会员归属。
func prepareMembers(ids []int64) ([]int64, error) {
	if len(ids) == 0 || len(ids) > MaxMembers {
		return nil, errors.New("每次须指定1～1000名会员")
	}
	out := slices.Clone(ids) // 排序副本，不改变前端或调用方的原数组。
	slices.Sort(out)         // 接收人顺序不影响同一请求的去重。
	for index, id := range out {
		if id <= 0 || (index > 0 && id == out[index-1]) {
			return nil, errors.New("会员ID须为正整数且不能重复")
		}
	}
	return out, nil
}

// prepareTexts 校验并按语言排序副本，保留用户输入的原文。
func prepareTexts(texts []Text, limit int) ([]Text, error) {
	if len(texts) == 0 || len(texts) > 20 {
		return nil, errors.New("标题和正文各须提供1～20种语言")
	}
	out := slices.Clone(texts) // 不改变调用方语言顺序。
	seen := make(map[string]bool, len(out))
	for _, text := range out {
		language := strings.ToLower(text.LanguageCode) // 仅用于忽略大小写去重，不改写语言编码。
		if len(text.LanguageCode) > 35 || !languagePattern.MatchString(text.LanguageCode) || seen[language] {
			return nil, errors.New("语言编码格式无效或重复")
		}
		if strings.TrimSpace(text.Text) == "" || !utf8.ValidString(text.Text) || strings.ContainsRune(text.Text, 0) {
			return nil, errors.New("通知文字须为非空UTF-8内容")
		}
		if utf8.RuneCountInString(text.Text) > limit {
			return nil, errors.New("标题最多200字，正文最多20000字")
		}
		seen[language] = true
	}
	slices.SortFunc(out, func(left, right Text) int {
		return strings.Compare(left.LanguageCode, right.LanguageCode)
	})
	return out, nil
}

// ValidateTime 仅首次保存时检查未来时间，已保存请求重试仍应返回原结果。
func ValidateTime(in *CreateRequest, now time.Time) error {
	start := now.UnixMilli() // 立即发送以当前毫秒时间为有效期下限。
	if in.ScheduledAt > 0 {
		if in.ScheduledAt <= start {
			return errors.New("计划发送时间须晚于当前时间")
		}
		start = in.ScheduledAt // 定时通知的过期时间必须晚于计划时间。
	}
	if in.ExpiresAt > 0 && in.ExpiresAt <= start {
		return errors.New("有效期须晚于发送时间")
	}
	return nil
}
