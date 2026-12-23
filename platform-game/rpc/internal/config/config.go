package config

import (
	"log"

	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/zrpc"
)

// Config 应用配置结构
type Config struct {
	zrpc.RpcServerConf

	DatabaseConf DatabaseConf
	// 游戏供应商 gRPC 服务器地址（游戏供应商服务）
	VendorGrpcServerAddr string `json:"vendorGrpcServerAddr,optional" yaml:"VendorGrpcServerAddr"`

	SyncBatchSize int `json:"syncBatchSize,optional,default=100" yaml:"SyncBatchSize"`

	// Log Center RPC配置
	LogCenterRpc zrpc.RpcClientConf `json:"logCenterRpc,optional" yaml:"LogCenterRpc"`

	// Node Dispatch RPC配置
	NodeDispatchRpc zrpc.RpcClientConf `json:"nodeDispatchRpc,optional" yaml:"NodeDispatchRpc"`

	// Game Vendor Gateway RPC 配置
	GameVendorGatewayRpc zrpc.RpcClientConf `json:"gameVendorGatewayRpc,optional" yaml:"GameVendorGatewayRpc"`

	Kafka struct {
		// Kafka brokers 列表
		Brokers []string `json:"brokers,optional" yaml:"Brokers"`
	} `json:"kafka,optional" yaml:"Kafka"`
}

func LoadConfig(configFile string) (*Config, error) {
	log.Printf("[RpcConfigLoader] 开始加载配置，配置文件: %s\n", configFile)

	// 直接从本地YAML文件读取
	log.Printf("[RpcConfigLoader] 从本地配置文件读取: %s\n", configFile)
	var config Config
	if err := conf.Load(configFile, &config); err != nil {
		log.Printf("[RpcConfigLoader] ✗ 本地配置加载失败: %v\n", err)
		return nil, err
	}
	log.Printf("[RpcConfigLoader] ✓ 本地配置加载成功\n")

	log.Printf("[RpcConfigLoader] ✓ 配置加载完成: Name=%s, ListenOn=%s\n",
		config.Name, config.ListenOn)

	return &config, nil
}
