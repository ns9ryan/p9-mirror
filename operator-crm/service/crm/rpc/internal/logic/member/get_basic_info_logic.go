package memberlogic

import (
	"context"

	"sort"

	"oa.98ent.com/p9/operator-crm/ent"
	memberdao "oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/dao/member"

	"oa.98ent.com/p9/common/xerr"

	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/svc"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetBasicInfoLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetBasicInfoLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetBasicInfoLogic {
	return &GetBasicInfoLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// 查询会员当前自动层级及注册来源, 会员ID或者会员编码二选一，优先会员ID
func (l *GetBasicInfoLogic) GetBasicInfo(in *memberpb.GetMemberContextRequest) (*memberpb.GetMemberBasicInfoResponse, error) {
	if in.GetMemberId() <= 0 && in.GetMemberCode() == "" {
		return nil, xerr.BadRequest("common.invalidParam")
	}

	var (
		m   *ent.Member
		err error
	)
	// id > 0 优先使用会员ID查询，否则使用会员编码查询
	if in.GetMemberId() > 0 {
		m, err = l.svcCtx.Member.GetMemberWithContextData(l.ctx, in.GetMemberId(), memberdao.ContextKindBasic)
		if err != nil {
			return nil, xerr.RpcErr(err)
		}
	} else {
		m, err = l.svcCtx.Member.GetMemberWithContextDataByCode(l.ctx, in.GetMemberCode(), memberdao.ContextKindBasic)
		if err != nil {
			return nil, xerr.RpcErr(err)
		}
	}
	vipLevel := int64(0)
	if m.Edges.VipLevel != nil {
		vipLevel = m.Edges.VipLevel.Level
	}
	resp := &memberpb.GetMemberBasicInfoResponse{
		Id:                 m.ID,
		Code:               m.Code,
		GlobalId:           m.GlobalID.String(),
		AutoLevel:          m.AutoLevelID,
		VipLevel:           vipLevel,
		OperatorCode:       m.OperatorCode,
		RegisterIp:         m.RegisterIP,
		RegisterDeviceCode: m.RegisterDeviceCode,
		AgentId:            m.AgentID,
		AgentAccountId:     m.AgentAccountID,
		InviterMemberId:    m.InviterMemberID,
		FixedLevels:        make([]int64, 0),
		RegisteredAt:       m.CreatedAt.UnixMilli(),
	}
	for _, assignment := range m.Edges.FixedLevelAssignments {
		resp.FixedLevels = append(resp.FixedLevels, assignment.FixedLevelID)
	}
	sort.Slice(resp.FixedLevels, func(i, j int) bool { return resp.FixedLevels[i] < resp.FixedLevels[j] })
	return resp, nil
}
