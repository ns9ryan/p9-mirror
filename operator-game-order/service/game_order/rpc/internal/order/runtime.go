package order

import (
	"ergo.services/ergo"
	"ergo.services/ergo/gen"
)

// StartNode 启动游戏订单 Actor 运行时
func StartNode() (gen.Node, error) {
	return ergo.StartNode("game-order@localhost", gen.NodeOptions{
		Network: gen.NetworkOptions{
			Mode: gen.NetworkModeDisabled, // 当前仅启用本地 Actor
		},
	})
}
