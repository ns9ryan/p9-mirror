package order

import (
	"strconv"

	"ergo.services/ergo/act"
	"ergo.services/ergo/gen"
)

// Actor 独立管理一个游戏订单的运行时状态
type Actor struct {
	act.Actor

	state       State // 订单运行时状态
	stateLoaded bool  // 是否已加载订单状态
}

// newActor 创建订单Actor
func newActor(key Key) gen.ProcessBehavior {
	return &Actor{
		state: State{
			Key: key, // 订单唯一标识
		},
	}
}

// HandleInspect 提供订单Actor运行状态供诊断工具查看
func (a *Actor) HandleInspect(_ gen.PID, _ ...string) map[string]string {
	return map[string]string{
		"operator_code": a.state.Key.OperatorCode,               // 所属厅业务编码
		"order_no":      a.state.Key.OrderNo,                    // P9内部订单号
		"state_loaded":  strconv.FormatBool(a.stateLoaded),      // 是否已加载订单状态
		"version":       strconv.FormatInt(a.state.Version, 10), // 订单状态版本号
	}
}
