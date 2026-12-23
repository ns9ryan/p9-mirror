// 本文件负责Etcd 凭据的加载和校验。
package secretconfig

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"
	"go.yaml.in/yaml/v3"
	"google.golang.org/grpc/status"
)

type EtcdConf struct {
	Hosts []string `json:",optional"`
	Key   string   `json:",optional"`
	User  string   `json:",optional"`
	Pass  string   `json:",optional"`
}

// Load 在启动时从 Etcd 读取单个 YAML 凭据文档，环境变量可覆盖配置中的连接地址。
func Load(ctx context.Context, conf EtcdConf, dst any) error {
	key := conf.Key
	if strings.TrimSpace(key) == "" {
		return errors.New("SecretsEtcd.Key is required")
	}
	var endpoints []string
	configuredEndpoints := conf.Hosts
	if value := strings.TrimSpace(os.Getenv("ETCD_ENDPOINTS")); value != "" {
		configuredEndpoints = strings.Split(value, ",")
	}
	for _, value := range configuredEndpoints {
		if value = strings.TrimSpace(value); value != "" {
			endpoints = append(endpoints, value)
		}
	}
	if len(endpoints) == 0 {
		return errors.New("set SecretsEtcd.Hosts in YAML or ETCD_ENDPOINTS in the process environment")
	}

	user, pass := conf.User, conf.Pass
	if user == "" && pass == "" {
		user, pass = os.Getenv("ETCD_USERNAME"), os.Getenv("ETCD_PASSWORD")
	}
	if (user == "") != (pass == "") {
		return errors.New("set both SecretsEtcd.User and SecretsEtcd.Pass for etcd authentication")
	}

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	client, err := clientv3.New(clientv3.Config{
		Context:     ctx,
		Endpoints:   endpoints,
		Username:    user,
		Password:    pass,
		DialTimeout: 5 * time.Second,
	})
	if err != nil {
		return fmt.Errorf("cannot initialize etcd client for secret key %q", key)
	}
	defer client.Close()
	result, err := client.Get(ctx, key)
	if err != nil {
		return fmt.Errorf("cannot read etcd secret key %q (gRPC status: %s)", key, status.Code(err))
	}
	if len(result.Kvs) == 0 {
		return fmt.Errorf("missing etcd secret key %q", key)
	}
	decoder := yaml.NewDecoder(bytes.NewReader(result.Kvs[0].Value))
	if err := decoder.Decode(dst); err != nil {
		return fmt.Errorf("invalid YAML at etcd secret key %q", key)
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); err != io.EOF {
		return fmt.Errorf("expected one YAML document at etcd secret key %q", key)
	}
	return nil
}
