package memberlogic

import (
	"context"
	"encoding/json"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/nyaruka/phonenumbers"
	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-crm/ent"
	"oa.98ent.com/p9/operator-crm/ent/agentuser"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/dao"
	agentdao "oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/dao/agent"
	memberdao "oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/dao/member"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/i18n"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/svc"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberpb"
)

var (
	// 邮箱验证正则
	emailRegex = regexp.MustCompile(`^[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}$`)
	// 用户名验证正则：只允许字母、数字、下划线、中文
	usernameRegex = regexp.MustCompile(`^[\w\p{Han}]{3,32}$`)
)

const (
	AccountTypeEmail    = registerMethodEmail
	AccountTypePhone    = registerMethodPhone
	AccountTypeUsername = registerMethodAccount
)

// PreCheckResults 预检查结果结构体
type PreCheckResults struct {
	EmailAvailable    bool
	MobileAvailable   bool
	UsernameAvailable bool
	IPLimitOK         bool
	Errors            map[string]error
	mu                sync.Mutex
}

type RegisterLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewRegisterLogic(ctx context.Context, svcCtx *svc.ServiceContext) *RegisterLogic {
	return &RegisterLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// Register 使用 H5 API 解析的厅及代理归属注册会员。
func (l *RegisterLogic) Register(in *memberpb.RegisterMemberRequest) (*memberpb.RegisterMemberResponse, error) {
	operatorCode := ctxdata.OperatorCodeFromCtx(l.ctx)
	if operatorCode == "" {
		l.Errorf("[1] 参数校验 | Missing operator code")
		return nil, fmt.Errorf("missing operator code")
	}
	account, accountType := l.getAccountAndType(in)
	password := in.GetPassword()
	if !validMemberPassword(password) {
		l.Errorf("[1] 参数校验 | Invalid password: %s", password)
		return nil, fmt.Errorf("invalid password")
	}

	passwordHash, err := dao.HashPassword(password)
	if err != nil {
		return nil, fmt.Errorf("failed to hash password: %w", err)
	}

	l.Infof("[1] 参数校验 | Validation passed for %s: %s", accountType, account)

	// 并行执行前置检查（这些检查互相独立，不涉及事务）
	preChecks := l.executePreChecks(in)
	if len(preChecks.Errors) > 0 {
		for key, err := range preChecks.Errors {
			l.Errorf("[2] 前置检查 | Pre-check failed [%s]: %v", key, err)
		}
		return nil, xerr.RpcErr(xerr.BadRequest(i18n.InvalidParam))
	}
	nickname, err := resolveNickname(l.svcCtx, "", account)
	if err != nil {
		return nil, err
	}
	crmCtx := ctxdata.WithOperatorCode(l.ctx, operatorCode)
	var created *ent.Member
	err = dao.WithTx(crmCtx, l.svcCtx.DB, func(tx *ent.Tx) error {
		// 在事务中执行代理相关检查和会员创建
		agentID, err := l.resolveAgentTx(crmCtx, tx, in.GetPromoCode(), operatorCode)
		if err != nil {
			l.Errorf("[3] 代理解析 | Failed to resolve agent, error: %v", err)
			tx.Rollback() // 回滚事务
			return err
		}
		l.Infof("[3] 代理解析 | Agent resolved successfully, agentID: %d", agentID)

		// 检查代理会员数限制
		if err := l.checkAgentMemberLimit(crmCtx, tx, agentID, int64(in.GetAgentMemberLimit())); err != nil {
			l.Errorf("[4] 会员数限制 | Agent member limit check failed, agentID: %d, error: %v", agentID, err)
			return err
		}
		l.Infof("[4] 会员数限制 | Agent member limit check passed, agentID: %d", agentID)

		// 根据注册标识类型检查对应的唯一性
		if err := l.checkAccountAvailable(crmCtx, tx, account, accountType); err != nil {
			l.Errorf("[5] 账号检查 | Account availability check failed, error: %v", err)
			tx.Rollback() // 回滚事务
			return err
		}
		l.Infof("[5] 账号检查 | Account check passed, %s: %s", accountType, account)
		clientIP := ctxdata.ClientIPFromCtx(l.ctx)
		// 检查IP注册限制
		if err := l.checkIPRegistrationLimit(crmCtx, tx, clientIP, int64(in.GetIpMemberRegisterLimit())); err != nil {
			l.Errorf("[6] IP限制 | IP registration limit check failed, error: %v", err)
			tx.Rollback() // 回滚事务
			return err
		}
		// 创建会员身份
		created, err = l.createMemberIdentityTx(crmCtx, tx, in, account, accountType, passwordHash, agentID, nickname)
		if err != nil {
			l.Errorf("[7] 创建会员 | Failed to create member identity, error: %v", err)
			tx.Rollback() // 回滚事务
			return err
		}

		// 更新代理会员数统计
		if err := agentdao.BumpMemberCounts(crmCtx, tx, agentID); err != nil {
			l.Errorf("[8] 统计更新 | Failed to update agent member count, agentID: %d, error: %v", agentID, err)
			tx.Rollback() // 回滚事务
			return err
		}
		l.Infof("[8] 统计更新 | Agent member count updated successfully, agentID: %d", agentID)

		return nil
	})
	if err != nil {
		l.Errorf("创建会员 | Member registration transaction failed, error: %v", err)
		return nil, fmt.Errorf("member registration failed: %w", err)
	}

	l.Infof("[9] 注册完成 | Member registration successful, memberID: %d, %s: %s", created.ID, accountType, account)

	// 发布注册事件（在事务外异步执行）
	go l.PublishMemberEvent(l.ctx, created, account, accountType)

	return &memberpb.RegisterMemberResponse{
		Id:             created.ID,                // 会员数据库主键
		Code:           created.Code,              // 会员对外编号
		MemberGlobalId: created.GlobalID.String(), // 会员全局唯一标识
		Token:          l.generateOneTimeToken(),
	}, nil
}

// 模拟一次性登录凭证 TODO: 后续替换为更安全的实现
func (l *RegisterLogic) generateOneTimeToken() string {
	// 这里可以根据实际需求生成一次性登录凭证，例如使用 UUID 或 JWT
	return fmt.Sprintf("token_%d", time.Now().UnixNano())
}

// executePreChecks 并行执行所有前置检查
func (l *RegisterLogic) executePreChecks(in *memberpb.RegisterMemberRequest) *PreCheckResults {
	results := &PreCheckResults{
		Errors: make(map[string]error),
	}

	var wg sync.WaitGroup
	email := strings.TrimSpace(in.GetEmail())
	phoneCc := strings.TrimSpace(in.GetPhoneCc())
	phoneNo := strings.TrimSpace(in.GetPhoneNo())
	username := strings.TrimSpace(in.GetUsername())

	// 检查验证码
	wg.Add(1)
	go func() {
		defer wg.Done()
		err := l.validateCaptcha(in)
		results.mu.Lock()
		defer results.mu.Unlock()
		if err != nil {
			results.Errors["captcha"] = err
		}
	}()

	// 检查Email可用性
	if len(email) > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := l.checkEmailAvailable(email)
			results.mu.Lock()
			defer results.mu.Unlock()
			if err != nil {
				results.Errors["email"] = err
				results.EmailAvailable = false
			} else {
				results.EmailAvailable = true
			}
		}()
	}

	// 检查Mobile可用性
	if len(phoneCc) > 0 && len(phoneNo) > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := l.checkPhoneAvailable(phoneCc, phoneNo)
			results.mu.Lock()
			defer results.mu.Unlock()
			if err != nil {
				results.Errors["mobile"] = err
				results.MobileAvailable = false
			} else {
				results.MobileAvailable = true
			}
		}()
	}

	// 检查Username可用性
	if len(username) > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := l.checkUsernameAvailable(username)
			results.mu.Lock()
			defer results.mu.Unlock()
			if err != nil {
				results.Errors["username"] = err
				results.UsernameAvailable = false
			} else {
				results.UsernameAvailable = true
			}
		}()
	}

	wg.Wait()
	l.Infof("[2] 前置检查 | Pre-checks completed, Email available: %v, Mobile available: %v, Username available: %v",
		results.EmailAvailable, results.MobileAvailable, results.UsernameAvailable)

	return results
}

