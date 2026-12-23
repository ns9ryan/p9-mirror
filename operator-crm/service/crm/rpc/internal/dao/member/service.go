package member

import (
	"context"

	"entgo.io/ent/dialect"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/operator-crm/ent"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/dao"
)

// agentScopeFromCtx 调用方是代理身份时返回其 ID（作为会员归属范围限制），管理员返回 0（不限）。
func agentScopeFromCtx(ctx context.Context) int64 {
	c := ctxdata.ClaimsFromCtx(ctx)
	if c != nil && c.UserType.IsAgent() {
		return c.UserID
	}
	return 0
}

// Service 会员数据访问
type Service struct {
	exportDB                 *ent.Client // same driver without SQL debug logging of sensitive filters
	contactBindingCodeDriver dialect.Driver
	db                       *ent.Client          // Ent数据库客户端
	autoLevel                *dao.MemberAutoLevel // 会员自动层级DAO
	vipLevel                 *dao.MemberVipLevel  // 会员VIP等级DAO
}

// New 创建会员数据访问服务
func New(db *ent.Client, autoLevel *dao.MemberAutoLevel, vipLevel *dao.MemberVipLevel, contactBindingCodeDriver dialect.Driver) *Service {
	exportDB := db
	if contactBindingCodeDriver != nil {
		exportDB = ent.NewClient(ent.Driver(contactBindingCodeDriver))
	}
	return &Service{
		exportDB:                 exportDB,
		contactBindingCodeDriver: contactBindingCodeDriver,
		db:                       db,
		autoLevel:                autoLevel,
		vipLevel:                 vipLevel,
	}
}
