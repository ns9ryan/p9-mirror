package main

import (
	"fmt"
	"os"

	"ergo.services/ergo"
	"ergo.services/ergo/act"
	"ergo.services/ergo/gen"
)

// incrementMessage 增加计数的异步消息
type incrementMessage struct{}

// getCountRequest 查询当前计数的同步请求
type getCountRequest struct{}

// counter 演示 Actor, 独占维护计数状态
type counter struct {
	act.Actor

	count int64 // 当前计数
}

// HandleMessage 处理异步消息
func (c *counter) HandleMessage(_ gen.PID, message any) error {
	switch message.(type) {
	case incrementMessage:
		c.count++
		return nil
	default:
		return fmt.Errorf("unsupported message type: %T", message)
	}
}

// HandleCall 处理同步请求
func (c *counter) HandleCall(_ gen.PID, _ gen.Ref, request any) (any, error) {
	switch request.(type) {
	case getCountRequest:
		return c.count, nil
	default:
		return nil, fmt.Errorf("unsupported request type: %T", request)
	}
}

// newCounter 创建 Counter Actor
func newCounter() gen.ProcessBehavior {
	return &counter{}
}

func run() error {
	// 启动 Ergo 节点
	node, err := ergo.StartNode("p9_actor_lab@localhost", gen.NodeOptions{})
	if err != nil {
		return fmt.Errorf("start Ergo node: %w", err)
	}
	defer func() {
		node.Stop()
		node.Wait()
	}()

	// 创建 Counter Actor
	pid, err := node.Spawn(newCounter, gen.ProcessOptions{})
	if err != nil {
		return fmt.Errorf("spawn Counter Actor: %w", err)
	}

	// 连续发送异步消息
	for range 3 {
		if err := node.Send(pid, incrementMessage{}); err != nil {
			return fmt.Errorf("send increment message: %w", err)
		}
	}

	// 查询 Actor 状态, 确认前面的消息已经处理
	result, err := node.Call(pid, getCountRequest{})
	if err != nil {
		return fmt.Errorf("get counter: %w", err)
	}

	count, ok := result.(int64)
	if !ok {
		return fmt.Errorf("unexpected counter response: %T", result)
	}

	fmt.Printf("processed messages: %d\n", count)

	return nil
}

func main() {
	if err := run(); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