// 获取账号及账号类型
func (l *RegisterLogic) getAccountAndType(in *memberpb.RegisterMemberRequest) (account string, accountType string) {
	email := strings.TrimSpace(in.GetEmail())
	phoneCc := strings.TrimSpace(in.GetPhoneCc())
	phoneNo := strings.TrimSpace(in.GetPhoneNo())
	username := strings.TrimSpace(in.GetUsername())

	switch {
	case len(username) > 0:
		return username, AccountTypeUsername
	case len(email) > 0:
		return email, AccountTypeEmail
	case len(phoneCc) > 0 && len(phoneNo) > 0:
		return phoneCc + phoneNo, AccountTypePhone
	default:
		return "", ""
	}
}

// 获取推广码对应上级代理
func (l *RegisterLogic) getAgentByPromoCode(ctx context.Context, promoCode string) (int64, error) {
	// TODO: 实现根据推广码获取上级代理逻辑
	return 0, fmt.Errorf("get agent by promo code not implemented")
}

// 图形、拖拽验证码校验 (Captcha Validation)
func (l *RegisterLogic) validateCaptcha(in *memberpb.RegisterMemberRequest) error {
	// 根据注册请求中的验证码模式进行校验
	switch in.GetRegisterCaptchaMode() {
	case 1: // 图形验证码
		// TODO: 实现图形验证码校验逻辑
		return fmt.Errorf("graphic captcha validation not implemented")
	case 2: // 短信验证码
		// TODO: 实现短信验证码校验逻辑
		return fmt.Errorf("sms captcha validation not implemented")
	default:
		// 不需要验证码
	}
	return nil
}

