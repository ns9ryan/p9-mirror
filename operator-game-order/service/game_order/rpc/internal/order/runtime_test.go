package order

import (
	"testing"

	"ergo.services/ergo/act"
	"ergo.services/ergo/gen"
)

// probeActor 用于验证Actor基础通信
type probeActor struct {
	act.Actor
}

func (a *probeActor) HandleCall(_ gen.PID, _ gen.Ref, request any) (any, error) {
	return request, nil
}

// TestStartNode 测试Actor节点启动,创建及同步消息通信
func TestStartNode(t *testing.T) {
	node, err := StartNode()
	if err != nil {
		t.Fatalf("start actor node: %v", err)
	}

	t.Cleanup(func() {
		node.Stop()
		node.Wait()
	})

	if !node.IsAlive() {
		t.Fatal("actor node is not alive")
	}

	// 创建测试Actor
	pid, err := node.Spawn(func() gen.ProcessBehavior {
		return &probeActor{}
	}, gen.ProcessOptions{})
	if err != nil {
		t.Fatalf("spawn probe actor: %v", err)
	}

	// 验证同步消息通信
	response, err := node.Call(pid, "ping")
	if err != nil {
		t.Fatalf("call probe actor: %v", err)
	}

	if response != "ping" {
		t.Fatalf("unexpected response: %v", response)
	}
}
