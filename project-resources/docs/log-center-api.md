# Log Center API

## 日志分类

列表用 `moduleCode` 选择业务模块，用 `eventType` 区分登录、操作和行为事件。省略 `eventType` 时，同一模块下的各类事件都可返回。

| `moduleCode` | 分类 | 登录 `LOGIN` | 操作 `OPERATION` |
| --- | --- | --- | --- |
| `system` | 系统 | 总站和分站管理员登录 `admin.login` | 用户及密码重置、角色和权限、菜单、API、翻译词条和语言管理、分站设置、活动管理和任务管理 |
| `member` | 会员 | 当前目录没有会员登录动作 | 创建和批量创建、导出、资料和联系方式、验证码发送、登录密码重置、认证错误次数重置、状态和限制、层级、VIP |
| `agent` | 代理 | 代理登录 `agent.login` | 创建和删除、申请与审批、代理资料、状态和出款限制、占成、备注、等级和配置、登录及提现密码变更 |

管理员登录来源为 `platform-core-rpc` 或 `operator-core-rpc`。代理登录和会员、代理操作的来源为 `operator-crm`。分站设置操作的来源为 `operator-base`。这些来源在响应中通过 `service` 返回。当前完整目录见 [默认审计目录](../../log-center/internal/catalog/default_entries.json)，操作路由见 [审计接口清单](audit-endpoints.md)，文案和快照见 [审计 SDK 指南](backend-audit-sdk-guide.md)。

### 常用会员操作

Log Center 支持 `LOGIN`、`OPERATION` 和 `BEHAVIOR`。以下接口已由 operator-crm 上报 `OPERATION`，HTTP 路由由管理端提供。

| HTTP 接口 | `actionKey` | 审计内容 |
| --- | --- | --- |
| `POST /member/create` | `member.create` | 新会员编码。后快照含 `memberId`、`memberCode`、`agentId`。 |
| `POST /member/batch/create` | `member.batch.create` | 实际创建数量。 |
| `POST /member/export/v2` | `member.export` | CRM 数据流成功完成时的实际导出数量。 |
| `POST /member/status/update` | `member.status.update` | 会员状态及其业务文案。 |
| `POST /member/contact/update` | `member.contact.update` | 昵称、头像、头像框以及可解密的手机号和邮箱的前后值。真实姓名和证件号码只记录设置状态和实际变更字段。 |
| `POST /member/remark/update` | `member.remark.update` | 备注前后值。 |
| `POST /member/chat/update` | `member.chat.update` | 禁言开关。 |
| `POST /member/betting/update` | `member.betting.update` | 禁止投注开关。 |
| `POST /member/withdrawal/update` | `member.withdrawal.update` | 禁止提款开关。 |
| `POST /member/password/reset` | `member.password.reset` | 重置会员登录密码，不记录密码内容。 |
| `POST /member/auth/errors/reset` | `member.auth.errors.reset` | 认证错误次数。原计数为 0 时，描述仍显示重置操作。 |
| `POST /member/level/auto/update` | `member.level.auto.update` | 自动层级 ID。 |
| `POST /member/level/fixed/update` | `member.level.fixed.update` | 固定层级 ID 集合。 |
| `POST /member/vip/level/create` | `member.vip.level.create` | 创建的 VIP 等级编号。 |
| `POST /member/contact/binding-codes/send` | `member.contact.binding-codes.send` | 发送联系方式验证码的结果。 |

新写入的单会员操作使用 `target.type = "member"`，`target.id` 为会员编码。历史记录可能仍存会员数据库 ID。批量创建和导出按数量展示，VIP 等级创建使用等级目标。

### 活动和任务操作

