package maintenance

import (
	"context"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"golang.org/x/sync/errgroup"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/platform-operator/api/internal/svc"
	"oa.98ent.com/p9/platform-operator/api/internal/types"
	notice "oa.98ent.com/p9/platform-operator/pkg/maintenance"
	message "oa.98ent.com/p9/platform-operator/rpc/pb/platformoperatorrpc/maintenancepb"
	"oa.98ent.com/p9/platform-operator/rpc/pb/platformoperatorrpc/operatorpb"
)

type SaveMaintenanceLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// NewSaveMaintenanceLogic 构造当前管理员的维护操作，不执行RPC。
func NewSaveMaintenanceLogic(ctx context.Context, svcCtx *svc.ServiceContext) *SaveMaintenanceLogic {
	return &SaveMaintenanceLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

// SaveMaintenance 核对总站权限和目标分站后调用本服务RPC，后台维护默认踢管理员，不处理会员。
func (l *SaveMaintenanceLogic) SaveMaintenance(req *types.SaveMaintenanceRequest) (*types.SaveMaintenanceResponse, error) {
	ctx, cancel := context.WithTimeout(l.ctx, 30*time.Second) // 包含认证、资料核实及本服务保存，超时原编号重试。
	defer cancel()
	ctx, err := maintenanceContext(ctx, l.svcCtx, "/operator-maintenance/save") // 复用Core认证，检查总站登录及本接口权限。
	if err != nil {
		return nil, err
	}
	// 一次操作1～100个分站，请求编号用于识别网络重试。
	if req == nil || !notice.MaintenanceRequestPattern.MatchString(req.RequestNo) || len(req.Targets) == 0 ||
		len(req.Targets) > 100 {
		return nil, status.Error(codes.InvalidArgument, "请求编号或目标数量无效，最多100个")
	}
	if l.svcCtx.MaintenanceRpc == nil || l.svcCtx.OperatorRpc == nil {
		return nil, status.Error(codes.Unavailable, "维护或分站资料RPC未配置")
	}
	in := &message.MaintenanceSaveRequest{
		RequestNo:    req.RequestNo,    // 前端本次请求编号，重试保持不变。
		Action:       req.Action,       // apply设置、open开放、kick踢人。
		StartsAt:     req.StartsAt,     // 开始Unix毫秒，0由RPC展开为立即。
		EndsAt:       req.EndsAt,       // 计划结束Unix毫秒。
		NotifyBefore: req.NotifyBefore, // 是否提前120秒提醒管理员。
		AutoOpen:     req.AutoOpen,     // 到期是否自动开放，旧请求缺省手动。
	}
	for _, text := range req.Messages {
		in.Messages = append(in.Messages, &message.MaintenanceText{
			LanguageCode: text.LanguageCode, // 本次语言编码，RPC统一校验。
			Text:         text.Text,         // 本次填写的纯文案。
		})
	}
	ids, err := maintenanceTargetIDs(req.Targets)
	if err != nil {
		return nil, err
	}
	// 核实维护目标分站，直接调用资料RPC，最多8个并发；不写其他服务数据库。
	targets, err := l.resolveMaintenanceTargets(ctx, ids)
	if err != nil {
		return nil, err
	}
	for index, target := range targets {
		in.Targets = append(in.Targets, &message.MaintenanceTarget{
			OperatorId:       target.OperatorId,                   // 从资料RPC核实的分站ID。
			OperatorCode:     target.OperatorCode,                 // 从资料RPC核实的真实分站编码。
			ExpectedRevision: req.Targets[index].ExpectedRevision, // 页面原版本，防止覆盖已更新的计划。
		})
	}
	result, err := l.svcCtx.MaintenanceRpc.Save(ctx, in) // 计划、日志和下发指令由本站RPC同事务保存。
	if err != nil {
		return nil, err
	}
	return &types.SaveMaintenanceResponse{
		Results:     maintenanceResults(result.GetResults()), // 转换RPC首次保存结果。
		IsDuplicate: result.GetIsDuplicate(),                 // 是否直接返回了先前请求的结果。
	}, nil
}

// resolveMaintenanceTargets 沿用资料RPC核实目标ID和编码，最多8个并发，不直接读其他服务数据库。
func (l *SaveMaintenanceLogic) resolveMaintenanceTargets(ctx context.Context, ids []int64) ([]*message.MaintenanceTarget, error) {
	result := make([]*message.MaintenanceTarget, len(ids))
	group, ctx := errgroup.WithContext(ctx)
	group.SetLimit(8)
	for index, id := range ids {
		group.Go(func() error {
			callCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			info, err := l.svcCtx.OperatorRpc.Get(callCtx, &operatorpb.GetOperatorRequest{Id: id})
			if err != nil {
				return err
			}
			site := info.GetOperator()
			if site.GetId() != id || site.GetCode() == "" {
				return status.Error(codes.NotFound, "分站不存在")
			}
			result[index] = &message.MaintenanceTarget{
				OperatorId:   id,             // 原请求ID已由资料RPC核实。
				OperatorCode: site.GetCode(), // 真实分站编码，不接受前端自报。
			}
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}
	return result, nil
}

// maintenanceTargetIDs 保存前检查页面目标和原版本，不以用户提交的编码替代资料RPC核实。
func maintenanceTargetIDs(targets []types.MaintenanceTargetRequest) ([]int64, error) {
	ids := make([]int64, 0, len(targets))
	seen := make(map[int64]bool, len(targets))
	// 检查分站不能重复，页面看到的版本交给RPC做并发冲突检查。
	for _, target := range targets {
		if target.OperatorID <= 0 || target.ExpectedRevision < 0 || seen[target.OperatorID] {
			return nil, status.Error(codes.InvalidArgument, "分站ID或版本无效，不能重复")
		}
		seen[target.OperatorID] = true
		ids = append(ids, target.OperatorID)
	}
	return ids, nil
}