// 安全码校验 (Security Code - Email/Mobile) Email/手机号注册时需要验证码，目前已取消这类验证，只做预留接口
func (l *RegisterLogic) validateSecurityCode(in *memberpb.RegisterMemberRequest) error {
	// TODO: 实现安全码校验逻辑
	return nil
}

// checkEmailAvailable 检查Email是否可用
func (l *RegisterLogic) checkEmailAvailable(email string) error {
	email = strings.TrimSpace(email)
	if len(email) == 0 {
		return fmt.Errorf("email cannot be empty")
	}
	if len(email) > 254 {
		return fmt.Errorf("email length cannot exceed 254 characters")
	}

	// 使用标准库验证
	if _, err := mail.ParseAddress(email); err != nil {
		return fmt.Errorf("invalid email format: %w", err)
	}

	// 额外的正则验证
	if !emailRegex.MatchString(email) {
		return fmt.Errorf("email format does not meet requirements")
	}

	return nil
}

// checkPhoneAvailable 检查Phone是否可用，使用Google libphonenumber库
func (l *RegisterLogic) checkPhoneAvailable(phoneCc, phoneNo string) error {
	phoneCc = strings.TrimSpace(phoneCc)
	phoneNo = strings.TrimSpace(phoneNo)

	if len(phoneCc) == 0 {
		return fmt.Errorf("phone country code cannot be empty")
	}
	if len(phoneNo) == 0 {
		return fmt.Errorf("phone number cannot be empty")
	}

	// 确保phoneCc以+开头
	if !strings.HasPrefix(phoneCc, "+") {
		phoneCc = "+" + phoneCc
	}

	// 合并为完整的国际格式手机号
	fullNumber := phoneCc + phoneNo

	// 解析手机号
	parsedNumber, err := phonenumbers.Parse(fullNumber, "")
	if err != nil {
		return fmt.Errorf("invalid phone number format: %w", err)
	}

	// 验证手机号是否有效
	if !phonenumbers.IsValidNumber(parsedNumber) {
		return fmt.Errorf("phone number validation failed: invalid or non-existent number")
	}

	// 验证是否为移动设备号码
	numberType := phonenumbers.GetNumberType(parsedNumber)
	if numberType != phonenumbers.MOBILE && numberType != phonenumbers.FIXED_LINE_OR_MOBILE {
		return fmt.Errorf("please enter a valid mobile phone number")
	}

	return nil
}

