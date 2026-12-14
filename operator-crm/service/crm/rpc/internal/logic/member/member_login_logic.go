package memberlogic

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-crm/ent"
	"oa.98ent.com/p9/operator-crm/ent/memberauth"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/dao"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/i18n"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/svc"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberpb"
)

type MemberLoginLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewMemberLoginLogic(ctx context.Context, svcCtx *svc.ServiceContext) *MemberLoginLogic {
	return &MemberLoginLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// MemberLogin 会员登录
func (l *MemberLoginLogic) MemberLogin(in *memberpb.MemberLoginRequest) (*memberpb.MemberLoginResponse, error) {
	// 参数验证
	account := strings.TrimSpace(in.GetAccount())
	password := strings.TrimSpace(in.GetPassword())
	operatorCode := ctxdata.OperatorCodeFromCtx(l.ctx)
	loginIP := ctxdata.ClientIPFromCtx(l.ctx)
	deviceCode := ctxdata.UdidFromCtx(l.ctx)
	l.Infof("[MemberLogin] account=%s, operatorCode=%s, loginIp=%s, deviceCode=%s",
		account, operatorCode, loginIP, deviceCode)

	if account == "" || password == "" || operatorCode == "" {
		l.Errorf("[MemberLogin] missing required fields: account=%s, operatorCode=%s", account, operatorCode)
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}

	// 创建上下文，包含分站编码
	ctx := ctxdata.WithOperatorCode(l.ctx, operatorCode)

	// 查询会员认证信息
	auth, err := l.svcCtx.DB.MemberAuth.Query().
		Where(
			memberauth.UsernameEQ(account),
			memberauth.OperatorCodeEQ(operatorCode),
		).
		Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			l.Errorf("[MemberLogin] member auth not found: account=%s, operatorCode=%s", account, operatorCode)
			return nil, xerr.BadRequest(i18n.AuthPasswordIncorrect)
		}
		l.Errorf("[MemberLogin] query member auth failed: %v", err)
		return nil, err
	}

	l.Infof("[MemberLogin] member auth found: memberId=%d", auth.MemberID)

	// 验证密码
	if auth.LoginPasswordHash == nil || *auth.LoginPasswordHash == "" {
		l.Errorf("[MemberLogin] member has no login password set: memberId=%d", auth.MemberID)
		return nil, xerr.BadRequest(i18n.AuthPasswordIncorrect)
	}
	if !dao.CheckPassword(*auth.LoginPasswordHash, password) {
		l.Errorf("[MemberLogin] password mismatch: memberId=%d, account=%s", auth.MemberID, account)
		return nil, xerr.BadRequest(i18n.AuthPasswordIncorrect)
	}

	l.Infof("[MemberLogin] password verified: memberId=%d", auth.MemberID)

	// 查询会员信息
	memberRecord, err := l.svcCtx.DB.Member.Get(ctx, auth.MemberID)
	if err != nil {
		if ent.IsNotFound(err) {
			l.Errorf("[MemberLogin] member not found: memberId=%d", auth.MemberID)
			return nil, xerr.BadRequest(i18n.AuthPasswordIncorrect)
		}
		l.Errorf("[MemberLogin] query member failed: %v", err)
		return nil, err
	}

	l.Infof("[MemberLogin] member found: memberId=%d, status=%d", memberRecord.ID, memberRecord.Status)

	// 检查会员状态
	if memberRecord.Status != 1 { // 1 = 正常，2 = 冻结，3 = 禁用
		l.Errorf("[MemberLogin] member status invalid: memberId=%d, status=%d", memberRecord.ID, memberRecord.Status)
		return nil, xerr.BadRequest(i18n.AuthPasswordIncorrect)
	}

	// 更新会员登录信息
	now := time.Now()
	var firstLoginAt *time.Time
	if memberRecord.FirstLoginAt == nil {
		// 首次登录，设置首次登录时间
		firstLoginAt = &now
	}

	updateBuilder := l.svcCtx.DB.Member.UpdateOneID(memberRecord.ID).
		SetLastLoginAt(now)

	if loginIP != "" {
		updateBuilder.SetLastLoginIP(loginIP)
	}
	if deviceCode != "" {
		updateBuilder.SetLastLoginDeviceCode(deviceCode)
	}
	if firstLoginAt != nil {
		updateBuilder.SetFirstLoginAt(*firstLoginAt)
	}

	updated, err := updateBuilder.Save(ctx)
	if err != nil {
		l.Errorf("[MemberLogin] failed to update member login info: memberId=%d, error=%v", memberRecord.ID, err)
		return nil, err
	}

	l.Infof("[MemberLogin] member login info updated: memberId=%d, lastLoginAt=%v, lastLoginIp=%s",
		updated.ID, updated.LastLoginAt, updated.LastLoginIP)

	// 生成 Token
	tokenInfo := l.generateTokens(memberRecord.ID, auth.MemberID, operatorCode)

	l.Infof("[MemberLogin] tokens generated: memberId=%d, accessExpire=%d", memberRecord.ID, tokenInfo.Expire)

	// 构建会员公开信息
	memberPublic := &memberpb.MemberPublic{
		Id:             memberRecord.ID,
		Account:        account,
		Code:           memberRecord.Code,
		Nickname:       "",
		Status:         int32(memberRecord.Status),
		OperatorCode:   operatorCode,
		CreatedAt:      memberRecord.CreatedAt.Unix(),
		LastLoginAt:    updated.LastLoginAt.Unix(),
		MemberGlobalId: memberRecord.GlobalID.String(),
	}

	// 返回登录响应
	return &memberpb.MemberLoginResponse{
		Token:  tokenInfo,
		Member: memberPublic,
	}, nil
}

// generateTokens 生成 Access Token 和 Refresh Token
func (l *MemberLoginLogic) generateTokens(memberID int64, authID int64, operatorCode string) *memberpb.MemberTokenInfo {
	// TODO: 实现完整的 JWT token 生成逻辑
	// 目前使用简化实现，实际应该使用 JWT 或其他安全的 token 机制

	now := time.Now()
	accessExpire := int64(86400)    // 24小时
	refreshExpire := int64(2592000) // 30天

	// 临时令牌依次保存会员ID、签发Unix秒、有效秒数及分站编码；仅供内部联调，不具备签名认证能力。
	accessToken := fmt.Sprintf("access_token_%d_%d_%d_%s", memberID, now.Unix(), accessExpire, operatorCode)
	refreshToken := fmt.Sprintf("refresh_token_%d_%d_%d_%s", memberID, now.Unix(), refreshExpire, operatorCode)

	return &memberpb.MemberTokenInfo{
		AccessToken:   accessToken,
		RefreshToken:  refreshToken,
		Expire:        accessExpire,
		RefreshExpire: refreshExpire,
	}
}
