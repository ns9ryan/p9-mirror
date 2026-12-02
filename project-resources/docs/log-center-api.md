# Log Center API

## 三类审计事件

下面区分业务接口的请求与响应、SDK 的上报参数，以及日志查询返回的事件字段。`LOGIN` 和 `OPERATION` 已接入。`BEHAVIOR` 的示例是现有接口的候选接入点。

| 类型 | 业务入口 | 业务入参 | 业务成功返回 |
| --- | --- | --- | --- |
| `LOGIN` 登录日志 | Core `POST /core/login` | JSON `username`、`password`，可选 `operator_code` | `token`（`access_token`、`refresh_token`、`expire`、`refresh_expire`）和 `user` |
| `OPERATION` 操作日志 | 后台 `POST /member/create`，由 operator-crm 执行 | JSON `account`、`password`、`agent_id`，可选 `nickname`、`remark` | HTTP 业务数据为 `id`、`code`，CRM 内部 RPC 另返回 `member_global_id` |
| `BEHAVIOR` 行为日志（候选） | operator-admin-api `GET /member/detail?member_id=10001` | 查询参数 `member_id`，使用已登录的后台身份 | `GetMemberDetailResponse`，包括 `id`、`code`、`nickname` 等会员资料 |

会员详情查询只读，适合记录管理员查看过哪个会员。候选上报点在 operator-admin-api 完成鉴权并拿到查询结果之后，以便记录真实操作人、站点和结果。当前该入口未上报 `BEHAVIOR`。

### SDK 上报入参和查询返参

| 类型 | SDK 上报入参 | 查询返回的类型专属字段 |
| --- | --- | --- |
| `LOGIN` | 来源 `core`，`EventType: LOGIN`，`ActionKey: core.login`，结果 `SUCCESS` 或 `FAILED`。目标 `admin_user`，ID 取查到的用户 ID，查不到时用 `unknown`。查到分站用户时记录其站点，无站点时归入 `PLATFORM`。 | `eventType: LOGIN`、`source: core`、`actionKey: core.login`、`status`、`actorId`、`target`。当前没有菜单、模块和前后快照。 |
| `OPERATION` | 来源 `operator-crm`，SDK 默认事件类型为 `OPERATION`。后台 API 从本服务 Catalog 获取 `member.create`、`MemberManage` 和 `api.memberCreate` 并随 RPC 透传。目标类型为 `member`，成功使用新会员 ID，失败时使用 `uncreated`。 | `eventType`、`source`、`actionKey`、`moduleCode`、`descriptionKey`、`status`、`actorId`、`target`。成功时 `after_snapshot` 包含字符串形式的 `member_id`、`member_code` 和 `agent_id`。 |
| `BEHAVIOR`（拟定） | 来源 `operator-admin-api`，显式设置 `EventType: BEHAVIOR`，建议 `ActionKey: member.detail.view`，目标为 `member` 和请求中的 `member_id`，结果按查询成功或失败填写。操作人及站点取已验证的后台身份。 | 预期返回 `eventType: BEHAVIOR`、`source: operator-admin-api`、`actionKey: member.detail.view`、`status`、`actorId`、`target`。不存会员详情快照。 |

三类事件共用一套 RPC 协议。预分配传 `source`、`count` 和可选 `traceId`，返回 `eventId`、`traceId`、`ticket`。上报传原预分配凭证，以及 `source`、`eventType`、`outcome`、`occurredAtUnixMs`、`siteCode`、`fields` 和可选的 `before_snapshot`、`after_snapshot`。SDK 从可信上下文组装操作人、站点、IP 等字段。密码、登录令牌和会员详情响应不进入这些快照。gRPC 字段编号沿用原值，Kafka 消费者兼容历史消息的快照字段。

