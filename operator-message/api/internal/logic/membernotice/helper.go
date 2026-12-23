package membernotice

import (
	"context"
	"crypto/sha256"
	"regexp"
	"strconv"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/operator-message/api/internal/membermqtt"
	"oa.98ent.com/p9/operator-message/api/internal/svc"
	"oa.98ent.com/p9/operator-message/api/internal/types"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/membernoticepb"
)

var temporaryOperatorCode = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

// memberSession 是会员接口共用的认证结果；正式认证只需替换authenticateMember的实现。
type memberSession struct {
	identity  *membernoticepb.MemberInboxIdentity // 登录所属分站及会员。
	expiresAt int64                               // 登录到期Unix秒，不由MQTT续期。
}

// memberIdentity 复用会员认证结果，旧请求身份仅用于一致性检查，再核对消息RPC配置。
// 当前临时Token无签名，不调用管理员Core或CRM、不修改数据库；正式认证统一替换authenticateMember。
func memberIdentity(ctx context.Context, service *svc.ServiceContext, operatorCode string, memberID int64) (*membernoticepb.MemberInboxIdentity, error) {
	session, err := authenticateMember(ctx, service) // 收件接口与MQTT凭据共用身份及撤销检查。
	if err != nil {
		return nil, err
	}
	identity := session.identity
	if (operatorCode != "" && operatorCode != identity.OperatorCode) || (memberID != 0 && memberID != identity.MemberId) {
		return nil, status.Error(codes.PermissionDenied, "请求会员或分站与临时令牌不一致")
	}
	if service.MemberNoticeRpc == nil {
		return nil, status.Error(codes.Unavailable, "会员消息RPC未配置")
	}
	return identity, nil
}

// authenticateMember 解析临时身份后查询Redis撤销标记；不验证签名，不访问业务数据库。
func authenticateMember(ctx context.Context, service *svc.ServiceContext) (*memberSession, error) {
	token := ctxdata.RawTokenFromCtx(ctx)
	session, err := parseTemporaryMember(token, time.Now().Unix()) // Unix秒用于登录有效期检查。
	if err != nil {
		return nil, err
	}
	sessionHash := sha256.Sum256([]byte(token)) // 原Token不写入Redis，不传给Broker。
	if err := membermqtt.CheckSession(ctx, service.Events, sessionHash); err != nil {
		return nil, err
	}
	return session, nil
}

// parseTemporaryMember 仅接受新CRM临时Access格式并解析期限，拒绝Refresh、旧格式和过期Token，不证明本人身份。
func parseTemporaryMember(token string, now int64) (*memberSession, error) {
	failure := status.Error(codes.Unauthenticated, "会员临时令牌无效或已过期，请重新登录")
	if len(token) > 256 || !strings.HasPrefix(token, "access_token_") {
		return nil, failure
	}
	// 只分前三个下划线，剩余完整保留OP_617E72等含下划线的分站编码。
	parts := strings.SplitN(strings.TrimPrefix(token, "access_token_"), "_", 4)
	if len(parts) != 4 || !temporaryOperatorCode.MatchString(parts[3]) {
		return nil, failure
	}
	memberID, valid := temporaryPositiveInt(parts[0]) // 会员ID必须为不溢出的正整数。
	if !valid {
		return nil, failure
	}
	issuedAt, valid := temporaryPositiveInt(parts[1]) // 签发时间为Unix秒，不能在未来。
	if !valid || issuedAt > now {
		return nil, failure
	}
	lifetime, valid := temporaryPositiveInt(parts[2]) // 有效期为秒，最多沿用CRM的24小时。
	if !valid || lifetime > 86400 || now-issuedAt >= lifetime {
		return nil, failure
	}
	return &memberSession{
		identity: &membernoticepb.MemberInboxIdentity{ // 临时身份仅供联调，未验证签名。
			OperatorCode: parts[3], // 临时Token声明的分站，后续由正式认证结果提供。
			MemberId:     memberID, // 临时Token声明的会员，不作为管理员身份传递。
		},
		expiresAt: issuedAt + lifetime, // 已校验签发时间及最大期限，登录到期不延长。
	}, nil
}

// temporaryPositiveInt 复用临时Token数字校验，拒绝溢出、非正数和非标准十进制格式。
func temporaryPositiveInt(value string) (int64, bool) {
	number, err := strconv.ParseInt(value, 10, 64)
	return number, err == nil && number > 0 && strconv.FormatInt(number, 10) == value
}

// toMemberNotice 逐字段保留多语言、毫秒时间和个人阅读状态，列表省略正文时返回[]。
func toMemberNotice(in *membernoticepb.MemberNoticeInfo) types.MemberNoticeInfo {
	result := types.MemberNoticeInfo{
		Id:          in.GetId(),                                         // 与MQTT提醒notice_id一致。
		Titles:      make([]types.NoticeText, 0, len(in.GetTitles())),   // 空标题数组不返回null。
		Contents:    make([]types.NoticeText, 0, len(in.GetContents())), // 列表为空，详情含完整正文。
		CreatedAt:   in.GetCreatedAt(),                                  // 创建Unix毫秒。
		ScheduledAt: in.GetScheduledAt(),                                // 计划发送Unix毫秒，0立即。
		ExpiresAt:   in.GetExpiresAt(),                                  // 过期Unix毫秒，0不过期。
		IsRead:      in.GetIsRead(),                                     // 仅当前会员个人已读状态。
		ReadAt:      in.GetReadAt(),                                     // 首次阅读Unix毫秒，0未读。
	}
	for _, text := range in.GetTitles() {
		result.Titles = append(result.Titles, types.NoticeText{
			LanguageCode: text.GetLanguageCode(), // 原标题语言编码。
			Text:         text.GetText(),         // 原标题文字。
		})
	}
	for _, text := range in.GetContents() {
		result.Contents = append(result.Contents, types.NoticeText{
			LanguageCode: text.GetLanguageCode(), // 原正文语言编码。
			Text:         text.GetText(),         // 原正文文字。
		})
	}
	return result
}
