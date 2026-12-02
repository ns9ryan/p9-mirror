# Log Center 全链路

```mermaid
flowchart LR
    Request["后台写请求"] --> Admin["API 验权后从本服务 Catalog 取分类"]
    Admin -->|"gRPC metadata + 已验证身份"| CRM["业务 RPC 显式开始审计"]
    CRM --> Tx["写事务内采集前后快照"]
    Tx -->|"业务返回结果 + 实际目标"| SDK
    subgraph Report["业务上报 · gRPC"]
        SDK["总站 / 分站业务<br/>SDK 收集身份、站点、Trace ID、IP 和耗时<br/>读取 API 分类，汇总目标、快照和结果"]
        Reserve["ReserveEventIds<br/>验证服务身份和来源，生成 eventId、traceId 和 ticket"]
        Send["ReportEvent / BatchReportEvents<br/>验证服务身份、来源、站点和 ticket，递归清洗敏感数据"]
        Ack["返回 eventId、traceId 和 accepted"]
        SDK -->|"来源和预分配数量"| Reserve
        Reserve -->|"保存预分配凭证"| SDK
        SDK -->|"携带原凭证上报"| Send
        Ack -->|"未确认或响应丢失，复用原事件重试"| SDK
    end

    Kafka["Kafka<br/>log-center.audit-events.v1"]
    Send -->|"同步发布，等待 acks=all"| Kafka
    Kafka -->|"Broker 确认后 accepted=true"| Ack

    subgraph Consume["独立消费与入库"]
        PGWorker["PG 消费者<br/>OPERATION / LOGIN"]
        DorisWorker["Doris 消费者<br/>OPERATION / LOGIN / BEHAVIOR"]
        PG["PostgreSQL · log_center.public.audit_events<br/>普通表，event_id 主键去重"]
        Doris["Doris · ns9_statistics.audit_events<br/>UTC 月分区，event_id / operator_code Hash 分桶<br/>按 event_id、operator_code、event_time 幂等"]
        PGWorker -->|"事务批量写入"| PG
        DorisWorker -->|"严格模式批量导入"| Doris
        PG -->|"提交成功"| PGWorker
        Doris -->|"导入确认"| DorisWorker
    end

    Kafka -->|"组 log-center-postgres-v1"| PGWorker
    Kafka -->|"组 log-center-doris-v1"| DorisWorker
    PGWorker -->|"入库成功后提交 Offset"| Kafka
    DorisWorker -->|"入库成功后提交 Offset"| Kafka

    subgraph Read["日志查询 · HTTP"]
        Caller["curl / Postman / 管理端"]
        API["总站或分站 Core API<br/>校验查询权限和站点范围"]
        Caller -->|"HTTP + 各自的登录 Token"| API
        API -->|"返回结果，eventId 为字符串"| Caller
    end
    API -->|"查询服务身份和站点范围"| RPC["Log Center 查询 RPC"]
    RPC -->|"列表优先查 PostgreSQL"| PG
    RPC -->|"列表无匹配或查询详情"| Doris
```

- **上报入口**默认监听 `127.0.0.1:19089`。各服务使用独立凭证从本机回环地址上报。预分配签名密钥由 RPC 服务端持有，用来生成和校验 `ticket`。`accepted=true` 表示 Kafka 已确认，入库进度由各消费者组单独推进。
- **消费失败**时保留当前批次并重试。重启会从已提交的 Offset 继续，重复投递由各数据库的唯一键去重。无效消息会记录分区和 Offset，并阻止当前批次推进。
- **列表入口**为 总站或分站 Core API 的 `GET /core/log/audit/events`。Core 校验登录身份和接口权限，使用独立服务凭据将查询范围传给 Log Center RPC。列表优先查 PostgreSQL，完整筛选无结果时查 Doris。详情入口使用同样的身份校验和独立的接口权限。


## 后台会员写操作

1. `operator-admin-api` 调用 Core 校验 token 和路由权限。显式接入审计的写接口通过 `ForwardRequestClassification` 查自己的 Catalog，将分类合并到已有 gRPC metadata。
2. 以修改联系方式为例，API 根据路由生成 `member.contact.update`，读取 `api.memberUpdateContact` 作为词条 key，并从会员一级菜单解析 `MemberManage`。CRM 从 incoming metadata 取这三项，从可信身份上下文取操作人、站点和客户端 IP。
3. CRM 通过 `audit.Start` 创建事务可读的快照容器。DAO 在写事务内读取旧值并采集前快照，记录实际写入的值作为后快照。CRM 在返回时以 `DoneTarget` 提交结果、目标类型和 ID。修改联系方式的目标类型复用 `member.Label`，目标 ID 来自会员 ID。
4. SDK 预分配事件 ID，使用同一预分配凭证上报和重试。`descriptionKey` 随 `fields.audit.descriptionKey` 进入 Kafka，两个消费者提取后写入各自的 `audit_events.description_key`。历史事件没有词条 key 时该列可为空。
5. Log Center 查询 RPC 返回原始 `descriptionKey`、目标和快照。Core 将词条翻译为 `actionLabel`、仅在列表按快照生成 `changeDescription` 是后续查询展示工作。当前查询链路已透传 `descriptionKey`。

当前覆盖 22 个后台会员写接口。缺少上游动作分类的 CRM 调用跳过这条审计链路。调用代码见 [Go 业务 SDK](../../log-center/README.md#go-业务-sdk)，接口范围见 [审计接口清单](../../log-center/audit-endpoints.md)。
