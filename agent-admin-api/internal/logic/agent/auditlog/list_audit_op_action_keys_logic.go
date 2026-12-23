package auditlog

import (
	"context"

	"oa.98ent.com/p9/agent-admin-api/internal/svc"
	"oa.98ent.com/p9/agent-admin-api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type ListAuditOpActionKeysLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 操作日志动作键选项列表（用于前端 select）
func NewListAuditOpActionKeysLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListAuditOpActionKeysLogic {
	return &ListAuditOpActionKeysLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

// agentOpActionKeys 列出代理后台所有已接入审计上报的操作动作键。
// key 与 operator-crm RPC logic 中 audit.Change 第三个参数保持一致。
var agentOpActionKeys = []types.AuditActionKeyOption{
	// ── 代理管理 ──────────────────────────────────────
	{Key: "agent.sub.create", Value: "新增下级代理"},
	{Key: "agent.delete", Value: "删除代理"},
	{Key: "agent.status.update", Value: "修改代理状态"},
	{Key: "agent.profile.update", Value: "修改代理资料"},
	{Key: "agent.remark.update", Value: "修改代理备注"},
	{Key: "agent.share-rate.update", Value: "修改代理占成"},
	{Key: "agent.payout-restricted.update", Value: "修改出款限制"},
	// ── 代理个人 ──────────────────────────────────────
	{Key: "agent.password.update", Value: "修改登录密码"},
	{Key: "agent.withdraw-password.reset", Value: "重置提现密码"},
	// ── 会员管理 ──────────────────────────────────────
	{Key: "member.create", Value: "创建会员"},
	{Key: "member.status.update", Value: "修改会员状态"},
	{Key: "member.chat.update", Value: "修改聊天开关"},
	{Key: "member.betting.update", Value: "修改投注开关"},
	{Key: "member.withdrawal.update", Value: "修改提款开关"},
	{Key: "member.contact.update", Value: "修改会员联系资料"},
	{Key: "member.remark.update", Value: "修改会员备注"},
	{Key: "member.contact.binding-codes.send", Value: "发送验证码"},
}

func (l *ListAuditOpActionKeysLogic) ListAuditOpActionKeys() (*types.ListAuditOpActionKeysResp, error) {
	return &types.ListAuditOpActionKeysResp{List: agentOpActionKeys}, nil
}
