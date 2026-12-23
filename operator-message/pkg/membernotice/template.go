package membernotice

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	goi18n "github.com/nicksnyder/go-i18n/v2/i18n"
	i18ntemplate "github.com/nicksnyder/go-i18n/v2/i18n/template"
	"golang.org/x/text/language"
)

const (
	DepositProcessing         = "deposit_processing"          // 充值订单已创建，尚待审核。
	DepositSuccess            = "deposit_success"             // 充值资金已实际记入会员钱包。
	DepositRejected           = "deposit_rejected"            // 充值审核拒绝，必须提供原因。
	WithdrawalPending         = "withdrawal_pending"          // 提现订单已创建，正在审核。
	WithdrawalApproved        = "withdrawal_approved"         // 提现审核通过，不代表实际到账。
	WithdrawalRejected        = "withdrawal_rejected"         // 提现审核拒绝，必须提供原因。
	TaskClaimable             = "task_claimable"              // 任务完成，可手动领取奖金。
	TaskCredited              = "task_credited"               // 自动派发或手动领取后奖金已实际到账。
	ActivityCredited          = "activity_credited"           // 活动奖金已实际到账。
	ActivityScheduled         = "activity_scheduled"          // 审核通过，预计结算时间自动派发。
	ActivityClaimable         = "activity_claimable"          // 活动奖金当前可手动领取。
	ActivityClaimScheduled    = "activity_claim_scheduled"    // 指定时间后才可手动领取。
	RebateClaimable           = "rebate_claimable"            // 洗码返奖当前可领取。
	RebateClaimScheduled      = "rebate_claim_scheduled"      // 洗码返奖指定时间后才可领取。
	FeedbackReward            = "feedback_reward"             // 有奖反馈奖金已实际到账。
	AgentApplicationSubmitted = "agent_application_submitted" // 代理申请成功提交，尚未批准。
	AgentApplicationApproved  = "agent_application_approved"  // 代理申请已批准，不包含密码。
	AgentApplicationRejected  = "agent_application_rejected"  // 代理申请已拒绝。
)

// templateLocales 随程序编译，无需部署额外文件；不自动翻译或读取Core词典。
//
//go:embed locale/*.json
var templateLocales embed.FS

var templateLanguages = [...]string{"zh-CN", "zh-HK", "en-US"}

// templateParameters 声明每种模板的全部必填参数，拒绝多传和缺失字段。
var templateParameters = map[string][]string{
	DepositProcessing:         {"amount", "currency"},                                     // 金额使用十进制字符串，避免浮点精度损失。
	DepositSuccess:            {"amount", "currency"},                                     // 只用于已经实际入账的业务事件。
	DepositRejected:           {"reason"},                                                 // 业务方提供可公开展示的拒绝原因。
	WithdrawalPending:         {"amount", "currency"},                                     // 正在审核的提现金额和币种。
	WithdrawalApproved:        {"amount", "currency"},                                     // 审批通过，不提前宣称到账。
	WithdrawalRejected:        {"reason"},                                                 // 不得传入内部SQL、凭据或堆栈。
	TaskClaimable:             {"task_name", "amount", "currency"},                        // 任务原名和当前可领取金额。
	TaskCredited:              {"task_name", "amount", "currency"},                        // 自动和手动入账共用同一模板。
	ActivityCredited:          {"activity_name", "amount", "currency"},                    // 已到账，不用于审核通过阶段。
	ActivityScheduled:         {"activity_name", "amount", "currency", "settlement_time"}, // 预计派发时间含时区。
	ActivityClaimable:         {"activity_name", "amount", "currency"},                    // 提示到活动中心手动领取。
	ActivityClaimScheduled:    {"activity_name", "amount", "currency", "available_at"},    // 可领取时间含时区。
	RebateClaimable:           {"activity_name", "amount", "currency"},                    // 洗码返奖当前可领取。
	RebateClaimScheduled:      {"activity_name", "amount", "currency", "available_at"},    // 指定时间后可领取。
	FeedbackReward:            {"feedback_type", "amount", "currency"},                    // 反馈类型和已到账奖金。
	AgentApplicationSubmitted: {"agent_account"},                                          // 只展示申请账号，不复制手机号等申请资料。
	AgentApplicationApproved:  {"agent_account"},                                          // 不在通知正文保存或发送密码。
	AgentApplicationRejected:  {"reason"},                                                 // 可公开展示的拒绝原因。
}

