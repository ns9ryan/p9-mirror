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

// HandleCall 处理订单Actor同步请求
func (a *Actor) HandleCall(from gen.PID, ref gen.Ref, request any) (any, error) {
	response, err := a.handleRequest(request)
	if err == nil {
		return response, nil
	}

	// 返回请求错误, 不终止当前Actor
	if err := a.SendResponseError(from, ref, err); err != nil {
		a.Log().Warning("send order actor error response: %v", err)
	}

	return nil, nil
}

// handleRequest 校验并分发订单请求
func (a *Actor) handleRequest(request any) (any, error) {
	message, ok := request.(callMessage)
	if !ok {
		return nil, gen.ErrUnsupported
	}

	// 确保请求属于当前订单
	if message.Key != a.state.Key {
		return nil, gen.ErrIncorrect
	}

	switch message.Payload.(type) {
	case stateInfoRequest:
		return stateInfoResponse{
			Key:         a.state.Key,     // 订单唯一标识
			StateLoaded: a.stateLoaded,   // 是否已加载订单状态
			Version:     a.state.Version, // 订单状态版本号
		}, nil

	default:
		return nil, gen.ErrUnsupported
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
