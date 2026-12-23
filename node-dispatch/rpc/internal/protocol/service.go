package protocol

const MessageTypeServiceReady = "service_ready" // 服务认证通过，连接可用；不表示通知已保存。

// ServiceReadyData 服务连接确认，协议版本不兼容时客户端断开连接。
type ServiceReadyData struct {
	ServiceCode     string `json:"service_code"`     // 已认证的调用服务编码。
	ProtocolVersion int    `json:"protocol_version"` // 通知为2支持持久化结果查询；operator保留1。
}
