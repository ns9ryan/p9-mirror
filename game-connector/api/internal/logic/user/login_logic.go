package user

import (
	"context"
	"encoding/json"

	"oa.98ent.com/p9/game-connector/api/internal/middleware"
	"oa.98ent.com/p9/game-connector/api/internal/svc"
	"oa.98ent.com/p9/game-connector/api/internal/types"
	"oa.98ent.com/p9/game-connector/pkg/core/launch"

	"github.com/zeromicro/go-zero/core/logx"
)

type LoginLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// Enter a game: validate the player, then ask the vendor for a launch URL
func NewLoginLogic(ctx context.Context, svcCtx *svc.ServiceContext) *LoginLogic {
	return &LoginLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

// Login never returns an error: every outcome, failures included, is the legacy
// {code,msg,info} envelope sent with HTTP 200.
func (l *LoginLogic) Login(req *types.LoginReq) (*types.LoginResp, error) {
	var lreq launch.Request
	if err := convert(req, &lreq); err != nil {
		l.Errorf("[login] convert request: %v", err)
		return &types.LoginResp{Code: launch.CodeBodyBind, Msg: "请求参数格式错误: " + err.Error()}, nil
	}
	r := l.svcCtx.Launch.Login(l.ctx, lreq, middleware.IPFrom(l.ctx))
	return &types.LoginResp{Code: r.Code, Msg: r.Msg, Info: r.Info}, nil
}

// convert copies between the generated API type and the core type. Both share JSON tags;
// TestRequestFieldsMatch fails if they ever drift apart.
func convert(from, to any) error {
	b, err := json.Marshal(from)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, to)
}