// checkUsernameAvailable 检查Username是否可用
func (l *RegisterLogic) checkUsernameAvailable(username string) error {
	username = strings.TrimSpace(username)
	if len(username) == 0 {
		return fmt.Errorf("username cannot be empty")
	}
	if len(username) < 3 || len(username) > 32 {
		return fmt.Errorf("username length must be between 3-32 characters")
	}

	if !usernameRegex.MatchString(username) {
		return fmt.Errorf("username can only contain letters, numbers, underscores, and Chinese characters")
	}

	return nil
}

// checkAccountAvailable 检查账号是否可用（包括用户名、邮箱、手机号）
func (l *RegisterLogic) checkAccountAvailable(ctx context.Context, tx *ent.Tx, account string, accountType string) error {
	switch accountType {
	case AccountTypeUsername:
		exists, err := l.svcCtx.Member.UsernameExistsTx(ctx, tx, account)
		if err != nil {
			return fmt.Errorf("failed to check username existence: %w", err)
		}
		if exists {
			return fmt.Errorf("username already exists")
		}
	case AccountTypeEmail:
		_, emailLookupHash, err := l.seal(&account, strings.ToLower)
		if err != nil {
			return fmt.Errorf("failed to convert email to lookupHash: %w", err)
		}
		exists, err := l.svcCtx.Member.EmailExistsTx(ctx, tx, *emailLookupHash)
		if err != nil {
			return fmt.Errorf("failed to check email existence: %w", err)
		}
		if exists {
			return fmt.Errorf("email already exists")
		}
	case AccountTypePhone:
		_, phoneLookupHash, err := l.seal(&account, strings.ToLower)
		if err != nil {
			return fmt.Errorf("failed to convert phone to lookupHash: %w", err)
		}
		exists, err := l.svcCtx.Member.MobileExistsTx(ctx, tx, *phoneLookupHash)
		if err != nil {
			return fmt.Errorf("failed to check phone existence: %w", err)
		}
		if exists {
			return fmt.Errorf("phone number already exists")
		}
	default:
		return fmt.Errorf("account, email, or phone cannot be empty")
	}
	return nil
}

func (l *RegisterLogic) seal(v *string, normalize func(string) string) (*string, *string, error) {
	cryptor := l.svcCtx.Cryptor
	if v == nil {
		return nil, nil, nil
	}
	value := strings.TrimSpace(*v)
	if normalize != nil {
		value = normalize(value)
	}
	if value == "" {
		return nil, nil, nil
	}
	if cryptor == nil {
		return nil, nil, fmt.Errorf("field encryption is not configured")
	}
	ct, e := cryptor.Seal(value)
	if e != nil {
		return nil, nil, e
	}
	var hash *string
	if normalize != nil {
		h, e := cryptor.LookupHash(value)
		if e != nil {
			return nil, nil, e
		}
		hash = &h
	}
	return &ct, hash, nil
}

