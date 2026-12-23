// Package discovery finds other services through the platform's etcd layout:
//
//	<namespace>/<service>/<addr>   (etcd official endpoints format)
//
// This is NOT go-zero's zrpc "Etcd:" format (<key>/<leaseId> -> addr), so zrpc's own
// discovery cannot see services registered by the rest of the platform, and vice versa.
// Here the official gRPC etcd resolver is attached to one connection, which keeps it from
// clashing with the "etcd" scheme zrpc registers globally.
//
// ponytail: once every platform service is on go-zero, drop this package and use zrpc's
// Etcd config block directly.
package discovery

import (
	"fmt"

	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/zrpc"
	clientv3 "go.etcd.io/etcd/client/v3"
	"go.etcd.io/etcd/client/v3/naming/resolver"
	"google.golang.org/grpc"
)

// DefaultNamespace is the platform default when ETCD_NAMESPACE is unset.
const DefaultNamespace = "discovery"

// Target is the gRPC target for a service, e.g. etcd:///discovery/game-vendor-service.
func Target(namespace, service string) string {
	if namespace == "" {
		namespace = DefaultNamespace
	}
	return fmt.Sprintf("etcd:///%s/%s", namespace, service)
}

// Dial returns a zrpc client (timeouts, breaker, metrics included) that load-balances
// round-robin across the instances registered for service. It does not block on connect.
// timeoutMs <= 0 uses zrpc's default.
func Dial(etcd clientv3.Config, namespace, service string, timeoutMs int64) (zrpc.Client, error) {
	cli, err := clientv3.New(etcd)
	if err != nil {
		return nil, fmt.Errorf("discovery: etcd client: %w", err)
	}
	builder, err := resolver.NewBuilder(cli)
	if err != nil {
		return nil, fmt.Errorf("discovery: resolver: %w", err)
	}
	// FillDefault matters: a bare RpcClientConf literal has every middleware switched off, which
	// silently drops the timeout, circuit breaker and metrics interceptors.
	var rc zrpc.RpcClientConf
	if err := conf.FillDefault(&rc); err != nil {
		return nil, fmt.Errorf("discovery: defaults: %w", err)
	}
	rc.Target, rc.NonBlock = Target(namespace, service), true
	if timeoutMs > 0 {
		rc.Timeout = timeoutMs
	}
	c, err := zrpc.NewClient(rc,
		zrpc.WithDialOption(grpc.WithResolvers(builder)),
		zrpc.WithDialOption(grpc.WithDefaultServiceConfig(`{"loadBalancingPolicy":"round_robin"}`)),
	)
	if err != nil {
		return nil, fmt.Errorf("discovery: dial %s: %w", service, err)
	}
	return c, nil
}

// DialAddr is Dial for a fixed host:port instead of etcd discovery. It is a development aid for
// pointing the gateway at a service running on this machine; it does not block on connect either.
func DialAddr(addr string, timeoutMs int64) (zrpc.Client, error) {
	var rc zrpc.RpcClientConf
	if err := conf.FillDefault(&rc); err != nil {
		return nil, fmt.Errorf("discovery: defaults: %w", err)
	}
	rc.Target, rc.NonBlock = addr, true
	if timeoutMs > 0 {
		rc.Timeout = timeoutMs
	}
	c, err := zrpc.NewClient(rc)
	if err != nil {
		return nil, fmt.Errorf("discovery: dial %s: %w", addr, err)
	}
	return c, nil
}