三类上报回执均为 `eventId`、`traceId`、`accepted`。`accepted: true` 表示 Kafka 已确认，查询结果需等消费者入库后才可见。查询返回的 `eventId` 为字符串，使用 `eventType=LOGIN|OPERATION|BEHAVIOR` 选择类型。PostgreSQL 保存 `LOGIN` 和 `OPERATION`，Doris 保存这两类事件及 `BEHAVIOR`。

## 存储字段

两边的表名统一为 `audit_events`，分别是 PostgreSQL 的 `public.audit_events` 和 Doris 的 `ns9_statistics.audit_events`。

| 旧存储列 | 当前存储列 | 接口字段 |
| --- | --- | --- |
| `fields` | `payload` | 上报仍使用 `fields`。查询会从 `payload.audit` 提取 `realm`、`actorId`、`target` 等字段。 |
| `before_data` | `before_snapshot` | 上报和查询使用 `before_snapshot`。 |
| `after_data` | `after_snapshot` | 上报和查询使用 `after_snapshot`。 |
| | `description_key` | API Catalog 的词条 key。上报放在 `fields.audit.descriptionKey`，查询返回 `descriptionKey`。缺失时允许为空。 |
| `operator_code` | `operator_code` | 两边均为 `NOT NULL`，无站点时存空字符串 `''`，查询返回 `siteCode: ""`。 |
|  | `deleted_at` | PostgreSQL 专用，类型为 `timestamptz`。为空表示未删除。 |

`payload` 和前后快照在 PostgreSQL 中使用 `JSONB`，在 Doris 中以 JSON 文本存储。分类字段优先读取 `menu_code`、`module_code` 和 `action_key`；列值为空时，回退到 `payload.audit` 中的对应字段。

## 查询日志列表

- HTTP `GET /core/log/audit/events`，使用当前总站或分站 Core API 的地址。
- 发送当前后台的 `Authorization: Bearer <access_token>`。Core 验证登录身份和路由权限，分站范围来自已验证的用户身份。

### 查询参数

参数均可选，多个筛选条件同时生效。

| 参数 | 说明 |
| --- | --- |
| `realm` | `PLATFORM` 查站点编码为空的记录，`OPERATOR` 查站点编码非空的记录。总站省略时可查两类，分站仅支持 `OPERATOR` 或省略。 |
| `siteCode` | 精确匹配分站编码。总站省略时可跨站查询，分站省略时限定为登录用户所属站点。 |
| `eventType` | `OPERATION`、`LOGIN`、`BEHAVIOR`。 |
| `menuCode` | 精确匹配菜单编码，例如 `MemberManageList`。 |
| `moduleCode` | 精确匹配模块编码，例如 `MemberManage`。 |
| `actionKey` | 精确匹配动作，例如 `member.create` 或 `core.login`。 |
| `from` | 起始时间，包含。RFC 3339 格式，精度最高为毫秒。 |
| `to` | 结束时间，不包含。格式同 `from`，同时传入时须晚于 `from`。 |
| `status` | `SUCCESS`、`FAILED`、`UNKNOWN`。 |
| `eventId` | 正整数事件 ID。前端使用字符串传递，避免 64 位整数精度丢失。 |
| `traceId` | 32 位十六进制 Trace ID。 |
| `actorId` | 精确匹配操作人 ID。 |
| `targetId` | 精确匹配目标 ID。 |
| `page` | 从 1 开始，默认 1，最大 10000。 |
| `pageSize` | 默认 20，范围 1 至 100。 |

```http
GET /core/log/audit/events?realm=OPERATOR&siteCode=site-a&eventType=OPERATION&moduleCode=MemberManage&actionKey=member.create&from=2026-11-01T00:00:00Z&to=2026-12-01T00:00:00Z&page=1&pageSize=20
Authorization: Bearer <access_token>
```

### 返回结果

Core API 成功响应为 `{ "code": 0, "msg": "...", "data": ... }`，以下为 `data` 示例。

