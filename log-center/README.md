# log-center

P9 审计日志服务。业务服务通过 gRPC 上报，后台通过 Core API 查询。总站和各分站分别部署 Log Center RPC，各自连接本站 MongoDB。

部署、健康检查和故障排查见 [部署 README](deploy/README.md)。上报契约和查询参数见 [Log Center API](../project-resources/docs/log-center-api.md)，组件之间的数据流见 [上报与查询流程](../project-resources/docs/log-center-flow.md)。

## 内部结构

| 路径 | 职责 |
| --- | --- |
| [rpc](rpc/) | 定义 RPC 协议、服务入口、请求鉴权和组件装配。启动配置位于 `rpc/etc/`。 |
| [sdk](sdk/) | 提供 Go 上报与查询客户端。RPC 类型和生成的客户端位于 `rpc/types/logcenter/` 和 `rpc/log_center_client/`。 |
| [internal/catalog](internal/catalog/) | 管理 MongoDB 审计目录、默认条目和目录缓存。 |
| [internal/ingest](internal/ingest/) | 消费进程内队列或 Kafka，解析目录，持久化事件，并从 MongoDB 补写 Doris。 |
| [internal/query](internal/query/) | 负责查询筛选和响应转换，`mongostore` 实现 MongoDB 事件列表、详情和汇总。 |
| [internal/query/description](internal/query/description/) | 根据动作、目标和快照生成 `changeDescription`。活动操作、活动奖励订单、任务以及代理动作与字段规则各有对应文件。 |
| [internal/nums](internal/nums/) | 定义审计快照用到的会员、代理、活动、任务、角色和站点等数值枚举。公共目标类型复用 `common/audit`。 |
| [internal/dbpool](internal/dbpool/)、[internal/mongomodel](internal/mongomodel/)、[internal/redaction](internal/redaction/) | 分别管理 MongoDB 连接、持久化模型和事件字段脱敏。 |

## 本地运行

```sh
go run ./rpc -f rpc/etc/log_center.yaml
```

示例配置已开启 `Reporting.Enabled` 和 `AuditQuery.Enabled`，并使用 `Ingest.Mode: memory`。运行前准备 Etcd 凭据及 MongoDB、Doris 连接。MongoDB 优先使用 Etcd 的 `mongo_uri`，也可在本地通过 `Ingest.MongoURI` 配置。仅启用查询时使用 MongoDB 即可。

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

本地示例使用内存队列。部署为 Kafka 模式时，可按以下方式配置本站 Topic 和消费组，并通过 Etcd 提供上报凭据。

```yaml
Reporting:
  Enabled: true
Ingest:
  Mode: kafka
  Kafka:
    Brokers:
      - kafka:9092
    Topic: log-center.audit-events.site-a
    GroupID: log-center.site-a
```

本地示例监听回环地址，业务服务通过同一网络命名空间连接。请求的 `source` 必须在服务端 Etcd 的 `reporters` 中登记，配置了 `site_code` 时上报站点必须匹配。预分配签名密钥至少 32 字节，由 Log Center 持有。Kafka 模式启动时复用已有 Topic，缺失时按集群默认分区数和副本数创建。

Log Center RPC 在进程启动时读取 Etcd 凭据。调整 `reporters` 或 `site_code` 后，重启对应实例以加载新配置。目录上报可直接通过 `catalog_id` 或 `action_key` 提交。以下步骤适用于需要预分配事件 ID 的调用方。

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

启用上报时，RPC 启动阶段会初始化 MongoDB 审计目录索引，并从 [default_entries.json](internal/catalog/default_entries.json) 补齐缺失条目。已有 `source` 与 `action_key` 组合继续使用数据库中的 ID 和配置。新增 API 审计动作的字段规则见 [后台审计 SDK 指南](../project-resources/docs/backend-audit-sdk-guide.md)。

1. RPC 校验上报范围，把事件送入进程内有界队列或本站 Kafka Topic。
2. 消费者解析目录并写入 MongoDB 的 `audit_events`。事件首写成功后即可查询。Kafka 模式在持久化后提交 offset。
3. 同一 RPC 进程中的 Doris 补写任务从 MongoDB 读取待写事件，写入 Doris 的 `audit_events` 和 `api_events`。两张表均写入成功后，才在 MongoDB 标记完成。

## Go 业务 SDK

后台业务可通过 `common/audit` 上报登录或操作结果，Log Center SDK 实现了 `audit.Reporter`。调用示例见 [后台审计 SDK 指南](../project-resources/docs/backend-audit-sdk-guide.md)。

常规上报可以直接使用 `Start` 和 `Done`。`err` 为业务函数的命名返回值，`Done` 在函数退出时读取它以判定结果。目标或快照在业务执行后才确定时，用 `defer func() { op.Done(ctx, &err, targetID, afterData) }()`。SDK 计算耗时，上报失败只记录 WARN。

```go
op := audit.Start(ctx, "member.remark.update", sdk.StartOptions{TargetType: "member"})
defer func() {
    op.Done(ctx, &err, memberCode, map[string]any{"remark": savedRemark})
}()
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

before, after, businessErr := updateMemberRemark(ctx, memberCode, remark)
outcome := sdk.Success
if businessErr != nil {
    outcome = sdk.Failed
}
pending, err := operation.Prepare(ctx, sdk.Result{
    ActionKey: "member.remark.update",
    Target: sdk.Target{Type: "member", ID: memberCode},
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

列表和详情都可用 `operatorCode` 精确匹配站点，并兼容旧参数 `siteCode`。查询范围受当前 RPC 连接的 MongoDB 和调用方权限共同限制。分站查询限定在登录身份所属站点。

列表支持按时间、站点、操作人、目标、模块、动作和结果等字段筛选，条件取交集。时间使用 RFC3339，精度最多毫秒，范围为 `[from,to)`。省略起止时间时，默认查北京时间当月及前两个自然月，截止到请求时刻。分页从 `page=1` 开始，默认 `pageSize=20`，最大 100。列表返回 `items`、`page`、`pageSize`、`hasMore`。列表、详情和 SDK 回执中的 `eventId` 均为 JSON 字符串。

查询 RPC 地址和 MongoDB 连接配置见 [部署配置](deploy/README.md)。查询接口见 [Log Center API](../project-resources/docs/log-center-api.md)。全部测试运行 `go test ./...`。

## 目录快照和补充信息

消费者绑定目录时保存当时的动作名称，查询从事件记录返回 `actionName`。早期记录可能缺少该字段。历史事件需写入 MongoDB 后才可通过审计 API 查询。初始化空的 Doris 数据库时使用 [Doris 建表脚本](internal/ingest/bootstrap_doris.sql)。

可以通过 `Ingest.EnrichmentFile` 为旧事件补充动作分类和 IP 归属。示例配置如下。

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

`actions` 按动作键或描述键匹配分类。IP 匹配采用最长 CIDR 前缀，设备和浏览器识别使用 User-Agent。
