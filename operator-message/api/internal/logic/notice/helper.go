package notice

import (
	"context"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/zrpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/core/rpc/coreclient"
	"oa.98ent.com/p9/operator-message/api/internal/svc"
	"oa.98ent.com/p9/operator-message/api/internal/types"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/inboxpb"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/membernoticepb"
)

// authenticate 直接调用本站Core核对Token及固定接口权限，不登记目录或修改角色。
func authenticate(ctx context.Context, service *svc.ServiceContext, logger logx.Logger, path, method string) (context.Context, *ctxdata.Claims, error) {
	if service.CoreRpc == nil {
		return nil, nil, status.Error(codes.Unavailable, "本站Core未配置")
	}
	token := ctxdata.RawTokenFromCtx(ctx)
	if token == "" || len(token) > 3800 {
		return nil, nil, status.Error(codes.Unauthenticated, "请先登录分站后台")
	}
	checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	// 在本次请求发出前关闭令牌校验方法的底层报文日志，失败和慢调用仍记录方法及耗时。
	zrpc.DontLogClientContentForMethod("/core.Core/checkToken")
	// 直接调用本站Core核对令牌，再转换认证身份，不依赖其他服务的认证包装实现。
	identity, err := service.CoreRpc.CheckToken(checkCtx, &coreclient.CheckTokenReq{
		AccessToken: token, // 当前访问令牌，不写日志。
	})
	if err != nil {
		return nil, nil, authError(logger, err)
	}
	if identity.GetUserId() <= 0 || identity.GetIsPlatform() || identity.GetTokenType() != "access" ||
		identity.GetOperatorCode() == "" || identity.GetExpiresAt() <= time.Now().Unix() {
		return nil, nil, status.Error(codes.PermissionDenied, "仅本站管理员访问令牌可查看通知")
	}
	claims := &ctxdata.Claims{
		UserID:       identity.GetUserId(),         // Core核实的管理员ID。
		UserCode:     identity.GetUserCode(),       // 管理员编码。
		Username:     identity.GetUsername(),       // 管理员账号。
		UserType:     ctxdata.UserTypeOperator,     // 已核实为分站管理员。
		OperatorCode: identity.GetOperatorCode(),   // 当前分站编码。
		RoleCodes:    identity.GetRoleCodes(),      // Core返回的角色范围。
		Salt:         identity.GetSalt(),           // 令牌身份版本。
		ExpiresAt:    identity.GetExpiresAt(),      // 原访问令牌到期秒数。
		IsPlatform:   false,                        // 分站身份。
		TokenType:    ctxdata.TokenTypeAccess,      // 已核实为访问令牌。
		ClientIP:     ctxdata.ClientIPFromCtx(ctx), // 保留当前请求来源IP。
	}
	// 直接调用本站Core核对当前固定接口权限，不改变角色授权。
	permission, err := service.CoreRpc.Enforce(checkCtx, &coreclient.EnforceReq{
		RoleCodes:    claims.RoleCodes,    // 认证角色，不能由请求覆盖。
		OperatorCode: claims.OperatorCode, // 认证分站作用域。
		Path:         path,                // 当前接口固定路径。
		Method:       method,              // 当前接口固定方法。
	})
	if err != nil {
		return nil, nil, authError(logger, err)
	}
	if !permission.GetAllowed() {
		return nil, nil, status.Error(codes.PermissionDenied, "没有当前通知接口权限")
	}
	return ctxdata.WithClaims(ctx, claims), claims, nil // 将Core核实身份传给消息RPC，保留当前请求生命周期。
}

// authError 内部故障统一返回不可用；认证与权限错误保留Core的业务状态。
func authError(logger logx.Logger, err error) error {
	if status.Code(err) == codes.Internal || status.Code(err) == codes.Unknown ||
		status.Code(err) == codes.Unavailable || status.Code(err) == codes.DeadlineExceeded {
		logger.Errorw("通知接口调用本站Core失败", logx.Field("error", err))
		return status.Error(codes.Unavailable, "本站认证服务暂不可用")
	}
	return err
}

// inboxContext 沿用内部RPC调用方式，传递Core核实的身份，不信任HTTP请求里的站点或用户ID。
func inboxContext(ctx context.Context, service *svc.ServiceContext, logger logx.Logger, path, method string) (context.Context, error) {
	// 复用Core认证和固定接口权限校验，成功后才允许调用收件RPC。
	ctx, _, err := authenticate(ctx, service, logger, path, method)
	if err != nil {
		return nil, err
	}
	if service.InboxRpc == nil {
		return nil, status.Error(codes.Unavailable, "分站消息RPC未配置")
	}
	return ctx, nil
}