// checkIPRegistrationLimit 检查IP注册限制
func (l *RegisterLogic) checkIPRegistrationLimit(ctx context.Context, tx *ent.Tx, clientIP string, IPMemberRegisterLimit int64) error {
	if IPMemberRegisterLimit == 0 {
		l.Infof("[6] IP限制 | No IP registration limit, IP: %s", clientIP)
		return nil
	}
	count, err := l.svcCtx.Member.RegisterIPCountTx(ctx, tx, clientIP)
	if err != nil {
		return fmt.Errorf("query IP registration count failed: %w", err)
	}
	if count >= IPMemberRegisterLimit {
		return fmt.Errorf("IP registration limit exceeded")
	}

	l.Infof("[6] IP限制 | IP registration limit check, IP: %s, count: %d, limit: %d", clientIP, count, IPMemberRegisterLimit)
	return nil
}

// checkAgentMemberLimit 检查代理会员数限制
// 参数 agentMemberLimit: 代理可接纳的最大会员数，0表示不限制
func (l *RegisterLogic) checkAgentMemberLimit(ctx context.Context, tx *ent.Tx, agentID int64, agentMemberLimit int64) error {
	// 如果限制为0或小于0，表示不限制
	if agentMemberLimit <= 0 {
		l.Infof("[4] 会员数限制检查通过 | No limit for agent members, agentID: %d", agentID)
		return nil
	}

	// 查询代理当前会员数
	memberCount, err := l.svcCtx.Member.CountByAgentIDTx(ctx, tx, agentID)
	if err != nil {
		return fmt.Errorf("query agent member count failed: %w", err)
	}

	// 检查是否达到或超过限制
	if memberCount >= agentMemberLimit {
		return fmt.Errorf("agent members limit exceeded: current=%d, limit=%d", memberCount, agentMemberLimit)
	}

	l.Infof("[4] 会员数限制检查通过 | Agent member limit check passed, agentID: %d, current: %d, limit: %d", agentID, memberCount, agentMemberLimit)
	return nil
}

// resolveAgentTx 在事务内解析代理（包括推广码处理）
func (l *RegisterLogic) resolveAgentTx(ctx context.Context, tx *ent.Tx, promoCode, operatorCode string) (int64, error) {
	// 未指定代理时，读取当前厅代理配置里的现金生产代理。
	useDefaultAgent := promoCode == ""
	var agentID int64
	if useDefaultAgent {
		defaultAgentID, err := agentdao.DefaultMemberRegistrationAgentIDTx(ctx, tx)
		if err != nil {
			return 0, fmt.Errorf("query default registration agent failed: %w", err)
		}
		if defaultAgentID <= 0 {
			return 0, fmt.Errorf("default registration agent is not configured")
		}
		agentID = defaultAgentID
	} else {
		// 校验代理属于当前厅且可接纳会员，默认代理须为二级。
		agentQuery := tx.AgentUser.Query().Where(
			agentuser.PromoCodeEQ(promoCode),
		)
		validAgent, err := agentQuery.First(ctx)
		if err != nil {
			l.Errorf("[3] 代理解析 | Failed to validate registration agent, operatorCode: %s, promoCode: %s, expectedStatus: %d, error: %v", operatorCode, promoCode, memberAgentStatusNormal, err)
			return 0, fmt.Errorf("validate registration agent failed: %w", err)
		}
		if validAgent.Level < 1 || validAgent.Status != memberAgentStatusNormal {
			return 0, fmt.Errorf("invalid agent: level=%d, status=%d", validAgent.Level, validAgent.Status)
		}
		if validAgent == nil {
			l.Errorf("[3] 代理解析 | Failed to validate registration agent, validAgent is nil, operatorCode: %s, promoCode: %s, expectedStatus: %d, error: %v", operatorCode, promoCode, memberAgentStatusNormal, err)
			if useDefaultAgent {
				return 0, fmt.Errorf("default registration agent is invalid")
			}
			return 0, xerr.BadRequest(i18n.InvalidParam)
		}
		agentID = validAgent.ID
		// TODO 目前只处理了代理推广码，后续需处理会员推广码和活动推广码的逻辑
		/*
			推广码/邀请码处理 (Retrieve PromoCode role)
			 - 推广码类型：
				a. 代理推广码（agent share code）→ 直接作为上级代理
				b. 会员推广码（user share code）→ 继承推广会员的上级代理
				c. 活动推广码（promotion code）→ 获取活动信息、判断全民代理类型
				- 如果推广码无效 → 使用默认代理
		*/
	}
	return agentID, nil
}