```json
{
  "items": [
    {
      "eventId": "731985112688803840",
      "siteCode": "site-a",
      "realm": "OPERATOR",
      "eventType": "OPERATION",
      "traceId": "56fff0805907f24310ce5e1eb9c90aa6",
      "source": "operator-crm",
      "status": "SUCCESS",
      "eventTime": "2026-11-25T02:54:43.133Z",
      "actorId": "42",
      "moduleCode": "MemberManage",
      "actionKey": "member.create",
      "descriptionKey": "api.memberCreate",
      "durationMs": 18,
      "target": { "type": "member", "id": "10001" },
      "after_snapshot": { "member_id": "10001", "member_code": "123456789012", "agent_id": "42" }
    }
  ],
  "page": 1,
  "pageSize": 20,
  "hasMore": false
}
```

结果按事件时间和事件 ID 倒序排列。事件可能带有 `descriptionKey`、`ip`、`before_snapshot` 和 `after_snapshot`。Core 根据词条 key 生成 `actionLabel`、仅在列表生成中文 `changeDescription` 尚待接入。没有匹配记录时返回空的 `items` 数组。历史事件可能缺少菜单、模块和动作分类，筛选分类时也会检查已保存的 SDK 审计字段。

列表优先查 PostgreSQL 的 `public.audit_events`，其中只查询 `deleted_at IS NULL` 的记录。完整筛选在 PostgreSQL 没有匹配时，使用相同条件查 Doris 的 `ns9_statistics.audit_events`。PostgreSQL 有匹配但指定页超出范围时返回空页。PostgreSQL 查询失败时返回错误。一次列表查询的数据来自同一个库。软删除只影响 PostgreSQL，回退到 Doris 的列表仍可能返回对应副本。查不到账号且没有站点编码的登录事件归入 `PLATFORM` 筛选范围。

| HTTP 状态 | 含义 |
| --- | --- |
| `200` | 查询成功，包含空结果。 |
| `400` | 筛选参数非法。 |
| `401` | 登录凭据无效。 |
| `403` | 缺少查询权限或超出站点范围。 |
| `500` | 查询执行失败。 |
| `503` | 查询功能未启用。 |

## 查询事件详情

`GET /core/log/audit/events/{eventId}` 使用相同的 Core 登录凭据和独立的详情路由权限，查询 Doris，返回字段同列表项。PostgreSQL 的 `deleted_at` 不影响此接口。可选 `siteCode` 用来精确匹配站点。总站省略时可跨站查询，分站省略时限定为登录用户所属站点。找不到匹配的事件时返回 `404`。

## 配置

Core API 通过 `LogCenterQuery.Rpc` 连接 Log Center RPC，默认示例地址为 `127.0.0.1:19089`。总站和分站分别读取 `/log-center/secrets-core-platform-query`、`/log-center/secrets-core-operator-query` 的 `query_token`。在 Log Center RPC 的 Etcd 文档内配置对应的 `platform_query_token`、`operator_query_token` 和两个只读 DSN。Core 权限目录分别注册列表和详情路径，按角色授权。两张审计表均需具备 `operator_code`、`menu_code`、`module_code` 、`action_key` 和 `description_key`。

## SDK 上报鉴权

`ReserveEventIds`、`ReportEvent` 和 `BatchReportEvents` 使用各业务服务自己的 gRPC 身份。Log Center RPC YAML 的 `Reporters.<服务名>.Token` 与调用方 YAML 的 `LogCenterRpc.Token` 填相同明文值。`LogCenterRpc.App`、SDK 的 `source` 和服务端 `Reporters` 键使用同一服务名。可在服务端配置 `SiteCode`，将该身份的写入限定到一个站点。

RPC 启用上报时监听回环地址，调用方需要共享网络命名空间。未提供凭证或凭证错误返回 `Unauthenticated`。来源或站点超出授权范围返回 `PermissionDenied`。业务用户身份由 SDK 作为事件数据上报。重试继续携带原事件凭证 `ticket`，由 Log Center 的 `Reporting.SigningKey` 校验。

部署示例见 [Log Center 部署说明](../../log-center/deploy/README.md)。
