package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/operator-game-order/service/game_order/consumer/internal/config"
	"oa.98ent.com/p9/operator-game-order/service/game_order/consumer/internal/svc"
)

var configFile = flag.String("f", "etc/game_order_consumer.yaml", "the config file")

func main() {
	flag.Parse()

	var c config.Config
	conf.MustLoad(*configFile, &c)

	if err := run(c); err != nil {
		log.Fatal(err)
	}
}

// run 启动游戏订单 Consumer 并管理服务资源
func run(c config.Config) (err error) {
	// Consumer 独立初始化服务配置和日志
	if err := c.SetUp(); err != nil {
		return fmt.Errorf("set up game order consumer: %w", err)
	}

	// 最后关闭日志
	defer func() {
		err = errors.Join(err, logx.Close())
	}()

	// 监听进程关闭信号
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// 初始化服务上下文
	svcCtx, err := svc.NewServiceContext(ctx, c)
	if err != nil {
		return err
	}

	// 释放服务资源
	defer func() {
		err = errors.Join(err, svcCtx.Close())
	}()

	// 已恢复固定分区订阅, 暂未接入消息处理循环
	k := c.KafkaConf
	logx.Infof("game order consumer partitions assigned, topic=%s, partitions=%d, polling disabled", k.Topic, k.ExpectedPartitions)

	// 等待进程关闭信号
	<-ctx.Done()

	logx.Info("stopping game order consumer")

	return nil
}
