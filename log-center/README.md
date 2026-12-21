# log-center

部署配置、健康检查、消费指标和故障排查见 [部署 README](deploy/README.md)。

P9 统一日志服务。业务服务通过 gRPC 上报，后台通过 Core API 查询。

- `rpc/log_center.proto` 定义 gRPC 服务。
- `rpc/types/logcenter/`、`rpc/log_center_client/` 和 `sdk/` 提供调用方使用的类型和客户端。
- `rpc/etc/` 保存 RPC 配置，启动时可通过 `-f` 指定配置。

## 本地运行

```sh
go run ./rpc -f rpc/etc/log_center.yaml
```

## 生成与构建

使用 Go 1.26.0。重新生成代码需要 `goctl`（当前使用 1.10.2）、`protoc`、`protoc-gen-go` 和 `protoc-gen-go-grpc`。

- `make gen` 重新生成 RPC 代码。
- `make build-win` 和 `make build-linux` 生成对应平台的 RPC 可执行文件。
- `go test ./...` 检查所有包。

## 日志基础组件

RPC 服务启动时通过服务上下文创建一个事件构建器。上报入口使用事件构建器分配事件 ID 和 Trace ID。事件存储层可直接将 Go `int64` 写入有符号 SQL `BIGINT`，JSON 中的 `eventId` 使用十进制字符串以保留 64 位精度。

- `traceId` 优先使用输入中的有效 OpenTelemetry Trace ID，其次使用当前上下文的 Span Trace ID。独立事件使用 OpenTelemetry 创建一个未采样的根 Span 来取得 Trace ID。
- 字段和前后快照只使用调用方显式传入的 JSON。过滤器递归删除敏感键、User-Agent、浏览器指纹及完整请求/响应字段，并遮盖文本中的 Bearer 凭据。调用方应按业务字段选取数据，避开含有凭据的自由文本和自定义字段。
- `before_snapshot` 与 `after_snapshot` 使用 `json.Compact` 去除结构空白。字符串中的空格和换行保持原意，无效 JSON 会使构建失败。

### 多实例节点号

`rpc/etc/log_center.yaml` 中的 `EventNodeID` 必须在 `0–1023` 之间。本地单实例示例使用 `0`。部署时可在配置中使用 `EventNodeID: ${LOG_CENTER_EVENT_NODE_ID}`，并为每个实例注入独立的十进制节点号。

共享同一事件 ID 空间的所有实例（包括不同集群、滚动发布和蓝绿发布期间的副本）必须使用互不重复的节点号。可为每组 StatefulSet 预留互不重叠的号段，再用组内序号分配节点号。节点号交接时，先确认旧实例已完全停止发号，并确保新实例首个发号毫秒晚于该节点上次发号的毫秒。宿主机需保持时钟同步。运行期间检测到时钟回拨时，构建器会拒绝发号，直到系统时钟追上。

## 日志上报 RPC

默认本地配置保留 Ping。启用上报时，在 RPC 配置中设置以下字段，并通过部署环境注入密钥。

```yaml
Reporting:
  Enabled: true
Ingest:
  Mode: kafka
  Kafka:
    Brokers:
      - 192.168.10.220:9094
    Topic: log-center.audit-events.v1
```

上报 RPC 监听回环地址，业务服务通过同一网络命名空间连接。客户端只需配置连接地址。请求的 `source` 必须在服务端 Etcd 的 `reporters` 中登记，配置了 `site_code` 时上报站点必须匹配。预分配签名密钥至少 32 字节，由 Log Center 持有。Kafka 模式启动时复用已有 Topic，缺失时按集群默认分区数和副本数创建。

