// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package i18n

import (
	"context"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/member-h5-api/internal/svc"
	"oa.98ent.com/p9/member-h5-api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetEnabledLangsLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGetEnabledLangsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetEnabledLangsLogic {
	return &GetEnabledLangsLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GetEnabledLangsLogic) GetEnabledLangs() (resp *types.I18NLangListResp, err error) {
	l.Infof("GetEnabledLangs called")
	operatorCode := ctxdata.OperatorCodeFromCtx(l.ctx)
	l.Infof("DEBUG: operatorCode from context: '%s'", operatorCode)

	// TODO: 临时写死数据用于调试，后续改为调用 Core RPC
	langList := []types.I18NLangInfoResp{
		{
			Id:       90,
			Lang:     "ms-MY",
			Name:     "马来语",
			SortNo:   1,
			Disabled: 0,
		},
		{
			Id:       91,
			Lang:     "zh-CN",
			Name:     "简体中文",
			SortNo:   2,
			Disabled: 0,
		},
		{
			Id:       92,
			Lang:     "zh-HK",
			Name:     "繁體中文",
			SortNo:   3,
			Disabled: 0,
		},
		{
			Id:       93,
			Lang:     "en-US",
			Name:     "English",
			SortNo:   4,
			Disabled: 0,
		},
	}

	return &types.I18NLangListResp{
		List:  langList,
		Total: int64(len(langList)),
	}, nil
}
