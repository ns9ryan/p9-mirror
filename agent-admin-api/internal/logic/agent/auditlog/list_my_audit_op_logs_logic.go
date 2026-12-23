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

type ListMyAuditOpLogsLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 我的操作日志（来自 Log Center）
func NewListMyAuditOpLogsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListMyAuditOpLogsLogic {
	return &ListMyAuditOpLogsLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *ListMyAuditOpLogsLogic) ListMyAuditOpLogs(req *types.ListAuditOpLogsReq) (*types.ListAuditOpLogsResp, error) {
	if req == nil {
		req = &types.ListAuditOpLogsReq{}
	}
	claims := ctxdata.ClaimsFromCtx(l.ctx)
	if claims == nil {
		return &types.ListAuditOpLogsResp{List: []types.AuditOpLogItem{}}, nil
	}
	if l.svcCtx.AuditQuery == nil {
		return &types.ListAuditOpLogsResp{List: []types.AuditOpLogItem{}}, nil
	}

	params := url.Values{}
	params.Set("eventType", "OPERATION")
	params.Set("actorId", strconv.FormatInt(claims.UserID, 10))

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
	if req.ActionKey != "" {
		params.Set("actionKey", req.ActionKey)
	}
	if req.TargetId != "" {
		params.Set("targetId", req.TargetId)
	}

	page, err := l.svcCtx.AuditQuery.ListEvents(l.ctx, sdk.Operator, claims.OperatorCode, params)
	if err != nil {
		return nil, err
	}

	list := make([]types.AuditOpLogItem, 0, len(page.Items))
	for _, event := range page.Items {
		item := types.AuditOpLogItem{
			EventId:           event.EventID,
			ActorId:           event.ActorID,
			ActorAccount:      event.ActorAccount,
			EventTimeMs:       event.EventTime.UnixMilli(),
			Status:            event.Status,
			StatusLabel:       i18n.TG(l.ctx, i18n.CodeAgent, i18n.GroupFront, "audit.status."+event.Status),
			Ip:                event.IP,
			ActionKey:         event.ActionKey,
			ChangeDescription: event.ChangeDescription,
			FailReason:        event.FailReason,
			DurationMs:        event.DurationMS,
		}
		if event.Target != nil {
			item.TargetType = event.Target.Type
			item.TargetId = event.Target.ID
		}
		if len(event.BeforeSnapshot) > 0 {
			item.BeforeSnapshot = string(event.BeforeSnapshot)
		}
		if len(event.AfterSnapshot) > 0 {
			item.AfterSnapshot = string(event.AfterSnapshot)
		}
		list = append(list, item)
	}

	return &types.ListAuditOpLogsResp{
		List:     list,
		Page:     int32(page.Page),
		PageSize: int32(page.PageSize),
		HasMore:  page.HasMore,
	}, nil
}
