package catalog

import (
	"context"
	"time"

	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/core/rpc/coreclient"
)

// Config 控制权限目录登记；非正值使用默认次数和间隔，不支持无限重试。
type Config struct {
	MaxAttempts   int   `json:",optional"` // 首次登记和重试的总次数，默认5次。
	RetryInterval int64 `json:",optional"` // 两次失败之间的等待毫秒数，默认5000。
}

// Register 后台向总站Core登记包网服务、通知菜单及创建和列表接口，沿用Core的超级角色授权。
// 菜单按同名创建或更新，普通角色仍需单独授权，不改变HTTP监听及失败重试流程。
// 每次最多3秒，默认共5次、失败间隔5秒；次数及间隔可配置，成功、取消或耗尽后停止，不阻塞HTTP。
func Register(ctx context.Context, client coreclient.Core, conf Config) {
	if client == nil {
		logx.WithContext(ctx).Error("总站Core客户端未创建，跳过通知接口目录登记")
		return
	}
	if conf.MaxAttempts <= 0 {
		conf.MaxAttempts = 5
	}
	if conf.RetryInterval <= 0 {
		conf.RetryInterval = 5000
	}
	req := registerRequest() // 构造菜单、创建和列表接口及翻译，此时尚未调用Core或写库。
	for attempt := 1; attempt <= conf.MaxAttempts && ctx.Err() == nil; attempt++ {
		callCtx, cancel := context.WithTimeout(ctx, 3*time.Second) // 仅限制本次登记等待时间，不阻塞HTTP监听。
		_, err := client.RegisterCatalog(callCtx, req)             // 写总站Core权限目录，不执行Token或接口权限校验。
		cancel()
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			logx.WithContext(ctx).Info("总站通知菜单和接口目录登记成功")
			return
		}
		logx.WithContext(ctx).Errorw("总站通知接口目录登记失败，HTTP继续监听，接口仍须授权",
			logx.Field("attempt", attempt), logx.Field("max_attempts", conf.MaxAttempts), logx.Field("error", err))
		if attempt == conf.MaxAttempts {
			logx.WithContext(ctx).Errorw("通知接口目录登记已达配置上限，停止重试；修复Core后重启API重新登记",
				logx.Field("max_attempts", conf.MaxAttempts))
			return
		}
		// 等待配置的毫秒间隔后再尝试；成功或次数耗尽后不再创建下一轮等待。
		timer := time.NewTimer(time.Duration(conf.RetryInterval) * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
