# Log Center 上报与查询流程

总站和各分站分别部署 Log Center RPC，各自连接本站 MongoDB。Kafka 集群可以共用，每站使用独立的 Topic 和消费组。Doris 可共用，按 `operator_code` 区分站点。Core API 通过本站 RPC 查询，查询范围受调用者权限和当前实例连接的数据库共同限制。

```mermaid
flowchart LR
    SDK["业务服务 / 审计 SDK"] --> RPC["本站 Log Center RPC 上报入口"]
    RPC --> Queue["本站 Kafka Topic 或进程内队列"]
    Queue --> Worker["摄取消费者"]
    Catalog[("api_event_catalog")] --> Worker
    Worker --> Mongo[("本站 MongoDB · audit_events")]
    Worker -->|"Kafka 模式下记录永久拒绝原因"| Reject[("ingest_rejections")]
    Worker -->|"持久化后提交 Kafka offset"| Queue
    Mongo -->|"按 ID 读取待写快照"| Replay["Doris 补写任务"]
    Replay --> Doris[("Doris · audit_events 和 api_events")]
    Replay -->|"两表写完后标记完成"| Mongo
    Core["Core API · 登录和路由鉴权"] --> Query["本站 Log Center 查询 RPC"]
    Query --> Mongo
```

## 从上报到可查询

1. **接收请求**。业务服务通过 `LogCenterRpc` 调用 `ReportEvent` 或 `BatchReportEvents`。RPC 校验来源、站点和事件内容，验证预分配凭证或为目录事件分配 ID。内存队列接收或 Kafka 确认后返回 `accepted=true`。此时事件可能尚不可查。
2. **解析目录**。启用上报时，RPC 初始化本站 `api_event_catalog` 索引并补齐默认目录。消费者按目录 ID 或来源与动作键查找缓存及 MongoDB，核对启用状态、来源、事件类型和动作，补充分类并应用目标规则。目录不匹配会产生 `catalog_mismatch`。
3. **保存事件**。以事件 ID 为 MongoDB 主键，首次写入后即可查询。同 ID 同指纹重放沿用原记录和补写进度，同 ID 不同指纹记为 `event_id_conflict`。Kafka 模式按 Topic、分区和 offset 保存永久拒绝原因，批次持久化后才提交 offset。内存模式没有 Kafka 拒绝记录和 offset，进程退出可能丢失尚未落库的消息。
4. **补写 Doris**。RPC 进程内另一个任务按 `_id` 升序批量读取 `doris_written=false` 的事件，从 `event_json` 还原快照。先写审计表，再写明细表，两表均成功后更新 MongoDB。失败时保留待写状态并退避重试，已入库事件仍可查询。
5. **查询**。Core 校验身份和路由权限，将调用者范围传给 `ListEvents` 或 `GetEvent`。内部汇总使用 `SummarizeEvents`。三者均读取本站 MongoDB。列表默认查北京时间当月及前两个月至请求时刻，详情按 ID 查询，不套用列表默认时间窗口。

排查已接收但查不到的事件时，先核对 RPC 所属站点、查询权限和时间窗口，再核对消费进度及 Kafka 拒绝记录。若 MongoDB 已有事件而 Doris 缺失，检查补写状态和两张表的写入错误。

## MongoDB 写入与查询

应用使用 Go MongoDB Driver，下面用 mongosh 展示等价操作。示例变量由程序传入。

```javascript
// 首写。eventDoc 包含 _id、fingerprint、source、event_json、detail、ingested_at。
db.audit_events.findOneAndUpdate(
  { _id: eventId },
  { $setOnInsert: { ...eventDoc, doris_written: false } },
  { upsert: true, returnDocument: "after" }
)

// Doris 两表写完后标记完成。
db.audit_events.updateMany(
  { _id: { $in: eventIds } },
  { $set: { doris_written: true } }
)
```

```javascript
// 分站列表，时间范围含 from、不含 to。多取一条判断 hasMore。
db.audit_events.find({
  "detail.operator_code": operatorCode,
  "detail.occurred_at": { $gte: from, $lt: to }
}).sort({ "detail.occurred_at": -1, _id: -1 })
  .skip((page - 1) * pageSize).limit(pageSize + 1)

// 分站详情。
db.audit_events.find({ _id: eventId, "detail.operator_code": operatorCode }).limit(1)

// 按行为动作汇总。
db.audit_events.aggregate([
  { $match: {
    "detail.event_type": "BEHAVIOR",
    "detail.action_key": { $gt: "" },
    "detail.operator_code": operatorCode,
    "detail.occurred_at": { $gte: from, $lt: to }
  } },
  { $group: { _id: "$detail.action_key", count: { $sum: 1 } } }
])
```

## Doris 写入 SQL

应用按批为每张表执行一次多行 `INSERT`。下面只展示每张表的一组占位符。两表均以 `event_id, operator_code, event_time` 为唯一键。

```sql
INSERT INTO audit_events (
  event_id, operator_code, event_time, event_type, source, trace_id,
  outcome, payload, before_snapshot, after_snapshot, menu_code, module_code, action_key
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

INSERT INTO api_events (
  event_id, operator_code, event_time, event_type, trace_id, outcome,
  actor_id, actor_account, actor_type, action_key, description_key, menu_code,
  module_code, target_type, target_id, account, subject_type, login_type,
  client_ip, location, device_type, udid, session_id, catalog_id, action_name, fail_reason
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);
```

## Doris 查询 SQL

下面用于下游查询或核对数据。Core API 的查询走 MongoDB。

```sql
SELECT event_id, event_time, event_type, action_key, outcome
FROM audit_events
WHERE operator_code = ? AND event_time >= ? AND event_time < ?
ORDER BY event_time DESC, event_id DESC
LIMIT ?;

SELECT event_id, event_time, account, actor_id, action_key, target_id
FROM api_events
WHERE event_id = ? AND operator_code = ? AND event_time = ?;
```

[查询接口](log-center-api.md) · [部署与排查](../../log-center/deploy/README.md)

