package member

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/member-h5-api/internal/svc"
	"oa.98ent.com/p9/member-h5-api/internal/types"
	"oa.98ent.com/p9/member-h5-api/internal/utils"
	"oa.98ent.com/p9/operator-base/rpc/pb/operatorbaserpc/operatorpb"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberpb"
	"oa.98ent.com/p9/operator-wallet/service/member_wallet/rpc/pb/memberwalletrpc/managepb"
)

// RegisterMemberLogic 处理 H5 会员注册请求。
type RegisterMemberLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewRegisterMemberLogic 构造当前请求的会员注册逻辑。
func NewRegisterMemberLogic(ctx context.Context, svcCtx *svc.ServiceContext) *RegisterMemberLogic {
	return &RegisterMemberLogic{ctx: ctx, svcCtx: svcCtx, Logger: logx.WithContext(ctx)}
}

// RegisterMember 校验 HTTP 请求参数，提交注册队列并返回会员编号。
func (l *RegisterMemberLogic) RegisterMember(req *types.RegisterMemberRequest) (*types.RegisterMemberResponse, error) {
	l.Infof(" 🟢 步骤1：注册会员请求")
	if req == nil {
		return nil, status.Error(
			codes.InvalidArgument,
			"invalid request",
		)
	}
	l.Infof("req=%s", utils.JSON(req))

	// 用户名、邮箱、手机必须填其中一个
	if req.Username == "" && req.Email == "" && req.PhoneNo == "" {
		return nil, status.Error(
			codes.InvalidArgument,
			"account must be provided",
		)
	}
	operatorCode := ctxdata.OperatorCodeFromCtx(l.ctx)
	if operatorCode == "" {
		l.Errorf("missing operator code")
		return nil, status.Error(
			codes.InvalidArgument,
			"missing operator code",
		)
	}
	// 1. 分站状态验证：检查分站是否启用（第 4 步）
	regConfig, err := GetSiteRegisterConfig(l.svcCtx, operatorCode)
	if err != nil {
		return nil, err
	}

	// 分站状态: 1=正常, 2=暂停, 3=关闭
	if regConfig.OperatorStatus != 1 {
		l.Errorf("分站状态异常: %d", regConfig.OperatorStatus)
		return nil, status.Error(
			codes.Unavailable,
			fmt.Sprintf("registration service unavailable: site status is %d", regConfig.OperatorStatus),
		)
	}

	// 2. 注册限流 + 并发控制。
	gate := l.svcCtx.MemberRegistrationGate

	if err := gate.Enter(l.ctx); err != nil {
		return nil, err
	}
	defer gate.Release()

	// 3. 同步调用 CRM。
	// RPC 超时时间独立于并发许可等待时间。
	crmCtx, cancel := context.WithTimeout(
		l.ctx,
		5*time.Second,
	)
	defer cancel()

	l.Infof("🟢 步骤2：注册域名校验, pageUrl=%s, H5DomainName=%s", req.PageUrl, regConfig.H5DomainName)
	var registerDomain string
	// 根据pageUrl和regConfig.H5DomainName判断域名是否为合法域名
	if req.PageUrl != "" {
		parsedUrl, err := url.Parse(req.PageUrl)
		var pageUrlHost string
		if err == nil {
			// 从解析的 URL 获取 hostname
			pageUrlHost = parsedUrl.Hostname()
		} else {
			// 如果 URL 解析失败，尝试用 SplitHostPort 获取主机
			hostWithPort, _, err := net.SplitHostPort(req.PageUrl)
			if err != nil {
				// 如果仍然失败，则直接使用整个字符串并移除协议前缀
				pageUrlHost = req.PageUrl
				if strings.HasPrefix(pageUrlHost, "http://") {
					pageUrlHost = strings.TrimPrefix(pageUrlHost, "http://")
				} else if strings.HasPrefix(pageUrlHost, "https://") {
					pageUrlHost = strings.TrimPrefix(pageUrlHost, "https://")
				}
				// 去掉可能存在的路径部分
				if idx := strings.Index(pageUrlHost, "/"); idx != -1 {
					pageUrlHost = pageUrlHost[:idx]
				}
			} else {
				pageUrlHost = hostWithPort
			}
		}
		// if pageUrlHost != regConfig.H5DomainName {
		// 	l.Errorf("注册域名校验失败, pageUrlHost=%s, H5DomainName=%s", pageUrlHost, regConfig.H5DomainName)
		// 	return nil, status.Error(
		// 		codes.InvalidArgument,
		// 		"invalid page URL domain",
		// 	)
		// }
		registerDomain = pageUrlHost
	}

	l.Infof("🟢 步骤3：调用注册 RPC, operator_code=%s", operatorCode)
	resp, err := l.svcCtx.OperatorMemberRpc.Register(
		crmCtx,
		&memberpb.RegisterMemberRequest{
			Username:              &req.Username,
			Password:              req.Password,
			Email:                 &req.Email,
			PhoneCc:               &req.PhoneCc,
			PhoneNo:               &req.PhoneNo,
			IpMemberRegisterLimit: int32(regConfig.IpMemberRegisterLimit),
			RegisterCaptchaMode:   int32(regConfig.RegisterCaptchaMode),
			CaptchaId:             &req.CaptchaID,
			CaptchaValue:          &req.CaptchaValue,
			AgentMemberLimit:      int32(regConfig.AgentMemberLimit),
			PromoCode:             &req.PromoCode,
			RegisterChannel:       &req.Channel,
			RegisterDomain:        &registerDomain,
		},
	)
	if err != nil {
		l.Errorf("注册 RPC 调用失败: %v", err)
		return nil, err
	}
	l.Infof("🟢 步骤4：注册 RPC 调用成功, operator_code=%s", operatorCode)
	walletCtx := ctxdata.WithOperatorCode(crmCtx, operatorCode)
	// CRM创建成功后初始化会员钱包 后续做成分布式事务
	_, err = l.svcCtx.OperatorWalletRpc.CreateWallet(walletCtx, &managepb.CreateWalletRequest{
		MemberId:       resp.GetId(),                     // CRM会员ID
		MemberGlobalId: resp.GetMemberGlobalId(),         // CRM会员全局标识
		CurrencyCode:   regConfig.SettlementCurrencyCode, // 当前厅结算币种
	})
	if err != nil {
		l.Errorf("初始化会员钱包失败: %v", err)
		return nil, err
	}
	l.Infof("🟢 步骤5：初始化会员钱包成功, member_id=%s", resp.GetId())
	// TODO 推广活动重定向域名, 目前活动还未实现
	redirectUrl := fmt.Sprintf("https://%s", regConfig.H5DomainName)
	l.Infof("🟢 步骤6：生成重定向 URL, redirectUrl=%s", redirectUrl)
	return &types.RegisterMemberResponse{
		Code:        resp.GetCode(),
		Token:       resp.GetToken(),
		RedirectUrl: redirectUrl,
	}, nil
}

// 获取注册配置（包括分站状态、时区、H5域名等）
func GetSiteRegisterConfig(svcCtx *svc.ServiceContext, operatorCode string) (*operatorpb.GetRegisterConfigResponse, error) {
	logx.Infof("获取注册配置")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	result, err := svcCtx.OperatorBaseRpc.GetRegisterConfig(
		ctx,
		&operatorpb.GetRegisterConfigRequest{
			OperatorCode: operatorCode,
		},
	)
	if err != nil {
		logx.Errorf("获取注册配置失败: %v", err)
		return nil, status.Error(
			codes.Unavailable,
			fmt.Sprintf("failed to get register config: %v", err),
		)
	}
	return result, nil
}
