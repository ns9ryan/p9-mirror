package main

import (
	"fmt"
	"os"
	"time"

	"github.com/anthdm/hollywood/actor"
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

// Receive 处理 Actor 消息
func (c *counter) Receive(ctx *actor.Context) {
	switch ctx.Message().(type) {
	case *incrementMessage:
		c.count++

	case *getCountRequest:
		ctx.Respond(&getCountResponse{count: c.count})
	}
}

// newCounter 创建 Counter Actor
func newCounter() actor.Receiver {
	return &counter{}
}

func run() error {
	// 创建 Hollywood Engine
	engine, err := actor.NewEngine(actor.NewEngineConfig())
	if err != nil {
		return fmt.Errorf("create Hollywood engine: %w", err)
	}

	// 创建 Counter Actor
	pid := engine.Spawn(newCounter, "counter")

	// 确保示例结束时优雅关闭 Actor
	defer func() {
		<-engine.Poison(pid).Done()
	}()

	// 连续发送异步消息
	for range 3 {
		engine.Send(pid, &incrementMessage{})
	}

	// 同步查询, 确认前面的消息已经处理
	response := engine.Request(pid, &getCountRequest{}, 5*time.Second)

	result, err := response.Result()
	if err != nil {
		return fmt.Errorf("get counter: %w", err)
	}

	count, ok := result.(*getCountResponse)
	if !ok {
		return fmt.Errorf("unexpected counter response: %T", result)
	}

	fmt.Printf("processed messages: %d\n", count.count)

	return nil
}

func main() {
	if err := run(); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
