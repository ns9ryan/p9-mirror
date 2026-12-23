package catalog

import (
	"context"
	"net/http"
	"time"

	"oa.98ent.com/p9/core/rpc/coreclient"
)

const operatorCatalogRegistrationTimeout = 10 * time.Second

// RegisterOperatorUpload 向分站登记上传和图片引用校验权限，保持原总站目录注册逻辑不变。
func RegisterOperatorUpload(cli coreclient.Core) error {
	ctx, cancel := context.WithTimeout(context.Background(), operatorCatalogRegistrationTimeout) // 本批登记最多等待10秒。
	defer cancel()
	// 复用原启动登记RPC；增加GET目录项，不授予角色权限，失败仍交由原启动入口退出。
	_, err := cli.RegisterCatalog(ctx, &coreclient.RegisterCatalogReq{
		Apis: []*coreclient.CreateApiReq{ // 分站只登记实际开放的两个入口。
			api("api.group.oss", "api.ossFileUpload", http.MethodPost, "/file/upload"),
			api("api.group.oss", "api.ossUrlDetail", http.MethodGet, "/url/detail"),
		},
	})
	return err
}
