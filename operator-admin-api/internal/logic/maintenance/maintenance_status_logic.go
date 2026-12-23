package maintenance

import (
	"context"
	"regexp"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/operator-admin-api/internal/svc"
	"oa.98ent.com/p9/operator-admin-api/internal/types"
	maintenance "oa.98ent.com/p9/operator-base/rpc/pb/operatorbaserpc/operatorpb"
)

var maintenanceOperatorPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

type MaintenanceStatusLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// NewMaintenanceStatusLogic 构造登录页公开状态查询，不读取Token或用户资料。
func NewMaintenanceStatusLogic(ctx context.Context, svcCtx *svc.ServiceContext) *MaintenanceStatusLogic {
	return &MaintenanceStatusLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

// MaintenanceStatus API直接调用本站base读取当前后台维护状态，不写库、不查询会员通知。
func (l *MaintenanceStatusLogic) MaintenanceStatus(req *types.MaintenanceStatusRequest) (*types.MaintenanceStatusResponse, error) {
	if req == nil || !maintenanceOperatorPattern.MatchString(req.OperatorCode) {
		return nil, status.Error(codes.InvalidArgument, "分站编码无效")
	}
	if l.svcCtx.OperatorBaseRpc == nil {
		return nil, status.Error(codes.Unavailable, "维护查询RPC未配置")
	}
	ctx, cancel := context.WithTimeout(l.ctx, 3*time.Second) // 公开查询最多3秒，失败不能假报正常开放。
	defer cancel()
	// 直接查询本站base已保存状态，API不自行判断或执行计划。
	result, err := l.svcCtx.OperatorBaseRpc.MaintenanceStatus(ctx, &maintenance.MaintenanceStatusReq{
		OperatorCode: req.OperatorCode, // 登录页根据域名取得的分站编码。
	})
	if err != nil {
		return nil, err
	}
	return &types.MaintenanceStatusResponse{
		HasPlan:         result.GetHasPlan(),                       // 有预约或正在维护，开放后为false。
		NotifyBefore:    result.GetNotifyBefore(),                  // 读取base当前有效计划的提醒开关，不在API计算或补发提醒。
		AutoOpen:        result.GetAutoOpen(),                      // 分站当前有效计划的结束方式。
		Messages:        maintenanceMessages(result.GetMessages()), // 旧记录没有文案时返回空数组。
		Maintaining:     result.GetMaintaining(),                   // 维护开关是否生效，自动模式到期即解除。
		StartsAt:        result.GetStartsAt(),                      // 计划开始Unix毫秒。
		EndsAt:          result.GetEndsAt(),                        // 预计结束Unix毫秒，自动模式到期开放。
		Revision:        result.GetRevision(),                      // base当前维护版本。
		LogoutCompleted: result.GetLogoutCompleted(),               // 本版开始踢线已提交，不代表浏览器已退出。
	}, nil
}