// createMemberIdentityTx 在事务内创建会员身份
func (l *RegisterLogic) createMemberIdentityTx(ctx context.Context, tx *ent.Tx, in *memberpb.RegisterMemberRequest, account, accountType, passwordHash string, agentID int64, nickname string) (*ent.Member, error) {
	code, err := generateMemberCode(ctx, tx, l.svcCtx.Member)
	if err != nil {
		l.Errorf("[7] 创建会员 | Failed to generate member code, error: %v", err)
		return nil, err
	}
	inviteCode, err := generateMemberInviteCode(ctx, tx, l.svcCtx.Member)
	if err != nil {
		l.Errorf("[7] 创建会员 | Failed to generate invite code, error: %v", err)
		return nil, err
	}
	l.Infof("[7] 创建会员 | Member code generated successfully, code: %s, inviteCode: %s", code, inviteCode)
	udid := ctxdata.UdidFromCtx(l.ctx)
	clientIP := ctxdata.ClientIPFromCtx(l.ctx)
	createParams := memberdao.CreateParams{
		AgentID:       agentID,
		PasswordHash:  &passwordHash,
		Nickname:      nickname,                   // 会员昵称
		AvatarID:      defaultMemberAvatarID,      // 会员头像URL
		AvatarFrameID: defaultMemberAvatarFrameID, // 会员头像框URL
		Code:          code,
		InviteCode:    inviteCode,

		RegisterMethod:     accountType,
		RegisterChannel:    *in.RegisterChannel,
		RegisterIP:         &clientIP,
		RegisterDeviceCode: &udid,
		RegisterDomain:     in.RegisterDomain,
	}
	switch accountType {
	case AccountTypeUsername:
		createParams.Account = &account
	case AccountTypeEmail:
		emailCiphertext, emailLookupHash, err := l.seal(&account, strings.ToLower)
		if err != nil {
			return nil, fmt.Errorf("转换邮箱为lookupHash和密文失败: %w", err)
		}
		createParams.EmailLookupHash = emailLookupHash
		createParams.EmailCiphertext = emailCiphertext
	case AccountTypePhone:
		phoneCiphertext, phoneLookupHash, err := l.seal(&account, strings.ToLower)
		if err != nil {
			return nil, fmt.Errorf("转换手机号为lookupHash和密文失败: %w", err)
		}
		createParams.PhoneLookupHash = phoneLookupHash
		createParams.PhoneCiphertext = phoneCiphertext
	}
	func() {
		bytes, _ := json.Marshal(createParams)
		l.Infof("[7] 创建会员 | Preparing to create member,CreateParams: %s", string(bytes))
	}()
	created, err := l.svcCtx.Member.CreateTx(ctx, tx, createParams)
	if err != nil {
		l.Errorf("[7] 创建会员 | Failed to create member identity, account: %s, error: %v", account, err)
		return nil, err
	}
	l.Infof("[7] 创建会员 | Member identity created successfully, memberID: %d, account: %s", created.ID, account)

	return created, nil
}

// PublishMemberEvent 发布会员相关事件
func (l *RegisterLogic) PublishMemberEvent(ctx context.Context, created *ent.Member, account string, accountType string) error {
	l.svcCtx.KafkaEventHandler.PublishMemberRegisteredEvent(l.ctx, created)
	l.Infof("[10] 事件发布 | Published member registered event, memberID: %d, account: %s, type: %s", created.ID, account, accountType)
	return nil
}
