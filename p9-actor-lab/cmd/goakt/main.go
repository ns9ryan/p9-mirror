package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/tochemey/goakt/v4/actor"
)

// incrementMessage 增加计数的异步消息
type incrementMessage struct{}

// getCountRequest 查询当前计数的请求
type getCountRequest struct{}

// getCountResponse 当前计数响应
type getCountResponse struct {
	count int64
}

// counter 演示 Actor, 独占维护计数状态
type counter struct {
	count int64 // 当前计数
}

// PreStart 初始化 Actor
func (c *counter) PreStart(_ *actor.Context) error {
	return nil
}

// Receive 处理 Actor 消息
func (c *counter) Receive(ctx *actor.ReceiveContext) {
	switch ctx.Message().(type) {
	case *incrementMessage:
		c.count++

	case *getCountRequest:
		ctx.Response(&getCountResponse{count: c.count})
	}
}

// PostStop 清理 Actor
func (c *counter) PostStop(_ *actor.Context) error {
	return nil
}

func run() error {
	ctx := context.Background()

	// 创建 ActorSystem
	system, err := actor.NewActorSystem("p9-actor-lab")
	if err != nil {
		return fmt.Errorf("create GoAkt actor system: %w", err)
	}

	// 启动 ActorSystem
	if err := system.Start(ctx); err != nil {
		return fmt.Errorf("start GoAkt actor system: %w", err)
	}

	// 确保程序退出时关闭 ActorSystem
	defer func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		if err := system.Stop(stopCtx); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "stop GoAkt actor system: %v\n", err)
		}
	}()

	// 创建 Counter Actor
	pid, err := system.Spawn(ctx, "counter", &counter{}, actor.WithLongLived())
	if err != nil {
		return fmt.Errorf("spawn Counter Actor: %w", err)
	}

	// 连续发送异步消息
	for range 3 {
		if err := actor.Tell(ctx, pid, &incrementMessage{}); err != nil {
			return fmt.Errorf("send increment message: %w", err)
		}
	}

	// 同步查询, 确认前面的消息已经处理
	result, err := actor.Ask(ctx, pid, &getCountRequest{}, 5*time.Second)
	if err != nil {
		return fmt.Errorf("get counter: %w", err)
	}

	response, ok := result.(*getCountResponse)
	if !ok {
		return fmt.Errorf("unexpected counter response: %T", result)
	}

	fmt.Printf("processed messages: %d\n", response.count)

	return nil
}

func main() {
	if err := run(); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
