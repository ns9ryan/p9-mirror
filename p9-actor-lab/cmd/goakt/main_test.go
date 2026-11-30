package main

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/tochemey/goakt/v4/actor"
)

// blockingMessage 用于触发阻塞处理
type blockingMessage struct{}

// blockingActor 用于验证不同 Actor 并行执行
type blockingActor struct {
	started chan<- struct{} // Handler 开始执行通知
	release <-chan struct{} // 控制 Handler 继续执行
}

func (a *blockingActor) PreStart(_ *actor.Context) error {
	return nil
}

func (a *blockingActor) Receive(ctx *actor.ReceiveContext) {
	if _, ok := ctx.Message().(*blockingMessage); ok {
		a.started <- struct{}{}
		<-a.release
	}
}

func (a *blockingActor) PostStop(_ *actor.Context) error {
	return nil
}

// mailboxProbe 验证有界 Mailbox 的发送行为
type mailboxProbe struct {
	started   chan<- struct{} // 阻塞处理开始通知
	release   <-chan struct{} // 控制阻塞处理
	processed chan<- struct{} // 消息处理完成通知

	count int64 // 已处理消息数量
}

func (p *mailboxProbe) PreStart(_ *actor.Context) error {
	return nil
}

func (p *mailboxProbe) Receive(ctx *actor.ReceiveContext) {
	switch ctx.Message().(type) {
	case *blockingMessage:
		p.started <- struct{}{}
		<-p.release

	case *incrementMessage:
		p.count++
		p.processed <- struct{}{}

	case *getCountRequest:
		ctx.Response(&getCountResponse{count: p.count})
	}
}

func (p *mailboxProbe) PostStop(_ *actor.Context) error {
	return nil
}

// newTestActorSystem 创建测试 ActorSystem
func newTestActorSystem(t *testing.T) actor.ActorSystem {
	t.Helper()

	system, err := actor.NewActorSystem("p9-actor-lab-test")
	if err != nil {
		t.Fatalf("create ActorSystem: %v", err)
	}

	if err := system.Start(context.Background()); err != nil {
		t.Fatalf("start ActorSystem: %v", err)
	}

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		if err := system.Stop(ctx); err != nil {
			t.Errorf("stop ActorSystem: %v", err)
		}
	})

	return system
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

// waitProcessed 等待指定数量的消息处理完成
func waitProcessed(t *testing.T, processed <-chan struct{}, count int) {
	t.Helper()

	for range count {
		select {
		case <-processed:
		case <-time.After(5 * time.Second):
			t.Fatal("timeout waiting for messages to be processed")
		}
	}
}

// requestCount 同步查询 Actor 当前计数
func requestCount(t *testing.T, pid *actor.PID) int64 {
	t.Helper()

	result, err := actor.Ask(
		context.Background(),
		pid,
		&getCountRequest{},
		5*time.Second,
	)
	if err != nil {
		t.Fatalf("get counter: %v", err)
	}

	response, ok := result.(*getCountResponse)
	if !ok {
		t.Fatalf("unexpected response type: %T", result)
	}

	return response.count
}

