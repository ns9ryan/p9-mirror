package order

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"

	"ergo.services/ergo/gen"
	"golang.org/x/sync/singleflight"
)

// Registry 管理当前Node内的订单Actor
type Registry struct {
	node    gen.Node           // Actor运行时
	creates singleflight.Group // 合并同一订单的并发查找与创建
}

// NewRegistry 创建订单Actor管理器
func NewRegistry(node gen.Node) *Registry {
	return &Registry{
		node: node,
	}
}

// GetOrCreate 查找订单Actor, 不存在时创建
func (r *Registry) GetOrCreate(key Key) (gen.PID, error) {
	if key.OperatorCode == "" || key.OrderNo == "" {
		return gen.PID{}, errors.New("invalid order key")
	}

	name := key.actorName()

	result, err, _ := r.creates.Do(string(name), func() (any, error) {
		// 查找已有Actor
		pid, err := r.node.ProcessPID(name)
		if err == nil {
			return pid, nil
		}

		if !errors.Is(err, gen.ErrProcessUnknown) {
			return nil, fmt.Errorf("lookup order actor: %w", err)
		}

		// 创建并注册Actor
		pid, err = r.node.SpawnRegister(
			name,
			func() gen.ProcessBehavior {
				return newActor(key)
			},
			gen.ProcessOptions{},
		)
		if err != nil {
			return nil, fmt.Errorf("spawn order actor: %w", err)
		}

		return pid, nil
	})
	if err != nil {
		return gen.PID{}, err
	}

	return result.(gen.PID), nil
}

// Call 向指定订单Actor发送同步请求
func (r *Registry) Call(key Key, request any) (any, error) {
	// 查找或创建订单Actor
	pid, err := r.GetOrCreate(key)
	if err != nil {
		return nil, err
	}

	// 发送同步请求并等待处理结果
	response, err := r.node.Call(pid, callMessage{
		Key:     key,     // 订单唯一标识
		Payload: request, // 具体请求消息
	})
	if err != nil {
		return nil, fmt.Errorf("call order actor: %w", err)
	}

	return response, nil
}

// actorName 根据订单标识生成固定长度的Actor注册名称
func (k Key) actorName() gen.Atom {
	raw := strconv.Itoa(len(k.OperatorCode)) + ":" + k.OperatorCode + k.OrderNo

	sum := sha256.Sum256([]byte(raw))

	return gen.Atom("order-" + hex.EncodeToString(sum[:]))
}
