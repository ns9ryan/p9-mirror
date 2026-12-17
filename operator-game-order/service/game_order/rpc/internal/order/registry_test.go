package order

import (
	"sync"
	"testing"

	"ergo.services/ergo/gen"
)

func TestRegistryGetOrCreate(t *testing.T) {
	node, err := StartNode()
	if err != nil {
		t.Fatalf("start actor node: %v", err)
	}

	t.Cleanup(func() {
		node.Stop()
		node.Wait()
	})

	registry := NewRegistry(node)

	key := Key{
		OperatorCode: "OP_001",
		OrderNo:      "ORDER_001",
	}

	// 并发查找和创建同一个订单Actor
	const concurrency = 32

	pids := make([]gen.PID, concurrency)
	errs := make([]error, concurrency)

	var wg sync.WaitGroup
	start := make(chan struct{})

	for i := range concurrency {
		wg.Go(func() {
			<-start
			pids[i], errs[i] = registry.GetOrCreate(key)
		})
	}

	close(start)
	wg.Wait()

	// 同一订单必须获得相同的PID
	for i := range concurrency {
		if errs[i] != nil {
			t.Fatalf("get or create actor: %v", errs[i])
		}

		if pids[i] != pids[0] {
			t.Fatalf("unexpected actor pid: %v", pids[i])
		}
	}

	// 不同订单必须使用独立的Actor
	otherPID, err := registry.GetOrCreate(Key{
		OperatorCode: "OP_001",
		OrderNo:      "ORDER_002",
	})
	if err != nil {
		t.Fatalf("create another order actor: %v", err)
	}

	if otherPID == pids[0] {
		t.Fatal("different orders share the same actor")
	}

	// 不同厅的相同订单号必须相互隔离
	otherOperatorPID, err := registry.GetOrCreate(Key{
		OperatorCode: "OP_002",
		OrderNo:      "ORDER_001",
	})
	if err != nil {
		t.Fatalf("create another operator actor: %v", err)
	}

	if otherOperatorPID == pids[0] {
		t.Fatal("different operators share the same actor")
	}

	// 验证Actor内部订单标识
	info, err := node.Inspect(pids[0])
	if err != nil {
		t.Fatalf("inspect actor: %v", err)
	}

	if info["operator_code"] != key.OperatorCode || info["order_no"] != key.OrderNo {
		t.Fatalf("unexpected actor state: %v", info)
	}
}
