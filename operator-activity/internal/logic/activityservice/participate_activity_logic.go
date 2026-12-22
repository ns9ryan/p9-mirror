package activityservicelogic

import (
	"context"
	"strings"
	"time"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-activity/ent"
	"oa.98ent.com/p9/operator-activity/internal/svc"
	"oa.98ent.com/p9/operator-activity/modules/activity/perr"
	"oa.98ent.com/p9/operator-activity/modules/activity/repository"
	"oa.98ent.com/p9/operator-activity/modules/activity/types"
	"oa.98ent.com/p9/operator-activity/pb/operatoractivityrpc/activitypb"
	"oa.98ent.com/p9/operator-activity/pkg/i18n"

	"github.com/zeromicro/go-zero/core/logx"
)

type ParticipateActivityLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewParticipateActivityLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ParticipateActivityLogic {
	return &ParticipateActivityLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// ParticipateActivity 会员手动参与活动：写入 activity_application（ApplyManual）
func (l *ParticipateActivityLogic) ParticipateActivity(in *activitypb.ParticipateActivityReq) (*activitypb.ParticipateActivityResp, error) {
	claims, ok := ctxdata.OperatorClaimsFromCtx(l.ctx)
	if !ok {
		return nil, xerr.RpcErr(xerr.Unauthorized(i18n.Unauthorized))
	}

	activityID := in.GetActivityId()
	memberCode := strings.TrimSpace(in.GetMemberCode())
	if activityID <= 0 || memberCode == "" {
		return nil, xerr.RpcErr(xerr.BadRequest(i18n.InvalidParam))
	}

	ctx := ctxdata.WithClaims(l.ctx, claims)
	repo := repository.New(l.svcCtx.DB, nil, nil, nil, nil)

	activity, err := repo.GetActivity(ctx, activityID)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, xerr.RpcErr(xerr.EntNotFound(i18n.NotFound, err))
		}
		return nil, xerr.RpcErr(err)
	}
	if activity.ApplyMode != types.ApplyManual {
		return nil, xerr.RpcErr(xerr.BadRequest(i18n.NotManualApplyActivity))
	}

	applyIP := strings.TrimSpace(in.GetParticipateIp())
	if applyIP == "" {
		applyIP = strings.TrimSpace(ctxdata.ClientIPFromCtx(ctx))
	}
	applyFp := strings.TrimSpace(in.GetDeviceFingerprint())
	if applyFp == "" {
		applyFp = strings.TrimSpace(ctxdata.UdidFromCtx(ctx))
	}

	applyAt := time.Now()
	if sec := in.GetParticipateTime(); sec > 0 {
		applyAt = time.Unix(sec, 0)
	}

	exists, err := repo.HasApplication(ctx, activityID, memberCode)
	if err != nil {
		return nil, xerr.RpcErr(err)
	}
	if exists {
		return nil, xerr.RpcErr(xerr.BadRequest(i18n.AlreadyParticipated))
	}

	// 检测参与活动限制
	for _, lim := range activity.ApplyLimit {
		switch lim {
		case types.ApplyLimitTypeIP: // 同IP限参与一次
			if applyIP == "" {
				return nil, xerr.RpcErr(xerr.BadRequest(i18n.InvalidParamMissIP))
			}
			n, err := repo.CountApplicationsByIP(l.ctx, activity.ID, applyIP, memberCode)
			if err != nil {
				return nil, xerr.RpcErr(err)
			}
			if n > 0 {
				return nil, xerr.RpcErr(xerr.BadRequest(i18n.ApplyLimitIPExceeded))
			}
		case types.ApplyLimitTypeUdid: // 同设备限参与一次
			if applyFp == "" {
				return nil, xerr.RpcErr(xerr.BadRequest(i18n.InvalidParamMissUdid))
			}
			n, err := repo.CountApplicationsByFP(l.ctx, activity.ID, applyFp, memberCode)
			if err != nil {
				return nil, xerr.RpcErr(err)
			}
			if n > 0 {
				return nil, xerr.RpcErr(xerr.BadRequest(i18n.ApplyLimitUdidExceeded))
			}
		default:
			logx.Errorf("[ParticipateActivity] 未知参与活动限制类型: %v", lim)
			continue
		}
	}

	// 写入活动申请记录
	if err := repo.CreateManualApplication(ctx, activityID, memberCode, applyAt, applyIP, applyFp); err != nil {
		if perr.IsDuplicate(err) {
			return nil, xerr.RpcErr(xerr.BadRequest(i18n.AlreadyParticipated))
		}
		return nil, xerr.RpcErr(err)
	}

	return &activitypb.ParticipateActivityResp{
		ActivityId: activityID,
		MemberCode: memberCode,
		ApplyAtSec: applyAt.Unix(),
	}, nil
}