1. 调用 `ReserveEventIds`，传入 `source`、`count`（1–100）和可选的已有 `traceId`。客户端记录返回的 `eventId`、`traceId` 和签名 `ticket`。预分配仅发号，不写 Kafka。
2. 调用 `ReportEvent` 或 `BatchReportEvents`，传入原始预分配凭证、事件来源、类型、发生时间（Unix 毫秒）、业务结果和可选的 JSON 数据。单批次使用同一来源，最多 100 条，且受 gRPC 消息大小限制。单事件 JSON 合计最多 64 KiB。
3. 业务结果 `SUCCESS`、`FAILED`、`UNKNOWN` 均须显式传入。任一事件未通过 RPC 基础校验时整批拒绝。后台目录校验逐条处理。发送后按输入顺序返回 `eventId`、`traceId` 和 `accepted`。Kafka 模式在收到 `acks=all` 确认后返回 `accepted=true`。内存模式在入队后返回。
4. `accepted=false`、超时或响应丢失时，使用已保存的原凭证和原事件重试。客户端应配置与 RPC 服务端相符的超时，示例服务端超时为 10 秒。Kafka 采用至少一次语义，确认丢失后可能出现同一事件的多条记录，Kafka 消息键固定为原 `eventId`。

### Kafka 集成测试

测试查询 Topic 分区元数据，通过上报组件写入一条标有测试来源的合成事件，再从 Kafka 读取并核对事件 ID、Trace ID、业务结果和清洗结果。测试使用 Snowflake 节点号 1023，运行前应为测试预留该节点号，或使用隔离 Kafka。可用 `LOG_CENTER_KAFKA_TEST_TOPIC` 指定已创建的测试 Topic。

```powershell
$env:LOG_CENTER_KAFKA_TEST_BROKER = '192.168.10.220:9094'
go test -v -count=1 -run '^TestKafkaIntegration$' ./rpc/internal/report
```

## 后台摄取

RPC 内的 worker 支持 `Ingest.Mode: memory | kafka`，批量查询 MongoDB 审计目录，先写 MongoDB，再写 Doris。Kafka 模式在两步成功后提交 offset。内存模式使用有界队列。首次部署、历史迁移和监控见 [部署说明](deploy/README.md)。

## Go 业务 SDK

常规上报可以直接使用 `Start` 和 `Done`。`err` 为业务函数的命名返回值，`Done` 在函数退出时读取它以判定结果。目标或快照在业务执行后才确定时，用 `defer func() { op.Done(ctx, &err, targetID, afterData) }()`。SDK 计算耗时，上报失败只记录 WARN。

```go
op := audit.Start(ctx, "member.disable", sdk.StartOptions{TargetType: "member"})
defer op.Done(ctx, &err, memberID, nil)
```

API 层在各自的 `catalog.go` 定义动作与模块，在调用内部 RPC 时通过 `sdk.WithRPCClassification` 传递。RPC 侧的 `Start` 读取 `actionKey` 和 `moduleCode`。直接调用 RPC 时，使用 `Start` 传入的默认动作。

在已有鉴权和 IP 中间件之后初始化审计操作。SDK 从 OpenTelemetry 上下文提取 Trace ID，从业务身份上下文提取操作人、站点及 IP，并以 `Begin` 到 `Prepare` 的时间作为业务耗时。总站使用 `sdk.Platform`，分站使用 `sdk.Operator` 并提供站点。

```go
// 初始化一次。rpcConfig 是配置 Log Center 回环地址的 RPC 配置。
conn := zrpc.MustNewClient(rpcConfig).Conn()
audit, err := sdk.New(logcenter.NewLogCenterClient(conn), "operator-crm", nil)
if err != nil {
    return err
}

// 在可信鉴权中间件中放入身份。不要从客户端自报的 Header 构造身份。
ctx = sdk.WithIdentity(ctx, sdk.Identity{
    Realm: sdk.Operator, ActorID: actorID, SiteCode: siteCode, IP: clientIP,
})
operation, err := audit.Begin(ctx)
if err != nil {
    return err
}

before, after, businessErr := disableMember(ctx, memberID)
outcome := sdk.Success
if businessErr != nil {
    outcome = sdk.Failed
}
pending, err := operation.Prepare(ctx, sdk.Result{
    ActionKey: "member.disable",
    Target: sdk.Target{Type: "member", ID: memberID},
    Before: before, After: after, Outcome: outcome,
})
if err != nil {
    return err
}
receipt, reportErr := pending.Send(ctx)
// 若 reportErr != nil 或 !receipt.Accepted，用同一个 pending.Send(newCtx) 重试。
// 业务返回仍使用 businessErr，审计回执只代表上报结果。
```

