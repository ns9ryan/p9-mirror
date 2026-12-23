# member-h5-api

P9 会员 H5 API 服务。

负责会员 H5 接口接入、身份认证、请求处理及业务 RPC 调用等相关能力。

不负责会员账号、钱包、支付、游戏、活动及全民代理等具体业务规则，相关业务由对应 RPC 服务处理。

## 本地启动

```bash
go run . -f etc/member_h5_api.yaml
```

默认监听端口为 `38012`。验证服务是否启动：

```bash
curl http://127.0.0.1:38012/ping
```

预期响应为 `{"message":"pong"}`。

## 目录与文件

| 路径 | 用途 |
| --- | --- |
| `desc/main.api` | API 定义入口，导入各业务域的接口文件 |
| `desc/public/ping.api` | 公共健康检查接口定义 |
| `member_h5_api.go`、`etc/member_h5_api.yaml` | 服务入口和运行配置，通过 `-f` 指定配置文件 |
| `internal/config`、`internal/svc` | 配置结构和服务上下文，接入业务 RPC 时在此配置并初始化客户端 |
| `internal/handler` | 路由注册、请求解析和响应输出 |
| `internal/logic` | H5 请求处理和业务 RPC 编排 |
| `internal/types` | 从 API 定义生成的请求和响应类型 |

新增接口时，在 `desc/` 下按业务域维护 `.api` 文件，并在 `desc/main.api` 中导入。运行 `make gen` 后，在对应的 `internal/logic` 中实现请求处理。需要身份认证的接口可在接入会员认证后按路由组配置中间件。

## 常用命令

| 命令 | 用途 |
| --- | --- |
| `make api` 或 `make gen` | 使用 goctl 生成 API 代码 |
| `go test ./...` | 检查各 Go 包 |
| `make build-linux` | 构建 Linux 可执行文件 `member_h5_api` |
| `make docker VERSION=1.0.0` | 构建 Docker 镜像 |
| `make publish-docker VERSION=1.0.0` | 将已构建的镜像推送到 `DOCKER_REPO` |


## H5 会员注册

`POST /member/register` 接收 JSON，必填字段为 `account` 和 `password`，可选字段为 `agentId`。接口等待 CRM 注册结果，成功时返回会员 ID 和对外编号。

运行前在 `etc/member_h5_api.yaml` 中配置 `OperatorBaseRpc` 和 `CrmRpc`。注册根据 HTTP Host 匹配已登记的会员域名（类型 3）。未传 `agentId` 时，CRM 使用当前厅配置的二级现金生产代理。反向代理需保留原始 Host。

| 配置 | 默认值 | 用途 |
| --- | --- | --- |
| `Registration.Workers` | 4 | 注册任务最大并行协程数 |
| `Registration.BalanceCount` | 4 | 等待队列长度的分流阈值 |

同一进程内按入队顺序取任务。等待队列长度未超过阈值时只用一个协程，超过后允许空闲协程并行领取。负载下降时，在途任务继续完成，响应按实际完成时间返回。队列保存在内存中，重启后不会恢复待处理任务。钱包调用预留在 CRM 注册成功之后。