// TestCounterConcurrentSendPreservesState 验证同一个 Actor 串行处理并发消息
func TestCounterConcurrentSendPreservesState(t *testing.T) {
	system := newTestActorSystem(t)

	pid, err := system.Spawn(
		context.Background(),
		"counter",
		&counter{},
		actor.WithLongLived(),
	)
	if err != nil {
		t.Fatalf("spawn Counter Actor: %v", err)
	}

	const messageCount = 1000

	var wg sync.WaitGroup
	sendErrors := make(chan error, messageCount)

	// 多个 Goroutine 并发向同一个 Actor 发送消息
	for range messageCount {
		wg.Go(func() {
			if err := actor.Tell(context.Background(), pid, &incrementMessage{}); err != nil {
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

	count := requestCount(t, pid)
	if count != messageCount {
		t.Fatalf("expected count %d, got %d", messageCount, count)
	}
}

// TestDifferentActorsRunConcurrently 验证不同 Actor 可以并行处理消息
func TestDifferentActorsRunConcurrently(t *testing.T) {
	system := newTestActorSystem(t)

	started := make(chan struct{}, 2)
	release := make(chan struct{})
	defer close(release)

	firstPID, err := system.Spawn(
		context.Background(),
		"blocking-1",
		&blockingActor{started: started, release: release},
		actor.WithLongLived(),
	)
	if err != nil {
		t.Fatalf("spawn first Actor: %v", err)
	}

	secondPID, err := system.Spawn(
		context.Background(),
		"blocking-2",
		&blockingActor{started: started, release: release},
		actor.WithLongLived(),
	)
	if err != nil {
		t.Fatalf("spawn second Actor: %v", err)
	}

	if err := actor.Tell(context.Background(), firstPID, &blockingMessage{}); err != nil {
		t.Fatal(err)
	}

	if err := actor.Tell(context.Background(), secondPID, &blockingMessage{}); err != nil {
		t.Fatal(err)
	}

	// 两个 Handler 都必须在释放之前开始执行
	waitActorStarted(t, started)
	waitActorStarted(t, started)
}

// TestNonBlockingMailboxFullMessageIsNotReportedByTell 验证 NonBlockingBoundedMailbox 满载时 Tell 的返回行为
func TestNonBlockingMailboxFullMessageIsNotReportedByTell(t *testing.T) {
	system := newTestActorSystem(t)

	started := make(chan struct{}, 1)
	processed := make(chan struct{}, 2)
	release := make(chan struct{})

	var releaseOnce sync.Once
	releaseActor := func() {
		releaseOnce.Do(func() {
			close(release)
		})
	}
	defer releaseActor()

	pid, err := system.Spawn(
		context.Background(),
		"nonblocking-counter",
		&mailboxProbe{
			started:   started,
			release:   release,
			processed: processed,
		},
		actor.WithMailbox(actor.NewNonBlockingBoundedMailbox(2)),
		actor.WithLongLived(),
	)
	if err != nil {
		t.Fatalf("spawn Actor: %v", err)
	}

	// 第一条消息进入 Handler 并阻塞
	if err := actor.Tell(context.Background(), pid, &blockingMessage{}); err != nil {
		t.Fatal(err)
	}
	waitActorStarted(t, started)

	// 填满 Mailbox
	for range 2 {
		if err := actor.Tell(context.Background(), pid, &incrementMessage{}); err != nil {
			t.Fatalf("send increment message: %v", err)
		}
	}

	// Mailbox 已满, 验证 Tell 是否仍然返回 nil
	if err := actor.Tell(context.Background(), pid, &incrementMessage{}); err != nil {
		t.Fatalf("unexpected Tell error: %v", err)
	}

	// 释放 Actor, 等待已入队消息处理
	releaseActor()
	waitProcessed(t, processed, 2)

	count := requestCount(t, pid)
	if count != 2 {
		t.Fatalf("expected count 2, got %d", count)
	}
}

// TestBoundedMailboxSendIgnoresContextCancellation 验证 BoundedMailbox 满载时发送阻塞不受 Context 取消影响
func TestBoundedMailboxSendIgnoresContextCancellation(t *testing.T) {
	system := newTestActorSystem(t)

	started := make(chan struct{}, 1)
	processed := make(chan struct{}, 3)
	release := make(chan struct{})

	var releaseOnce sync.Once
	releaseActor := func() {
		releaseOnce.Do(func() {
			close(release)
		})
	}
	defer releaseActor()

	pid, err := system.Spawn(
		context.Background(),
		"blocking-counter",
		&mailboxProbe{
			started:   started,
			release:   release,
			processed: processed,
		},
		actor.WithMailbox(actor.NewBoundedMailbox(2)),
		actor.WithLongLived(),
	)
	if err != nil {
		t.Fatalf("spawn Actor: %v", err)
	}

	// 第一条消息进入 Handler 并阻塞
	if err := actor.Tell(context.Background(), pid, &blockingMessage{}); err != nil {
		t.Fatal(err)
	}
	waitActorStarted(t, started)

	// 填满 Mailbox
	for range 2 {
		if err := actor.Tell(context.Background(), pid, &incrementMessage{}); err != nil {
			t.Fatal(err)
		}
	}

	// 使用短超时 Context 发送第三条消息
	sendCtx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	sendDone := make(chan error, 1)

	go func() {
		sendDone <- actor.Tell(sendCtx, pid, &incrementMessage{})
	}()

	// Context 超时后，发送操作仍然应该处于阻塞状态
	select {
	case err := <-sendDone:
		t.Fatalf("expected blocked send, got: %v", err)
	case <-time.After(200 * time.Millisecond):
	}

	if !errors.Is(sendCtx.Err(), context.DeadlineExceeded) {
		t.Fatalf("expected context deadline exceeded, got %v", sendCtx.Err())
	}

	// 释放 Actor，确认发送操作最终能够继续
	releaseActor()

	select {
	case err := <-sendDone:
		if err != nil {
			t.Fatalf("send after mailbox released: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timeout waiting for blocked sender")
	}

	waitProcessed(t, processed, 3)

	count := requestCount(t, pid)
	if count != 3 {
		t.Fatalf("expected count 3, got %d", count)
	}
}