上例使用 `oa.98ent.com/p9/log-center/sdk` 和 `oa.98ent.com/p9/log-center/rpc/types/logcenter`。已有 P9 身份中间件的业务可把第三个参数换成适配器，在其中通过 `ctxdata.ClaimsFromCtx` 取得已验证身份，将 `UserID` 转成十进制字符串、将 `OperatorCode` 映射为站点，并以 `ctxdata.ClientIPFromCtx` 读取 IP。适配器负责只接纳可信身份和可信代理解析的 IP。目录事件的动作名称来自目录快照。

需要跨进程重试时，可在首次发送前通过 `pending.MarshalBinary()` 保存请求，重启后用同来源的 `audit.Restore(data)` 恢复。序列化结果包含业务快照及预分配凭证，应按审计数据保护。

## 日志查询 API

总站和分站 Core API 校验各自的用户令牌和查询权限，然后通过内部网络调用 Log Center RPC。审计列表、详情和汇总均从 MongoDB 查询，事件首写成功后即可查询。Doris 接收补写数据，用于后续分析。

```yaml
AuditQuery:
  Enabled: true
```

| 接口 | 请求 |
| --- | --- |
| QueryEvents | `GET /core/log/audit/events` |
| GetEvent | `GET /core/log/audit/events/{eventId}` |

列表和详情都可使用可选的 `siteCode` 精确匹配站点。总站可跨站查询。分站仅可查询登录身份所属站点。

列表支持 `from`、`to`、`siteCode`、`actorId`、`targetId`、`status`、`traceId`、`eventId`、`catalogId`，条件取交集。时间使用 RFC3339，精度最多毫秒，范围为 `[from,to)`。分页从 `page=1` 开始，默认 `pageSize=20`，最大 100。列表返回 `items`、`page`、`pageSize`、`hasMore`。列表、详情和 SDK 回执中的 `eventId` 均为 JSON 字符串。

查询 RPC 地址和 MongoDB 连接配置见 [部署配置](deploy/README.md)。查询接口见 [Log Center API](../project-resources/docs/log-center-api.md)。全部测试运行 `go test ./...`。设置 `LOG_CENTER_TEST_MONGO_URI` 后可运行真实 MongoDB 的查询集成测试。

## Business event SDK and schema upgrade

The scenario SDKs are available from `sdk.Client` as `Login().ReportLogin`, `Operation().ReportOp`, and
`Behavior().ReportBehavior`. They use the authenticated reporting connection and send a catalog ID directly to `ReportEvent`. See the [backend audit SDK guide](backend-audit-sdk-guide.md).
The default identity extractor reads authenticated `common/ctxdata` claims. `sdk.WithEventContext` can provide
a correlation session ID and start time, or the realm and site for pre-authentication login attempts.
Use an opaque correlation ID for `SessionID`. Legacy reporting calls remain available.

At startup, the reporting RPC creates missing MongoDB collections and indexes, then registers missing audit catalog entries. Existing catalog entries keep their IDs and settings. To move an existing PostgreSQL catalog, run the [offline migration](deploy/README.md) before starting the new RPC. For a fresh Doris database, run the [Doris bootstrap](internal/ingest/bootstrap_doris.sql) and apply pending [Doris migrations](internal/ingest/migrations) separately.

The worker reads `api_event_catalog.action_name` when it binds the directory snapshot. Queries return the stored snapshot as `actionName`. Historical records without a snapshot can omit this field. The DDL does not backfill historical detail rows.

Legacy events can use the optional `Ingest.EnrichmentFile` setting for classification and IP lookup.
For example:

```json
{
  "actions": {
    "agent.login": {"menuCode": "Agent", "moduleCode": "CRM", "descriptionKey": "api.agentLogin"}
  },
  "locations": {
    "192.0.2.0/24": {"country": "Example", "province": "Example", "city": "Example"}
  }
}
```

Action or description keys can look up API catalog classifications in `actions`. For IP locations, longest
matching CIDR wins. Without the snapshot, events still ingest with original classifications and no lookup
result. Device and browser detection are based on User-Agent heuristics.

`ListEvents` supports `account`, `clientIp`, and `udid` in addition to the existing filters.
`GetEvent` accepts an optional `event_type`. `SummarizeEvents` uses the existing scoped query credentials
and reads Doris for distinct agents by IP or device, daily login outcome counts, and behavior counts by action.
