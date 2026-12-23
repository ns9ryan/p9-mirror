// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package manage

import (
	"context"
	"net/http"
	"time"

	"oa.98ent.com/p9/agent-admin-api/internal/svc"
	"oa.98ent.com/p9/agent-admin-api/internal/types"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberpb"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/zrpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type SendMemberContactBindingCodeLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// 发送会员联系方式绑定验证码
func NewSendMemberContactBindingCodeLogic(ctx context.Context, svcCtx *svc.ServiceContext) *SendMemberContactBindingCodeLogic {
	return &SendMemberContactBindingCodeLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *SendMemberContactBindingCodeLogic) SendMemberContactBindingCode(req *types.SendMemberContactBindingCodeReq) (resp *types.SendMemberContactBindingCodeResp, err error) {
	if req == nil {
		req = &types.SendMemberContactBindingCodeReq{}
	}
	pbResp, err := l.svcCtx.MemberRpc.SendMemberContactBindingCode(l.ctx, &memberpb.SendMemberContactBindingCodeRequest{
		MemberId: req.MemberId,
		Channel:  req.Channel,
		Target:   req.Target,
	}, zrpc.WithCallTimeout(40*time.Second))
	if err != nil {
		rpcStatus := status.Convert(err)
		if rpcStatus.Code() == codes.AlreadyExists && rpcStatus.Message() == "member.contactBindingCodeTooFrequent" {
			return nil, xerr.Err(http.StatusTooManyRequests, rpcStatus.Message())
		}
		return nil, err
	}
	return &types.SendMemberContactBindingCodeResp{
		RecordId:  pbResp.GetRecordId(),
		ExpiresAt: pbResp.GetExpiresAt(),
	}, nil
}
