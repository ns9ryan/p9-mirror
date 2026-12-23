// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package notice

import (
	"context"
	"time"

	"golang.org/x/sync/errgroup"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/platform-message/api/internal/svc"
	"oa.98ent.com/p9/platform-message/api/internal/types"
	noticetypes "oa.98ent.com/p9/platform-message/pkg/notice"
	"oa.98ent.com/p9/platform-message/rpc/pb/message"
	"oa.98ent.com/p9/platform-operator/rpc/pb/platformoperatorrpc/operatorpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type CreateNoticeLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 手动创建总站到分站的官方通知，须总站访问令牌和接口权限
func NewCreateNoticeLogic(ctx context.Context, svcCtx *svc.ServiceContext) *CreateNoticeLogic {
	return &CreateNoticeLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *CreateNoticeLogic) CreateNotice(req *types.CreateNoticeRequest) (resp *types.CreateNoticeResponse, err error) {
	ctx, cancel := context.WithTimeout(l.ctx, 30*time.Second) // 整次创建预算，包含认证、接收人核对及保存。
	defer cancel()
	l.ctx = ctx
	// 先调用总站 Core 验证访问令牌和创建权限，不信任 HTTP 传入的身份字段。
	if err = l.authenticate(); err != nil {
		return nil, err
	}
	in := createRPCRequest(req) // 只转换HTTP请求字段，创建人通过已验证的上下文传给RPC。
	// 调用platform-message RPC的CheckCreate查询幂等结果，重试时不重新展开接收范围。
	check, err := l.svcCtx.NoticeRpc.CheckCreate(l.ctx, in)
	if err != nil {
		return nil, err
	}
	result := check.GetResult()
	if !check.GetFound() {
		// 首次创建才检查未来计划时间及有效期；这里只校验参数，不创建定时任务。
		if err = noticetypes.ValidateCreateTime(&noticetypes.CreateRequest{
			ScheduledAt: req.ScheduledAt, // 计划时间。
			ExpiresAt:   req.ExpiresAt,   // 有效期。
		}, time.Now()); err != nil {
			return nil, status.Error(codes.InvalidArgument, err.Error())
		}
		// 调用platform-operator RPC核实接收分站，取得真实ID和编码后交消息RPC保存。
		in.Targets, err = l.resolveTargets(req.Receivers)
		if err != nil {
			return nil, err
		}
		// 调用platform-message RPC的Create保存；事务在该RPC内部开启和提交，API本层不写库。
		result, err = l.svcCtx.NoticeRpc.Create(l.ctx, in)
		if err != nil {
			return nil, err
		}
	}
	if result == nil {
		return nil, status.Error(codes.Internal, "通知服务未返回创建结果")
	}
	return &types.CreateNoticeResponse{
		MessageID:     result.MessageId,     // 已保存的通知 ID。
		ReceiverCount: result.ReceiverCount, // 接收分站数。
		IsDuplicate:   result.IsDuplicate,   // 是否幂等返回。
	}, nil
}

// authenticate 复用创建和列表共用的Core校验，仍只检查创建接口权限。
func (l *CreateNoticeLogic) authenticate() error {
	ctx, err := noticeContext(l.ctx, l.svcCtx, "/admin/notice/create")
	if err == nil {
		l.ctx = ctx // 将已经Core核实的身份传给后续消息RPC。
	}
	return err
}

// createRPCRequest 仅转换请求字段，创建人由认证上下文向 RPC 传递。
func createRPCRequest(req *types.CreateNoticeRequest) *message.CreateNoticeRequest {
	in := &message.CreateNoticeRequest{
		RequestNo:   req.RequestNo,             // 幂等请求编号。
		Type:        req.Type,                  // 官方通知类型。
		IsAll:       req.Receivers.IsAll,       // 全部选项。
		OperatorIds: req.Receivers.OperatorIDs, // 指定分站 ID。
		ScheduledAt: req.ScheduledAt,           // 计划发送时间。
		ExpiresAt:   req.ExpiresAt,             // 有效期。
	}
	for _, text := range req.Titles {
		in.Titles = append(in.Titles, &message.NoticeText{
			LanguageCode: text.LanguageCode, // 标题语言。
			Text:         text.Text,         // 标题原文。
		})
	}
	for _, text := range req.Contents {
		in.Contents = append(in.Contents, &message.NoticeText{
			LanguageCode: text.LanguageCode, // 正文语言。
			Text:         text.Text,         // 正文原文。
		})
	}
	return in
}

// resolveTargets 指定分站最多8个并发查询，全部发送仍读取原分页列表；失败不保存部分范围。
func (l *CreateNoticeLogic) resolveTargets(scope types.NoticeReceivers) ([]*message.NoticeTarget, error) {
	if scope.IsAll {
		// 全部发送复用分页收集方法，接收范围以本次查询结果为快照。
		return l.allTargets()
	}
	targets := make([]*message.NoticeTarget, len(scope.OperatorIDs))
	group, ctx := errgroup.WithContext(l.ctx)
	group.SetLimit(8) // 限制在途RPC，避免一万个接收分站同时请求。
	for index, id := range scope.OperatorIDs {
		if ctx.Err() != nil {
			break
		}
		group.Go(func() error {
			callCtx, cancel := context.WithTimeout(ctx, 3*time.Second) // 每个分站最多等3秒，不自动重试。
			defer cancel()
			// 直接查询分站资料RPC，返回真实ID及编码，不读取其他服务数据库。
			result, err := l.svcCtx.OperatorRpc.Get(callCtx, &operatorpb.GetOperatorRequest{
				Id: id, // 原指定分站ID。
			})
			if err != nil {
				return err
			}
			operator := result.GetOperator()
			if operator.GetId() != id || operator.GetCode() == "" {
				return status.Error(codes.NotFound, "接收分站不存在或编码无效")
			}
			targets[index] = &message.NoticeTarget{
				OperatorId:   operator.Id,   // 分站资料核实的ID。
				OperatorCode: operator.Code, // 分站资料核实的编码，保留原接收顺序。
			}
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}
	if err := l.ctx.Err(); err != nil {
		return nil, status.FromContextError(err).Err() // 取消后不能将未核对完整的范围交给保存RPC。
	}
	return targets, nil
}

// allTargets 保存本次查询到的全部分站；发现分页总数变化或重复时拒绝创建，避免明显漏发。
// 分站服务目前只有偏移分页，无法提供跨页一致性快照。
func (l *CreateNoticeLogic) allTargets() ([]*message.NoticeTarget, error) {
	targets := make([]*message.NoticeTarget, 0)
	seen := make(map[int64]bool)
	total := int64(-1)
	for page := int64(1); ; page++ {
		// 调用platform-operator的List，每页最多100条；查询过程不修改分站资料。
		result, err := l.svcCtx.OperatorRpc.List(l.ctx, &operatorpb.ListOperatorsRequest{
			Page:     page, // 页码从 1 开始。
			PageSize: 100,  // 分站服务允许的最大每页数量。
		})
		if err != nil {
			return nil, err
		}
		if total == -1 {
			total = result.GetTotal()
		}
		if total <= 0 || total > noticetypes.MaxReceivers {
			return nil, status.Error(codes.InvalidArgument, "实际接收分站数量须为 1～10000")
		}
		// 偏移分页无法锁定跨页快照，发现总数变化或提前空页时拒绝本次创建，避免明显漏发。
		if result.GetTotal() != total || len(result.GetList()) == 0 {
			return nil, status.Error(codes.Aborted, "分站列表发生变化，请重试")
		}
		for _, operator := range result.List {
			if operator.GetId() <= 0 || operator.GetCode() == "" || seen[operator.GetId()] {
				return nil, status.Error(codes.Aborted, "分站列表无效或发生变化，请重试")
			}
			seen[operator.Id] = true
			targets = append(targets, &message.NoticeTarget{
				OperatorId:   operator.Id,   // 当前列表的分站 ID。
				OperatorCode: operator.Code, // 当前列表的分站编码。
			})
		}
		if int64(len(targets)) == total {
			return targets, nil
		}
		if int64(len(targets)) > total {
			return nil, status.Error(codes.Aborted, "分站列表发生变化，请重试")
		}
	}
}
