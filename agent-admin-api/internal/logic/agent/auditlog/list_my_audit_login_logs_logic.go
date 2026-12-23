// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package auditlog

import (
	"context"
	"net/url"
	"strconv"
	"time"

	"oa.98ent.com/p9/agent-admin-api/internal/svc"
	"oa.98ent.com/p9/agent-admin-api/internal/types"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/i18n"
	"oa.98ent.com/p9/log-center/sdk"

	"github.com/zeromicro/go-zero/core/logx"
)

type ListMyAuditLoginLogsLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 我的登录日志（来自 Log Center）
func NewListMyAuditLoginLogsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListMyAuditLoginLogsLogic {
	return &ListMyAuditLoginLogsLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *ListMyAuditLoginLogsLogic) ListMyAuditLoginLogs(req *types.ListAuditLoginLogsReq) (*types.ListAuditLoginLogsResp, error) {
	if req == nil {
		req = &types.ListAuditLoginLogsReq{}
	}
	claims := ctxdata.ClaimsFromCtx(l.ctx)
	if claims == nil {
		return &types.ListAuditLoginLogsResp{List: []types.AuditLoginLogItem{}}, nil
	}
	if l.svcCtx.AuditQuery == nil {
		return &types.ListAuditLoginLogsResp{List: []types.AuditLoginLogItem{}}, nil
	}

	params := url.Values{}
	params.Set("eventType", "LOGIN")
	params.Set("actionKey", "agent.login")
	params.Set("account", claims.Username)

	if req.ActorAccount != "" {
		params.Set("actorAccount", req.ActorAccount)
	}
	if req.Page > 0 {
		params.Set("page", strconv.Itoa(int(req.Page)))
	}
	if req.PageSize > 0 {
		params.Set("pageSize", strconv.Itoa(int(req.PageSize)))
	}
	if req.TimeStart > 0 {
		params.Set("from", time.Unix(req.TimeStart, 0).UTC().Format(time.RFC3339Nano))
	}
	if req.TimeEnd > 0 {
		params.Set("to", time.Unix(req.TimeEnd, 0).UTC().Format(time.RFC3339Nano))
	}
	if req.Status != "" {
		params.Set("status", req.Status)
	}

	page, err := l.svcCtx.AuditQuery.ListEvents(l.ctx, sdk.Operator, claims.OperatorCode, params)
	if err != nil {
		return nil, err
	}

	list := make([]types.AuditLoginLogItem, 0, len(page.Items))
	for _, event := range page.Items {
		list = append(list, types.AuditLoginLogItem{
			EventId:      event.EventID,
			ActorId:      event.ActorID,
			ActorAccount: event.ActorAccount,
			EventTimeMs:  event.EventTime.UnixMilli(),
			Status:       event.Status,
			StatusLabel:  i18n.TG(l.ctx, i18n.CodeAgent, i18n.GroupFront, "audit.status."+event.Status),
			Ip:           event.IP,
			Udid:         event.UDID,
			DeviceType:   event.DeviceType,
			ActionKey:    event.ActionKey,
			FailReason:   event.FailReason,
		})
	}

	return &types.ListAuditLoginLogsResp{
		List:     list,
		Page:     int32(page.Page),
		PageSize: int32(page.PageSize),
		HasMore:  page.HasMore,
	}, nil
}
