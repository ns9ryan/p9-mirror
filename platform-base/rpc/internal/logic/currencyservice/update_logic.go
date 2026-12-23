package currencyservicelogic

import (
	"context"
	"strings"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/platform-base/pkg/i18nkey"
	"oa.98ent.com/p9/platform-base/pkg/rpc/grpcerror"
	"oa.98ent.com/p9/platform-base/rpc/internal/enterror"
	"oa.98ent.com/p9/platform-base/rpc/internal/svc"
	"oa.98ent.com/p9/platform-base/rpc/pb/platformbaserpc/currencypb"

	"github.com/zeromicro/go-zero/core/logx"
)

type UpdateLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewUpdateLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateLogic {
	return &UpdateLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// Update 修改货币
func (l *UpdateLogic) Update(in *currencypb.UpdateCurrencyRequest) (_ *currencypb.UpdateCurrencyResponse, auditErr error) {
	operation := audit.Resource("currency", in.GetId())
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "currency.update", &auditErr, func(error) audit.Operation {
		return operation
	})()

	// 货币ID必须大于0
	if in.GetId() <= 0 {
		return nil, grpcerror.InvalidArgument(i18nkey.ValidationError)
	}

	// 至少需要修改一个字段
	if in.Symbol == nil && in.Status == nil {
		return nil, grpcerror.InvalidArgument(i18nkey.ValidationError)
	}

	var symbol *string

	// 传入货币符号时进行校验和整理
	if in.Symbol != nil {
		value := strings.TrimSpace(*in.Symbol)
		if value == "" {
			return nil, grpcerror.InvalidArgument(i18nkey.ValidationError)
		}

		symbol = &value
	}

	// 修改货币
	update := l.svcCtx.DB.Currency.
		UpdateOneID(in.Id).
		SetNillableStatus(in.Status) // 状态: 1启用, 2停用

	// 传入货币符号时进行修改
	if symbol != nil {
		update.SetSymbol(*symbol) // 货币符号
	}

	saved, err := update.Save(l.ctx)
	if err != nil {
		// 转换Ent错误为gRPC错误
		return nil, enterror.Handle(l.Logger, err)
	}

	if l.svcCtx.LogCenterRpc != nil {
		after := map[string]any{"code": saved.Code}
		if in.Status != nil {
			after["status"] = saved.Status
		}
		if symbol != nil {
			after["symbol"] = saved.Symbol
		}
		operation.After = after
	}

	l.svcCtx.BaseData.Currency.Invalidate(l.ctx)

	// 返回修改结果
	return &currencypb.UpdateCurrencyResponse{}, nil
}
