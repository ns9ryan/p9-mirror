package main

import (
	"fmt"
	"os"
	"os/signal"
	"time"

	"ergo.services/application/observer"
	"ergo.services/ergo"
	"ergo.services/ergo/act"
	"ergo.services/ergo/gen"
)

type heartbeat struct{}

// observerProbe 用于观察 Actor 的运行状态
type observerProbe struct {
	act.Actor

	count uint64 // 已处理消息数
}

func (p *observerProbe) HandleMessage(_ gen.PID, message any) error {
	if _, ok := message.(heartbeat); !ok {
		return nil
	}

	p.count++
	p.Log().Info("observer probe: processed=%d", p.count)

	return nil
}

// newObserverProbe 创建观察用 Actor
func newObserverProbe() gen.ProcessBehavior {
	return &observerProbe{}
}

func run() error {
	// 启动 Ergo 节点并加载 Observer
	node, err := ergo.StartNode("p9_actor_observer@localhost", gen.NodeOptions{
		Applications: []gen.ApplicationBehavior{
			observer.CreateApp(observer.Options{
				Listeners: []observer.Listener{
					{
						Host: "127.0.0.1",
						Port: observer.DefaultPort,
						MCP:  observer.SurfaceMCP{Disable: true},
					},
				},
			}),
		},
	})
	if err != nil {
		return fmt.Errorf("start Ergo node: %w", err)
	}
	defer func() {
		node.Stop()
		node.Wait()
	}()

	// 创建观察用 Actor
	pid, err := node.Spawn(newObserverProbe, gen.ProcessOptions{})
	if err != nil {
		return fmt.Errorf("spawn Observer probe: %w", err)
	}

	fmt.Printf("Observer: http://127.0.0.1:%d\n", observer.DefaultPort)
	fmt.Printf("Probe PID: %v\n", pid)
	fmt.Println("Press Ctrl+C to stop")

	// 定时发送消息, 产生可观察的运行活动
	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, os.Interrupt)
	defer signal.Stop(interrupt)

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-interrupt:
			return nil

		case <-ticker.C:
			if err := node.Send(pid, heartbeat{}); err != nil {
				return fmt.Errorf("send heartbeat: %w", err)
			}
		}
	}
}

func main() {
	if err := run(); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
