package main

import (
	"sync"
	"testing"
	"time"

	"github.com/anthdm/hollywood/actor"
)

// blockMessage 用于触发阻塞处理
type blockMessage struct{}

// blockingReceiver 用于验证 Actor 并行处理
type blockingReceiver struct {
	started chan<- struct{} // Handler 开始执行通知
	release <-chan struct{} // 控制 Handler 继续执行
}

// Receive 阻塞当前 Actor，等待测试释放
func (r *blockingReceiver) Receive(ctx *actor.Context) {
	if _, ok := ctx.Message().(*blockMessage); ok {
		r.started <- struct{}{}
		<-r.release
	}
}

// queuedCounter 验证 Inbox 扩容和消息处理
type queuedCounter struct {
	started chan<- struct{} // Handler 开始执行通知
	release <-chan struct{} // 控制 Handler 继续执行
	count   int64           // 已处理消息数量
}

// Receive 处理阻塞、计数和查询消息
func (c *queuedCounter) Receive(ctx *actor.Context) {
	switch ctx.Message().(type) {
	case *blockMessage:
		c.started <- struct{}{}
		<-c.release

	case *incrementMessage:
		c.count++

	case *getCountRequest:
		ctx.Respond(&getCountResponse{count: c.count})
	}
}

// 测试共用一个 Engine, 避免重复创建内部 EventStream
var (
	testEngineOnce sync.Once
	testEngine     *actor.Engine
	testEngineErr  error
)

// newTestEngine 创建或复用测试 Engine
func newTestEngine(t *testing.T) *actor.Engine {
	t.Helper()

	testEngineOnce.Do(func() {
		testEngine, testEngineErr = actor.NewEngine(actor.NewEngineConfig())
	})

	if testEngineErr != nil {
		t.Fatalf("create Hollywood engine: %v", testEngineErr)
	}

	return testEngine
}

// cleanupActor 等待测试 Actor 优雅退出
func cleanupActor(t *testing.T, engine *actor.Engine, pid *actor.PID) {
	t.Helper()

	t.Cleanup(func() {
		select {
		case <-engine.Poison(pid).Done():
		case <-time.After(5 * time.Second):
			t.Errorf("timeout stopping Actor: %s", pid.GetID())
		}
	})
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

// requestCount 同步查询 Actor 当前计数
func requestCount(t *testing.T, engine *actor.Engine, pid *actor.PID) int64 {
	t.Helper()

	response := engine.Request(pid, &getCountRequest{}, 5*time.Second)

	result, err := response.Result()
	if err != nil {
		t.Fatalf("get counter: %v", err)
	}

	count, ok := result.(*getCountResponse)
	if !ok {
		t.Fatalf("unexpected counter response: %T", result)
	}

	return count.count
}

// TestCounterConcurrentSendPreservesState 验证同一个 Actor 串行处理并发消息
func TestCounterConcurrentSendPreservesState(t *testing.T) {
	engine := newTestEngine(t)

	pid := engine.Spawn(newCounter, "counter")
	cleanupActor(t, engine, pid)

	const messageCount = 1000

	var wg sync.WaitGroup

	// 多个 Goroutine 并发向同一个 Actor 发送消息
	for range messageCount {
		wg.Go(func() {
			engine.Send(pid, &incrementMessage{})
		})
	}

	wg.Wait()

	// 同步查询, 确认之前的消息已经处理
	count := requestCount(t, engine, pid)

	if count != messageCount {
		t.Fatalf("expected count %d, got %d", messageCount, count)
	}
}

// TestDifferentActorsRunConcurrently 验证不同 Actor 可以并行处理消息
func TestDifferentActorsRunConcurrently(t *testing.T) {
	engine := newTestEngine(t)

	started := make(chan struct{}, 2)
	release := make(chan struct{})
	defer close(release)

	// 每次 Spawn 都创建独立的 Actor 实例
	factory := func() actor.Receiver {
		return &blockingReceiver{
			started: started,
			release: release,
		}
	}

	firstPID := engine.Spawn(factory, "blocking")
	secondPID := engine.Spawn(factory, "blocking")

	cleanupActor(t, engine, firstPID)
	cleanupActor(t, engine, secondPID)

	// 两个 Actor 同时收到消息
	engine.Send(firstPID, &blockMessage{})
	engine.Send(secondPID, &blockMessage{})

	// 两个 Handler 都必须在释放之前开始执行
	waitActorStarted(t, started)
	waitActorStarted(t, started)
}

// TestInboxSizeIsInitialCapacity 验证 InboxSize 不是最大队列容量
func TestInboxSizeIsInitialCapacity(t *testing.T) {
	engine := newTestEngine(t)

	started := make(chan struct{}, 1)
	release := make(chan struct{})

	var releaseOnce sync.Once
	releaseActor := func() {
		releaseOnce.Do(func() {
			close(release)
		})
	}
	defer releaseActor()

	receiver := &queuedCounter{
		started: started,
		release: release,
	}

	pid := engine.Spawn(func() actor.Receiver {
		return receiver
	}, "queued-counter", actor.WithInboxSize(1))

	cleanupActor(t, engine, pid)

	// 第一条消息进入 Handler, 并阻塞处理
	engine.Send(pid, &blockMessage{})
	waitActorStarted(t, started)

	const messageCount = 10000

	// Actor 被阻塞时, 持续向 Inbox 发送消息
	sendDone := make(chan struct{})

	go func() {
		for range messageCount {
			engine.Send(pid, &incrementMessage{})
		}
		close(sendDone)
	}()

	// InboxSize(1) 不应该阻塞发送者
	select {
	case <-sendDone:
	case <-time.After(5 * time.Second):
		releaseActor()

		select {
		case <-sendDone:
		case <-time.After(5 * time.Second):
			t.Fatal("timeout sending messages after releasing Actor")
		}

		t.Fatal("sending messages was blocked by InboxSize")
	}

	// 释放 Actor，等待积压消息处理
	releaseActor()

	count := requestCount(t, engine, pid)

	if count != messageCount {
		t.Fatalf("expected count %d, got %d", messageCount, count)
	}
}
