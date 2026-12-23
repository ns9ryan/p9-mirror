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

// Register 后台向本站Core登记通知接口，不校验Token、不更改普通角色的权限。
// 缺客户端时跳过；每次最多3秒，默认共5次、间隔5秒；次数及间隔可配置，耗尽后重启才重新尝试。
func Register(ctx context.Context, client coreclient.Core, conf Config) {
	if client == nil {
		logx.WithContext(ctx).Info("本站Core未配置，跳过通知接口目录登记")
		return
	}
	if conf.MaxAttempts <= 0 {
		conf.MaxAttempts = 5
	}
	if conf.RetryInterval <= 0 {
		conf.RetryInterval = 5000
	}
	req := registerRequest() // 构造本站通知接口及翻译目录，不读取用户Token。
	for attempt := 1; attempt <= conf.MaxAttempts && ctx.Err() == nil; attempt++ {
		callCtx, cancel := context.WithTimeout(ctx, 3*time.Second) // 单次登记最多等待3秒，退出时可提前取消。
		_, err := client.RegisterCatalog(callCtx, req)             // 复用Core目录登记及超级角色授权规则，会写Core库。
		cancel()
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			logx.WithContext(ctx).Info("通知接口目录登记成功")
			return
		}
		logx.WithContext(ctx).Errorw("通知接口目录登记失败，HTTP继续监听，接口仍须授权",
			logx.Field("attempt", attempt), logx.Field("max_attempts", conf.MaxAttempts), logx.Field("error", err))
		if attempt == conf.MaxAttempts {
			logx.WithContext(ctx).Errorw("通知接口目录登记已达配置上限，停止重试；修复Core后重启API重新登记",
				logx.Field("max_attempts", conf.MaxAttempts))
			return
		}
		// 达到上限前才等待下一轮，按YAML毫秒间隔重试；不是通知投递重试。
		timer := time.NewTimer(time.Duration(conf.RetryInterval) * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
