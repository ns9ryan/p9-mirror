package nicknameservicelogic

import (
	"context"
	"strings"

	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/platform-base/pkg/i18nkey"
	"oa.98ent.com/p9/platform-base/pkg/rpc/grpcerror"
	"oa.98ent.com/p9/platform-base/rpc/internal/enterror"
	"oa.98ent.com/p9/platform-base/rpc/internal/svc"
	"oa.98ent.com/p9/platform-base/rpc/pb/platformbaserpc/nicknamepb"
)

type CreateLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewCreateLogic(ctx context.Context, svcCtx *svc.ServiceContext) *CreateLogic {
	return &CreateLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *CreateLogic) Create(in *nicknamepb.CreateNicknameRequest) (_ *nicknamepb.CreateNicknameResponse, auditErr error) {
	var operation audit.Operation
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "nickname.create", &auditErr, func(error) audit.Operation {
		return operation
	})()

	if err := requirePlatform(l.ctx); err != nil {
		return nil, err
	}

	name := strings.TrimSpace(in.GetName())
	if !validName(name) {
		return nil, grpcerror.InvalidArgument(i18nkey.ValidationError)
	}
	row, err := l.svcCtx.DB.Nickname.Create().SetName(name).Save(l.ctx)
	if err != nil {
		return nil, enterror.Handle(l.Logger, err)
	}
	if l.svcCtx.LogCenterRpc != nil {
		operation = audit.Resource("nickname", row.ID)
		operation.After = map[string]any{"name": row.Name}
	}
	l.svcCtx.Nicknames.Invalidate(l.ctx)
	return &nicknamepb.CreateNicknameResponse{Nickname: info(row)}, nil
}
