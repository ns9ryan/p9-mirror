package memberlogic

import (
	"context"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/i18n"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/svc"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberpb"

	"github.com/zeromicro/go-zero/core/logx"
)

// 单次批量查询允许的最大会员数量
const batchGetMemberCodesLimit = 100

// BatchGetMemberCodesLogic 批量查询会员对外编号的业务逻辑
type BatchGetMemberCodesLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewBatchGetMemberCodesLogic 创建批量查询会员对外编号的业务逻辑
func NewBatchGetMemberCodesLogic(ctx context.Context, svcCtx *svc.ServiceContext) *BatchGetMemberCodesLogic {
	return &BatchGetMemberCodesLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// BatchGetMemberCodes 批量查询会员对外编号
func (l *BatchGetMemberCodesLogic) BatchGetMemberCodes(in *memberpb.BatchGetMemberCodesRequest) (*memberpb.BatchGetMemberCodesResponse, error) {
	// 必须使用服务端可信的厅上下文
	if ctxdata.OperatorCodeFromCtx(l.ctx) == "" {
		return nil, xerr.RpcErr(xerr.Unauthorized(i18n.Unauthorized))
	}

	memberIDs := in.GetMemberIds()
	if len(memberIDs) > batchGetMemberCodesLimit {
		return nil, xerr.RpcErr(xerr.BadRequest(i18n.InvalidParam))
	}

	// 空列表直接返回空结果
	if len(memberIDs) == 0 {
		return &memberpb.BatchGetMemberCodesResponse{
			MemberCodeItems: make([]*memberpb.MemberCodeItem, 0),
		}, nil
	}

	// 校验会员ID并去重
	memberIDSet := make(map[int64]struct{}, len(memberIDs))
	uniqueMemberIDs := make([]int64, 0, len(memberIDs))
	for _, memberID := range memberIDs {
		if memberID <= 0 {
			return nil, xerr.RpcErr(xerr.BadRequest(i18n.InvalidParam))
		}

		if _, exists := memberIDSet[memberID]; exists {
			continue
		}

		memberIDSet[memberID] = struct{}{}
		uniqueMemberIDs = append(uniqueMemberIDs, memberID)
	}

	// 只查询当前厅内存在的会员
	rows, err := l.svcCtx.Member.GetCodesByIDs(l.ctx, uniqueMemberIDs)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}

	// 未找到的会员不返回
	items := make([]*memberpb.MemberCodeItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, &memberpb.MemberCodeItem{
			MemberId:   row.ID,   // CRM 会员数据库主键
			MemberCode: row.Code, // 会员对外编号
		})
	}

	return &memberpb.BatchGetMemberCodesResponse{
		MemberCodeItems: items,
	}, nil
}
