// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package membernotice

import (
	"context"
	"time"

	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/operator-message/api/internal/svc"
	"oa.98ent.com/p9/operator-message/api/internal/types"
	"oa.98ent.com/p9/operator-message/rpc/pb/operatormessagerpc/membernoticepb"
)

type ListMemberNoticesLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// NewListMemberNoticesLogic 创建会员收件查询逻辑，关联当前请求，不在构造时执行RPC。
func NewListMemberNoticesLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListMemberNoticesLogic {
	return &ListMemberNoticesLogic{
		Logger: logx.WithContext(ctx), // 关联本次HTTP请求日志。
		ctx:    ctx,                   // 保留请求取消及超时。
		svcCtx: svcCtx,                // 复用已有非阻塞消息RPC客户端。
	}
}

// ListMemberNotices 解析临时Token身份后调用会员收件RPC，只读返回本页标题及个人状态。
func (l *ListMemberNoticesLogic) ListMemberNotices(req *types.ListMemberNoticesRequest) (resp *types.ListMemberNoticesResponse, err error) {
	identity, err := memberIdentity(l.ctx, l.svcCtx, req.OperatorCode, req.MemberID) // 从临时Token获取会员范围。
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(l.ctx, 5*time.Second) // 本次查询最多5秒，不影响API监听。
	defer cancel()
	// 直接调用会员收件RPC，由其执行会员隔离、有效期及分页，不在API查询数据库。
	result, err := l.svcCtx.MemberNoticeRpc.ListForMember(ctx, &membernoticepb.ListMemberNoticesRequest{
		Identity: identity,     // 临时Token声明的会员范围，不作为正式登录证明。
		Page:     req.Page,     // 非正页码由RPC按1处理。
		PageSize: req.PageSize, // 默认20、最大100，由RPC统一处理。
	})
	if err != nil {
		return nil, err
	}
	resp = &types.ListMemberNoticesResponse{
		List:  make([]types.MemberNoticeInfo, 0, len(result.GetList())), // 空结果为[]。
		Total: result.GetTotal(),                                        // 有效收件总数。
	}
	for _, notice := range result.GetList() {
		resp.List = append(resp.List, toMemberNotice(notice)) // 只转换标题及个人状态，不标记已读。
	}
	return resp, nil
}