// toNotice 保留多语言、毫秒时间和当前管理员阅读状态，空内容返回[]。
func toNotice(in *inboxpb.NoticeInfo) types.NoticeInfo {
	out := types.NoticeInfo{
		Id:         in.GetId(),                                         // 分站本地主键。
		MessageId:  in.GetMessageId(),                                  // 原总站通知ID。
		Type:       in.GetType(),                                       // 官方通知类型。
		Titles:     make([]types.NoticeText, 0, len(in.GetTitles())),   // 空数组不返回null。
		Contents:   make([]types.NoticeText, 0, len(in.GetContents())), // 列表省略正文。
		ReceivedAt: in.GetReceivedAt(),                                 // 首次入库毫秒。
		ExpiresAt:  in.GetExpiresAt(),                                  // 0永久有效。
		IsRead:     in.GetIsRead(),                                     // 当前管理员已读。
		ReadAt:     in.GetReadAt(),                                     // 0未读。
	}
	for _, text := range in.GetTitles() {
		out.Titles = append(out.Titles, types.NoticeText{
			LanguageCode: text.GetLanguageCode(), // 标题语言。
			Text:         text.GetText(),         // 原始标题。
		})
	}
	for _, text := range in.GetContents() {
		out.Contents = append(out.Contents, types.NoticeText{
			LanguageCode: text.GetLanguageCode(), // 正文语言。
			Text:         text.GetText(),         // 原始正文。
		})
	}
	return out
}

// toMemberRecord 各时间为Unix毫秒，已发送只表示Broker确认，不替代会员已读。
func toMemberRecord(in *membernoticepb.MemberNoticeRecord) types.MemberNoticeRecord {
	return types.MemberNoticeRecord{
		Id:                in.GetId(),                          // 原通知ID。
		RequestNo:         in.GetRequestNo(),                   // 原创建编号。
		Titles:            memberRecordTexts(in.GetTitles()),   // 多语言完整标题。
		Contents:          memberRecordTexts(in.GetContents()), // RPC返回的正文或摘要。
		ContentsTruncated: in.GetContentsTruncated(),           // 是否有正文被截断。
		ReceiverCount:     in.GetReceiverCount(),               // 原指定会员总数。
		BrokerAckedCount:  in.GetBrokerAckedCount(),            // Broker确认发布数。
		FailedCount:       in.GetFailedCount(),                 // 终止及过期未确认数。
		ReadCount:         in.GetReadCount(),                   // 个人已读数，独立于MQTT。
		Status:            in.GetStatus(),                      // 1待发送、2发送中、3已发送、4失败。
		CreatedAt:         in.GetCreatedAt(),                   // 创建Unix毫秒。
		ScheduledAt:       in.GetScheduledAt(),                 // 0立即。
		ExpiresAt:         in.GetExpiresAt(),                   // 0不过期。
		LastOperationAt:   in.GetLastOperationAt(),             // 已知持久化事件时间，不含未记录时间的失败。
		SourceCode:        in.GetSourceCode(),                  // 自动业务来源，手动为空。
		EventNo:           in.GetEventNo(),                     // 原业务事件编号。
		EventType:         in.GetEventType(),                   // 自动模板编码，手动为空。
	}
}

// memberRecordTexts 转换本页多语言文字，空结果为[]，不调用翻译或修改正文。
func memberRecordTexts(in []*membernoticepb.NoticeText) []types.NoticeText {
	result := make([]types.NoticeText, 0, len(in))
	for _, text := range in {
		result = append(result, types.NoticeText{
			LanguageCode: text.GetLanguageCode(), // 原语言编码。
			Text:         text.GetText(),         // RPC返回的原文或摘要。
		})
	}
	return result
}

// recordSender 每个原发送人最多查询一次本站Core，不存在或离线时保留ID，不冒用查询者。
func recordSender(ctx context.Context, service *svc.ServiceContext, logger logx.Logger, id int64, cache map[int64]types.MemberNoticeSender) types.MemberNoticeSender {
	if id == 0 {
		return types.MemberNoticeSender{
			Id:          0,      // 自动通知没有管理员，不向Core查询伪造的0号用户。
			DisplayName: "系统通知", // 实际业务来源由记录的source_code独立返回。
		}
	}
	if item, ok := cache[id]; ok {
		return item
	}
	item := types.MemberNoticeSender{
		Id: id, // 原创建管理员ID，资料缺失也保留。
	}
	claims := ctxdata.ClaimsFromCtx(ctx)
	if id == claims.UserID {
		item.Username = claims.Username // 当前管理员可使用Core刚核实的账号。
	}
	if ctx.Err() != nil {
		return item
	}
	// 直接调用本站Core.GetUserById，核对账号仍属于认证分站，名称仅作辅助展示。
	user, err := service.CoreRpc.GetUserById(ctx, &coreclient.IDReq{
		Id: id, // 从消息RPC取得的原发送人。
	})
	if err == nil && user.GetId() == id && user.GetOperatorCode() == claims.OperatorCode {
		item.Username = user.GetUsername()
		item.DisplayName = user.GetDisplayName()
	} else if err != nil && status.Code(err) != codes.NotFound {
		logger.Errorw("查询会员通知发送人资料失败，保留ID", logx.Field("sender_id", id), logx.Field("code", status.Code(err)))
	}
	cache[id] = item // 失败也缓存，当前页不重复请求。
	return item
}