var templateAmountPattern = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)
var templateCurrencyPattern = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,15}$`)
var loadTemplateBundle = sync.OnceValues(newTemplateBundle) // 首次调用时加载，错误返回调用方，不影响启动。

// TemplateContent 是待保存的多语言内容快照，身份、去重及入库由后续创建入口负责。
type TemplateContent struct {
	Titles   []Text // 三种语言的标题，供现有CreateRequest.Titles使用。
	Contents []Text // 与标题语言一一对应的正文，保存后不再随模板变化。
}

// RenderTemplate 生成三种语言纯文本，不写库、不调用RPC或发送MQTT。
// amount须为最多64字节的正十进制字符串；currency为2～16位大写字母数字编码。
// reason为1～500字的对客说明；参数禁止首尾空白和控制字符，输入内容不作为模板执行。
// task_name、activity_name、feedback_type、agent_account保留业务原文，最多100字；不自动翻译参数。
// settlement_time、available_at使用带时区的RFC3339时间；仅展示时间，不负责调度或判断是否已经可领取。
func RenderTemplate(code string, params map[string]string) (*TemplateContent, error) {
	if err := validateTemplateParams(code, params); err != nil {
		return nil, err
	}
	bundle, err := loadTemplateBundle() // 延迟加载内嵌语言文件，不增加启动或网络依赖。
	if err != nil {
		return nil, err
	}
	result := &TemplateContent{
		Titles:   make([]Text, 0, len(templateLanguages)), // 固定输出简体、繁体和英文。
		Contents: make([]Text, 0, len(templateLanguages)), // 所有语言都生成成功才返回。
	}
	for _, languageCode := range templateLanguages {
		localizer := goi18n.NewLocalizer(bundle, languageCode) // 复用项目go-i18n引擎和{{.参数}}语法。
		title, err := renderTemplateText(localizer, languageCode, code+".title", params)
		if err != nil {
			return nil, err
		}
		content, err := renderTemplateText(localizer, languageCode, code+".content", params)
		if err != nil {
			return nil, err
		}
		result.Titles = append(result.Titles, Text{
			LanguageCode: languageCode, // 与现有多语言标题字段一致。
			Text:         title,        // 已替换参数的标题。
		})
		result.Contents = append(result.Contents, Text{
			LanguageCode: languageCode, // 与对应标题使用同一种语言。
			Text:         content,      // 正文为纯文本，不能当作可信HTML展示。
		})
	}
	// 复用现有文字校验和排序，确保内容满足保存接口的长度及语言约束。
	result.Titles, err = prepareTexts(result.Titles, 200)
	if err != nil {
		return nil, err
	}
	result.Contents, err = prepareTexts(result.Contents, 20000)
	if err != nil {
		return nil, err
	}
	return result, nil
}

// newTemplateBundle 只读内嵌JSON；不使用Must或Fatal停止服务。
func newTemplateBundle() (*goi18n.Bundle, error) {
	bundle := goi18n.NewBundle(language.SimplifiedChinese)
	bundle.RegisterUnmarshalFunc("json", json.Unmarshal)
	for _, languageCode := range templateLanguages {
		if _, err := bundle.LoadMessageFileFS(templateLocales, "locale/"+languageCode+".json"); err != nil {
			return nil, fmt.Errorf("加载会员通知模板失败: %w", err)
		}
	}
	return bundle, nil
}

// validateTemplateParams 不转换浮点数、不修改参数；业务是否真实完成由接入层核验。
func validateTemplateParams(code string, params map[string]string) error {
	required, ok := templateParameters[code]
	if !ok {
		return errors.New("不支持的会员通知模板")
	}
	for _, name := range required {
		value := params[name]
		if value == "" {
			return fmt.Errorf("会员通知模板缺少参数: %s", name)
		}
		if !utf8.ValidString(value) || strings.TrimSpace(value) != value || utf8.RuneCountInString(value) > 500 {
			return fmt.Errorf("会员通知模板参数格式无效或超过500字: %s", name)
		}
		if strings.IndexFunc(value, unicode.IsControl) >= 0 {
			return fmt.Errorf("会员通知模板参数不能包含控制字符: %s", name)
		}
		if err := validateTemplateField(name, value); err != nil { // 检查金额、名称及展示时间的业务格式。
			return err
		}
	}
	for name := range params {
		if !slices.Contains(required, name) {
			return errors.New("会员通知模板包含不支持的参数")
		}
	}
	return nil
}

// validateTemplateField 校验具体业务参数；时间不读取当前时刻、不改变发送或领取时间。
func validateTemplateField(name, value string) error {
	switch name {
	case "amount":
		if len(value) > 64 || !templateAmountPattern.MatchString(value) || strings.Trim(value, "0.") == "" {
			return errors.New("通知金额须为最多64字节的正十进制字符串，不支持指数或千位分隔符")
		}
	case "currency":
		if !templateCurrencyPattern.MatchString(value) {
			return errors.New("通知币种须为2～16位大写字母数字编码，且以字母开头")
		}
	case "task_name", "activity_name", "feedback_type", "agent_account":
		if utf8.RuneCountInString(value) > 100 {
			return fmt.Errorf("会员通知模板名称参数最多100字: %s", name)
		}
	case "settlement_time", "available_at":
		if len(value) != len("2006-01-02T15:04:05Z") && len(value) != len("2006-01-02T15:04:05+08:00") {
			return fmt.Errorf("会员通知模板时间须为带时区的RFC3339秒精度格式: %s", name)
		}
		if _, err := time.Parse(time.RFC3339, value); err != nil {
			return fmt.Errorf("会员通知模板时间无效: %s", name)
		}
	}
	return nil
}

// renderTemplateText 保留翻译错误并核对实际语言，禁止缺翻译时静默回退或返回翻译键。
func renderTemplateText(localizer *goi18n.Localizer, languageCode, key string, params map[string]string) (string, error) {
	text, tag, err := localizer.LocalizeWithTag(&goi18n.LocalizeConfig{
		MessageID:    key,    // 固定模板编码加标题或正文后缀。
		TemplateData: params, // 只替换已校验参数，参数内容不会再次作为模板执行。
		TemplateParser: &i18ntemplate.TextParser{ // 按纯文本解析通知模板。
			Option: "missingkey=error", // 缺占位参数时返回错误，禁止输出<no value>。
		},
	})
	if err != nil || tag.String() != languageCode || strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("会员通知模板缺少翻译或渲染失败: %s/%s", languageCode, key)
	}
	return text, nil
}
