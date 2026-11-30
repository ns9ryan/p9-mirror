package main

import (
	"errors"
	"sync"
	"testing"
	"time"

	"ergo.services/ergo"
	"ergo.services/ergo/act"
	"ergo.services/ergo/gen"
)

// blockingMessage 用于触发阻塞处理
type blockingMessage struct{}

// blockingActor 用于验证 Actor 并行执行和 Mailbox 行为
type blockingActor struct {
	act.Actor

	started chan<- struct{} // Handler 开始执行通知
	release <-chan struct{} // 控制 Handler 继续执行
}

// HandleMessage 阻塞当前 Actor，等待测试释放
func (a *blockingActor) HandleMessage(_ gen.PID, _ any) error {
	a.started <- struct{}{}
	<-a.release
	return nil
}

// startTestNode 创建测试节点
func startTestNode(t *testing.T) gen.Node {
	t.Helper()

	node, err := ergo.StartNode("p9_actor_lab_test@localhost", gen.NodeOptions{})
	if err != nil {
		t.Fatalf("start Ergo node: %v", err)
	}

	t.Cleanup(func() {
		node.Stop()
		node.Wait()
	})

	return node
}

// waitActorStarted 等待 Actor 开始处理消息
func waitActorStarted(t *testing.T, started <-chan struct{}) {
	t.Helper()

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("timeout waiting for Actor to start")
	}
}

// TestCounterConcurrentSendPreservesState 验证同一个 Actor 串行处理并发消息
func TestCounterConcurrentSendPreservesState(t *testing.T) {
	node := startTestNode(t)

	pid, err := node.Spawn(newCounter, gen.ProcessOptions{})
	if err != nil {
		t.Fatalf("spawn Counter Actor: %v", err)
	}

	const messageCount = 1000

	var wg sync.WaitGroup
	sendErrors := make(chan error, messageCount)

	// 多个 Goroutine 并发向同一个 Actor 发送消息
	for range messageCount {

		wg.Go(func() {

			if err := node.Send(pid, incrementMessage{}); err != nil {
				sendErrors <- err
			}
		})
	}

	wg.Wait()
	close(sendErrors)

	for err := range sendErrors {
		t.Errorf("send increment message: %v", err)
	}

	if t.Failed() {
		return
	}

	// 同步查询, 确认之前的消息已经处理
	result, err := node.Call(pid, getCountRequest{})
	if err != nil {
		t.Fatalf("get counter: %v", err)
	}

	count, ok := result.(int64)
	if !ok {
		t.Fatalf("unexpected counter response: %T", result)
	}

	if count != messageCount {
		t.Fatalf("expected count %d, got %d", messageCount, count)
	}
}

// TestDifferentActorsRunConcurrently 验证不同 Actor 可以并行处理消息
func TestDifferentActorsRunConcurrently(t *testing.T) {
	node := startTestNode(t)

	started := make(chan struct{}, 2)
	release := make(chan struct{})
	defer close(release)

	// 每次 Spawn 都创建独立的 Actor 实例
	factory := func() gen.ProcessBehavior {
		return &blockingActor{
			started: started,
			release: release,
		}
	}

	firstPID, err := node.Spawn(factory, gen.ProcessOptions{})
	if err != nil {
		t.Fatalf("spawn first Actor: %v", err)
	}

	secondPID, err := node.Spawn(factory, gen.ProcessOptions{})
	if err != nil {
		t.Fatalf("spawn second Actor: %v", err)
	}

	// 两个 Actor 同时收到消息
	if err := node.Send(firstPID, blockingMessage{}); err != nil {
		t.Fatalf("send to first Actor: %v", err)
	}

	if err := node.Send(secondPID, blockingMessage{}); err != nil {
		t.Fatalf("send to second Actor: %v", err)
	}

	// 两个 Handler 都必须在释放之前开始执行
	waitActorStarted(t, started)
	waitActorStarted(t, started)
}

// TestMailboxCapacity 验证 Mailbox 达到容量上限后的行为
func TestMailboxCapacity(t *testing.T) {
	node := startTestNode(t)

	started := make(chan struct{}, 1)
	release := make(chan struct{})
	defer close(release)

	pid, err := node.Spawn(func() gen.ProcessBehavior {
		return &blockingActor{
			started: started,
			release: release,
		}
	}, gen.ProcessOptions{
		MailboxSize: 1,
	})
	if err != nil {
		t.Fatalf("spawn blocking Actor: %v", err)
	}

	// 第一条消息进入 Handler, 并阻塞处理
	if err := node.Send(pid, blockingMessage{}); err != nil {
		t.Fatalf("send first message: %v", err)
	}

	waitActorStarted(t, started)

	// Handler 正在处理第一条消息, Mailbox 可以容纳一条待处理消息
	if err := node.Send(pid, blockingMessage{}); err != nil {
		t.Fatalf("send second message: %v", err)
	}

	// Mailbox 已满, 第三条消息应该被拒绝
	err = node.Send(pid, blockingMessage{})
	if !errors.Is(err, gen.ErrProcessMailboxFull) {
		t.Fatalf("expected ErrProcessMailboxFull, got %v", err)
	}
}
