package noticeservicelogic

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/platform-message/pkg/notice"
	"oa.98ent.com/p9/platform-message/rpc/ent"
	entnotice "oa.98ent.com/p9/platform-message/rpc/ent/notice"
	"oa.98ent.com/p9/platform-message/rpc/pb/message"
)

// createInput 核对内部调用身份，转换并校验通知内容；创建人不能由请求指定。
func createInput(ctx context.Context, in *message.CreateNoticeRequest) (*notice.CreateRequest, string, error) {
	// 复用创建和列表共同的总站身份检查，不接受请求字段自报管理员身份。
	if err := platformIdentity(ctx); err != nil {
		return nil, "", err
	}
	if in == nil {
		return nil, "", status.Error(codes.InvalidArgument, "通知不能为空")
	}
	// 调用通知公共校验，复制并排序请求内容，返回规范化请求及用于幂等核对的摘要。
	req, hash, err := notice.PrepareCreate(notice.CreateRequest{
		RequestNo: in.RequestNo,         // 原创建编号。
		Type:      notice.Type(in.Type), // 当前只支持官方通知。
		Receivers: notice.ReceiverScope{
			IsAll:       in.IsAll,       // 原始全部选项，不随站点列表改变。
			OperatorIDs: in.OperatorIds, // 原始指定 ID，用于摘要校验。
		},
		Titles:      decodeTexts(in.Titles),   // 多语言标题。
		Contents:    decodeTexts(in.Contents), // 多语言正文。
		ScheduledAt: in.ScheduledAt,           // 计划发送时间。
		ExpiresAt:   in.ExpiresAt,             // 过期时间。
	})
	if err != nil {
		return nil, "", status.Error(codes.InvalidArgument, err.Error())
	}
	return req, hash, nil
}

// platformIdentity 核对API经Core验证后传来的总站访问身份；不在RPC层跨服务认证。
func platformIdentity(ctx context.Context) error {
	claims := ctxdata.ClaimsFromCtx(ctx)
	if claims == nil || claims.UserID <= 0 {
		return status.Error(codes.Unauthenticated, "请先登录总站")
	}
	if !claims.IsPlatform || !claims.UserType.IsPlatform() || !claims.TokenType.IsAccess() {
		return status.Error(codes.PermissionDenied, "仅总站管理员可访问通知")
	}
	return nil
}

// decodeTexts 将内部 RPC 类型转为通知保存类型。
func decodeTexts(in []*message.NoticeText) []notice.LocalizedText {
	out := make([]notice.LocalizedText, 0, len(in))
	for _, text := range in {
		out = append(out, notice.LocalizedText{
			LanguageCode: text.GetLanguageCode(), // 保留提交的语言编码。
			Text:         text.GetText(),         // 保留原文。
		})
	}
	return out
}

// existingCreate 依据管理员和请求编号查重，摘要不同则拒绝复用编号。
func existingCreate(ctx context.Context, db *ent.Client, req *notice.CreateRequest, hash string) (*message.CreateNoticeResponse, error) {
	// 实际查询通知和关联投递记录；只读，不因编号未命中而新增记录。
	row, err := db.Notice.Query().
		Where(entnotice.SenderIDEQ(ctxdata.UserIDFromCtx(ctx)), entnotice.RequestNoEQ(req.RequestNo)).
		WithDeliveries().
		Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// 编号相同但内容摘要不同不能当作重试，保留原通知并要求调用方换编号。
	if row.RequestHash != hash {
		return nil, status.Error(codes.AlreadyExists, "请求编号已使用，请勿更改原请求内容")
	}
	return &message.CreateNoticeResponse{
		MessageId:     row.ID,                           // 原通知 ID。
		ReceiverCount: int64(len(row.Edges.Deliveries)), // 原接收范围，不重新展开全部。
		IsDuplicate:   true,                             // 本次没有新建记录。
	}, nil
}