活动和任务操作由 `operator-activity` RPC 上报。查询使用 `eventType=OPERATION`，并按 `moduleCode=system` 筛选。可叠加 `actionKey` 精确定位接口。动作键、目标类型和快照见 [审计 SDK 指南](backend-audit-sdk-guide.md#活动和任务操作审计)。

| 接口 | 动作键 | 成功文案例 |
| --- | --- | --- |
| `POST /activity/create` | `activity.create` | alice 创建了活动-42，名称为周末签到。 |
| `POST /activity/order/claim` | `activity.order.claim` | alice 为会员-100086 提交了活动订单-A1001 的奖励领取请求，所属活动为活动-42（周末签到）。 |
| `POST /task/reward/update-status` | `task.reward.status.update` | 任务奖励订单-T1001 的状态被 alice 由待领取修改为待派发。 |

创建事件的名称来自 `after_snapshot.name`。领取事件按订单号筛选，`after_snapshot` 保存会员编码、活动 ID 和可取得的活动名称。没有活动名称时文案使用活动 ID。事件成功表示领取请求已提交，奖励处理结果由活动订单状态体现。

活动编辑、任务配置更新和任务全局配置更新的 `before_snapshot.settings` 与 `after_snapshot.settings` 记录保存前后的配置。列表和详情的 `changeDescription` 按实际变动生成中文字段名、旧值和新值，每项以「。」结束。例如「活动-42 的签到配置的周期天数被 alice 由7修改为15。活动-42 的签到配置的强制重置日被 alice 由0修改为5。」历史任务事件的顶层快照也支持展示。

活动编辑快照保存枚举原值。查询文案把活动状态、参与模式、循环模式、奖励派发、限制项等枚举转换为业务名称。参与限制、领取限制和允许参与的客户端为空时显示「未设置」，多个选项用「、」连接。枚举取值见 [活动 API 枚举说明](activity-admin-api.md#十九枚举说明)。

## SDK 上报

业务服务通过 `LogCenterRpc` 连接本站 [LogCenter gRPC 服务](../../log-center/rpc/log_center.proto)。SDK 从可信上下文提取操作人和站点。密码、登录令牌和验证码内容不得写入快照。下表使用 proto 字段名，HTTP 查询字段见下文。

| 方法 | 请求与回执 |
| --- | --- |
| `ReserveEventIds` | 提交 `source`、`count`（1 至 100）和可选的 `trace_id`。每个 `reservation` 包含 `event_id`、`trace_id` 和 `ticket`。 |
| `ReportEvent` | 提交一条事件，返回 `event_id`、`trace_id`、`accepted`。单条投递未获确认可返回 `Unavailable`。 |
| `BatchReportEvents` | `events` 包含 1 至 100 条同来源事件。投递前逐条校验，参数错误或批内事件 ID 重复会拒绝整批。成功返回时按请求顺序检查 `results[i].accepted`，Kafka 可能部分成功。 |

每条事件填写 `source`、`event_type`（`LOGIN`、`OPERATION`、`BEHAVIOR`）、`outcome`（`SUCCESS`、`FAILED`、`UNKNOWN`）及正整数毫秒时间戳 `occurred_at_unix_ms`。分站填写 `site_code`。`fields` 及可选的 `before_snapshot`、`after_snapshot` 使用 JSON 字节，三者合计最多 64 KiB。

- **目录事件**可传 `action_key` 或正整数 `catalog_id`，可附 `description_key`。省略 `reservation` 时由服务端分配 ID，可传 `trace_id`。消费者异步核对目录，投递成功后仍可能被拒绝。
- **预分配事件**携带同一来源申请的完整 `reservation`。没有目录引用时必须预分配。重试时复用原凭证和原事件内容。同一 ID 对应不同消息指纹会产生冲突。无凭证的目录事件重新提交时可能获得新 ID，仅复用 `trace_id` 无法去重。

`accepted=true` 表示内存队列已接收或 Kafka 已确认。查询需等待 MongoDB 入库，Doris 补写进度不影响查询。详见[上报与查询流程](log-center-flow.md)。

## 存储字段

审计查询使用 MongoDB 的 `audit_events` 集合。规范化事件以 BSON Binary 保存到 `event_json`，顶层 `_id` 为事件 ID，`source` 为来源，`detail` 保存查询明细，`doris_written` 记录补写状态。Doris 接收同一事件的审计记录和明细。

| 字段 | 用途 |
| --- | --- |
| `payload` | 上报使用 `fields`。查询从事件原文的 `payload.audit` 提取 `realm`、`actorId`、`target` 等字段。 |
| `before_snapshot`、`after_snapshot` | 操作前后快照。 |
| `source` | 上报来源，HTTP 查询返回 `service`。 |
| `operator_code` | 站点编码，无站点时使用空字符串，HTTP 查询返回 `operatorCode`。 |

## 查询日志列表

- HTTP `GET /core/log/audit/events`，使用当前总站或分站 Core API 的地址。
- 发送当前后台的 `Authorization: Bearer <access_token>`。Core 验证登录身份和路由权限，分站范围来自已验证的用户身份。

### 查询参数

参数均可选，多个筛选条件同时生效。`actorAccount` 和 `target.type` 是响应字段，当前列表不支持按 `actorAccount` 或 `targetType` 筛选。

| 参数 | 说明 |
| --- | --- |
| `realm` | `PLATFORM` 筛选站点编码为空的记录，`OPERATOR` 筛选站点编码非空的记录。`AGENT` 筛选代理身份事件，兼容部分早期标记为 `OPERATOR` 的代理事件。`MEMBER` 筛选标记为会员身份的事件。分站查询始终限定为当前站点，且不能筛选 `PLATFORM`。按业务模块筛选时使用 `moduleCode`。 |
| `operatorCode` | 精确匹配分站编码。总站省略时不附加站点条件，仅查询本站 RPC 连接的数据库，不会跨库聚合，分站省略时限定为登录用户所属站点。兼容旧参数 `siteCode`，两者同时提供时值须一致。 |
| `eventType` | `OPERATION`、`LOGIN`、`BEHAVIOR`。 |
| `menuCode` | 精确匹配菜单编码，例如 `MemberManageList`。 |
| `moduleCode` | 精确匹配模块编码。常用值为 `system`、`member`、`agent`。省略时查询权限范围内的所有模块。 |
| `actionKey` | 精确匹配目录动作，例如 `admin.login`、`member.create` 或 `agent.withdraw-password.reset`。 |
| `catalogId` | 正整数目录 ID。前端使用字符串避免精度丢失。 |
| `account` | 登录账号。省略 `eventType` 时自动限定为 `LOGIN`，与其他事件类型同时提供会报错。 |
| `clientIp` | 精确匹配客户端 IP，支持 IPv4、IPv6。 |
| `udid` | 精确匹配设备标识。 |
| `from` | 起始时间，包含。RFC 3339 格式，精度最高为毫秒。 |
| `to` | 结束时间，不包含。格式同 `from`，同时传入时须晚于 `from`。 |
| `status` | `SUCCESS`、`FAILED`、`UNKNOWN`。 |
| `eventId` | 正整数事件 ID。前端使用字符串传递，避免 64 位整数精度丢失。 |
| `traceId` | 32 位十六进制 Trace ID。 |
| `actorId` | 精确匹配操作人 ID。 |
| `targetId` | 精确匹配保存的 `target.id`。新会员日志传会员编码，新单代理操作日志传代理账号（agent_user.account）。按数据库 ID 保存的历史日志传原 ID。 |
| `page` | 从 1 开始，默认 1，最大 10000。 |
| `pageSize` | 默认 20，范围 1 至 100。 |

```http
GET /core/log/audit/events?moduleCode=system&eventType=LOGIN&actionKey=admin.login
Authorization: Bearer <access_token>
GET /core/log/audit/events?moduleCode=member&eventType=OPERATION&actionKey=member.remark.update&targetId=123456789012
Authorization: Bearer <access_token>
GET /core/log/audit/events?moduleCode=agent&eventType=LOGIN&actionKey=agent.login
Authorization: Bearer <access_token>
```

### 按月查询

`from` 和 `to` 使用带时区的 RFC 3339 时间戳，支持到毫秒。查询区间为 `[from, to)`。查一个自然月时，传该月月初和下个月月初。URL 中时区的 `+` 要编码为 `%2B`。

以下请求查询北京时间 2026 年 11 月的分站会员登录日志。

```http
GET /core/log/audit/events?realm=OPERATOR&eventType=LOGIN&moduleCode=member&from=2026-11-01T00:00:00%2B08:00&to=2026-12-01T00:00:00%2B08:00
Authorization: Bearer <access_token>
```

两个时间参数都省略时，默认查询北京时间当月及前两个自然月，从最早一个月的月初到请求时刻。只传一个参数时，另一端为开放区间。翻页时保持相同的筛选条件，传入固定的 `from` 和 `to` 可以保持各页的查询时间范围一致。

### 返回结果

Core API 成功响应为 `{ "code": 0, "msg": "...", "data": ... }`，以下为 `data` 示例。

```json
{
  "items": [
    {
      "eventId": "731985112688803840",
      "operatorCode": "site-a",
      "realm": "OPERATOR",
      "eventType": "OPERATION",
      "traceId": "56fff0805907f24310ce5e1eb9c90aa6",
      "service": "operator-crm",
      "status": "SUCCESS",
      "eventTime": "2026-11-25T02:54:43.133Z",
      "actorId": "42",
      "actorAccount": "admin",
      "moduleCode": "member",
      "actionKey": "member.remark.update",
      "durationMs": 18,
      "target": { "type": "member", "id": "123456789012" },
      "before_snapshot": { "remark": "456" },
      "after_snapshot": { "remark": "789" },
      "changeDescription": "会员-123456789012 的备注被 admin 由456修改789。"
    }
  ],
  "page": 1,
  "pageSize": 20,
  "hasMore": false
}
```

结果按事件时间和事件 ID 倒序排列。无匹配记录时返回空的 `items` 数组。列表通过 `hasMore` 表示是否还有下一页。

| 可选字段 | 说明 |
| --- | --- |
| `catalogId`、`moduleCode`、`menuCode`、`actionKey`、`actionName` | 目录分类和动作名称。`catalogId` 为字符串。 |
| `actorId`、`actorAccount`、`actorType` | 操作人身份。 |
| `target`、`before_snapshot`、`after_snapshot` | 操作目标与前后快照。 |
| `login`、`behavior` | 登录明细或行为明细。登录账号在 `login.account` 中。 |
| `ip`、`udid`、`deviceType`、`sessionId`、`location` | 客户端和设备信息。 |
| `failReason`、`descriptionKey`、`display`、`changeDescription` | 失败原因、描述键、展示配置和生成后的变更文案。 |

通过公共审计入口新上报的失败事件在 `failReason` 中直接保存中文文案。历史记录可能保留原始错误键。

列表和详情中的归属地来自事件中已保存的 `location`。

`changeDescription` 由查询 RPC 根据成功的审计事件生成。同一事件的多个字段各生成一句，操作人优先显示账号，缺少账号时显示 `actorId`。支持的会员更新在值相同或历史快照缺失时显示操作本身。敏感字段只显示修改动作。认证错误次数是计数，可显示前后值。失败记录可通过 `status` 和 `failReason` 查看结果。

列表、详情和汇总均查询 MongoDB。空结果和越界页返回空页，查询失败时返回错误。只有已保存到 MongoDB 的事件可通过审计接口查询。

| HTTP 状态 | 含义 |
| --- | --- |
| `200` | 查询成功，包含空结果。 |
| `400` | 筛选参数非法。 |
| `401` | 登录凭据无效。 |
| `403` | 缺少查询权限或超出站点范围。 |
| `500` | 查询执行失败。 |
| `503` | 查询功能未启用。 |

## 查询事件详情

`GET /core/log/audit/events/{eventId}` 使用相同的 Core 登录凭据和独立的详情路由权限。查询 RPC 按事件 ID 和站点范围查询 MongoDB。成功返回单个事件，字段同列表项。可选 `operatorCode` 的筛选规则与列表相同，兼容旧参数 `siteCode`。找不到匹配的事件时返回 `404`。

详情不受列表默认时间窗口限制。内部 RPC 的 `GetEvent` 还可传 `event_type`，Core 详情路由仅传事件 ID、站点和调用者范围。

## 内部汇总 RPC

`SummarizeEvents` 与列表、详情共用调用者范围校验。总站传 `caller_realm=PLATFORM` 且 `caller_site_code` 为空，分站传 `OPERATOR` 和本站编码。`site_code` 指定授权范围内的目标站点。汇总必须提供正数毫秒时间戳 `from_unix_ms` 和 `to_unix_ms`，区间左闭右开，结束晚于开始，跨度最多一年。返回 `buckets`，每项包含 `key`、`outcome` 和 `count`。

| `kind` | 统计口径 |
| --- | --- |
| `AGENTS_BY_IP` | 按 IP 统计成功登录的代理数，组内按站点和代理 ID 去重。 |
| `AGENTS_BY_DEVICE` | 按 UDID 统计成功登录的代理数，去重规则同上。 |
| `LOGIN_OUTCOME_BY_DAY` | 按 UTC 日期和登录结果统计次数。 |
| `BEHAVIOR_BY_ACTION` | 按非空动作键统计行为事件数。 |

## 配置

总站和各分站分别连接本站 MongoDB。启用 `AuditQuery.Enabled` 或 `Reporting.Enabled` 时均需配置 MongoDB 连接和 `Ingest.MongoDatabase`。仅查询实例无需 Doris。启用上报还需 Etcd 凭据中的 `doris_dsn`、`signing_key`（至少 32 字节）和 `reporters`。按 `Ingest.Mode` 选择 `memory` 或 `kafka`，Kafka 模式每站独立配置 Topic 和消费组。

Core API 通过 `LogCenterRpc` 连接内部 Log Center RPC。同一 Docker 网桥可用 `log-center-rpc:19089`，共享网络命名空间可用 `127.0.0.1:19089`。Log Center RPC 从 Etcd 读取 `mongo_uri`，本地也可在 `Ingest.MongoURI` 配置。Core 权限目录分别注册列表和详情路径，按角色授权。列表筛选使用 MongoDB 审计文档的 `detail` 字段。

## SDK 上报鉴权

`ReserveEventIds`、`ReportEvent` 和 `BatchReportEvents` 使用内部 RPC。请求或 SDK 的 `source` 必须匹配服务端 Etcd 中的 `reporters` 键，可用 `site_code` 限定站点。

未登记的来源、站点不匹配及批内混用来源返回 `PermissionDenied`。业务用户身份由 SDK 作为事件数据上报。使用预分配方式时，重试继续携带原事件凭证 `ticket`，由 Log Center 的 `Reporting.SigningKey` 校验。

部署示例见 [Log Center 部署说明](../../log-center/deploy/README.md)。
