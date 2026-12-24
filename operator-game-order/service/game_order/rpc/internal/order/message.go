package order

// callMessage 订单Actor同步调用消息
type callMessage struct {
	Key     Key // 订单唯一标识
	Payload any // 具体请求消息
}

// stateInfoRequest 查询Actor运行时状态信息
type stateInfoRequest struct{}

// stateInfoResponse Actor运行时状态信息
type stateInfoResponse struct {
	Key           Key   // 订单唯一标识
	StateLoaded   bool  // 是否已加载订单状态
	Version       int64 // 最后确认的订单版本
	CommitPending bool  // 是否存在未决提交
}
