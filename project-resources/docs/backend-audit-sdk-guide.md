<h1 style="background-color:#ECE2FE" data-bg="purple">后台审计日志 SDK 调用说明</h1>

## 公共调用方式

业务代码使用 `oa.98ent.com/p9/common/audit`，传入当前请求的 `ctx` 和服务上下文中已配置的 `audit.Reporter`。已登录的请求直接沿用认证后的 `ctx`，SDK 从中读取操作人、站点和链路信息。

| 场景 | 固定入口 | 调用方组装 |
| --- | --- | --- |
| 登录 | `audit.ReportLoginResult(ctx, reporter, event, login, businessErr)` | 登录动作、尝试登录的账号、登录方式、已确认的操作人 |
| 操作 | `audit.ReportOperationResult(ctx, reporter, event, operation, businessErr)` | 操作动作、被操作对象、前后快照 |
| 行为（结构待定） | `audit.ReportBehavior(ctx, reporter, event, behavior)` | 行为动作、`event.Outcome`、可选扩展字段 |

### 传入参数与返回值

| 参数 | 类型 | 传什么 |
| --- | --- | --- |
| `ctx` | `context.Context` | 当前请求上下文，已登录时传认证后的上下文 |
| `reporter` | `audit.Reporter` | 服务上下文中已配置的审计客户端 |
| `event` | `audit.Event` | `ActionKey` 或 `CatalogID`，可选 `StartedAt`、`Description`。行为上报还需填写 `Outcome` |
| `login` | `audit.Login` | 登录专用，传 `Account`、`SubjectType`，以及可选操作人和失败原因。`SubjectType` 按登录主体填写，会员 `"member"`、代理 `"agent"`、管理员 `"admin"`。`LoginType` 枚举待定 |
| `operation` | `audit.Operation` | 操作专用，按场景传成对的 `TargetType`、`TargetID`，以及可选 `Before`、`After`、`FailReason` |
| `behavior` | `audit.Behavior` | 行为专用，`Ext` 为可选的 `map[string]any`，业务字段结构待定 |
| `businessErr` | `error` | 登录和操作入口专用，业务成功传 `nil`，业务失败传本次业务错误 |

1. **动作**。填对应接口的 `ActionKey`。旧代码可继续传 `CatalogID`，两个都传时须对应同一个动作。见 [审计接口清单](audit-endpoints.md)。
2. **业务结果**。登录和操作传 `businessErr`，成功传 `nil`，失败传原业务错误。行为直接填 `audit.Success`、`audit.Failed` 或 `audit.Unknown`。
3. **上报结果**。只返回一个 `error`，示例用 `reportErr` 接收。客户端已配置时，`nil` 表示日志已被接收。收到错误就记日志，业务结果照常返回。
4. **可选字段**。`StartedAt` 填业务开始时间。`Description` 填补充说明，最多 255 个字符。

拿到业务结果后再调用。以下示例沿用当前请求的 `ctx` 和服务已配置的 `reporter`。

### 注册 API 审计动作

接入新 API 的操作审计时，在[默认审计目录](../../log-center/internal/catalog/default_entries.json)的 JSON 数组中新增一条记录。以分站会员存款订单审核通过为例，沿用目录中已有条目：

```json
{"source": "operator-crm","enabled": true,"menu_code": "MemberDeposit","action_key": "member.deposit-order.approve","event_type": "OPERATION","action_name": "审核通过会员存款订单","display_key": "api.FinanceDepositOrderApprove","module_code": "system","ingest_rules": {},"display_rules": {}}
```

| 字段 | 填写规则 |
| --- | --- |
| `source`、`action_key` | 填实际的上报服务标识和 SDK 使用的 `event.ActionKey`。两者组成目录唯一键，添加前先查重。 |
| `event_type`、`enabled` | API 操作填 `OPERATION`，启用时填 `true`。 |
| `module_code`、`menu_code` | 按日志查询分类和后台菜单填写。分站系统操作归入 `system`，会员存款订单对应 `MemberDeposit`。无对应菜单可填 `null`。 |
| `action_name`、`display_key` | 填易识别的中文动作名称。有现成的翻译键就复用，否则 `display_key` 填 `null`。 |
| `ingest_rules`、`display_rules` | 无额外摄取或展示规则时均填 `{}`。 |

启用上报的 Log Center RPC 启动时会补齐本站 MongoDB 中缺失的默认目录项。已有相同 `source` 和 `action_key` 的条目会保留数据库中的配置。查询上述分站操作时可使用 `moduleCode=system&eventType=OPERATION`，再按 `actionKey` 缩小范围。


示例表中的 ★ 标记需要重点核对的字段。`operation.TargetID` 填已确认的业务对象标识，并与 `operation.TargetType` 成对填写。`operation.Before` 和 `operation.After` 分别取操作前和实际保存后的业务值，更新同一字段时使用相同的键。无对应目标或快照的场景按示例留空。

## 案例 1 管理员账号密码登录

**传入** `ctx, reporter, event, login, businessErr`。**返回** `reportErr error`。

| 传入字段 | 谁来填 | 成功时传 | 失败时传 |
| --- | --- | --- | --- |
| `event.ActionKey` | 固定 | `"admin.login"` | 同成功 |
| `login.Account` | 调用方填写 | 本次尝试登录的账号，例如 `"alice"` | 同成功 |
| `login.SubjectType` | 本案例固定 | 管理员登录传 `"admin"` | 同成功 |
| `login.LoginType` | 待定 | 登录方式枚举尚未定义，示例省略 | 同成功 |
| `login.ActorID` | 调用方填写 | 已认证用户的 ID 字符串 | 未确认身份时留空 |
| `login.ActorAccount` | 调用方填写 | 已认证用户的账号 | 未确认身份时留空 |
| `login.ActorType` | 固定 | `"admin"` | 未确认身份时留空 |
| `businessErr` | 调用方填写 | `nil` | 本次业务返回的错误 |

```go
event := audit.Event{ActionKey: "admin.login", StartedAt: startedAt}
login := audit.Login{Account: account, SubjectType: "admin"}
if businessErr == nil {
    login.ActorID = actorID
    login.ActorAccount = actorAccount
    login.ActorType = "admin"
}
if reportErr := audit.ReportLoginResult(ctx, reporter, event, login, businessErr); reportErr != nil {
    slog.WarnContext(ctx, "report admin login", "error", reportErr)
}
```

[Core 登录源码](../../core/rpc/internal/logic/auth/login_logic.go)

## 案例 2 修改会员备注

**传入** `ctx, reporter, event, operation, businessErr`。**返回** `reportErr error`。

| 传入字段 | 谁来填 | 成功时传 | 失败时传 |
| --- | --- | --- | --- |
| `event.ActionKey` | 固定 | `"member.remark.update"` | 同成功 |
| `operation.TargetType` | 固定 | `audit.TargetMember` | 目标已确认时同成功，否则留空 |
| ★ `operation.TargetID` | 调用方填写 | 被修改会员的 `code`，例如 `"413067727817"` | 已确认时原样传入，否则留空 |
| ★ `operation.Before` | 调用方填写 | `{"remark":"待回访"}`，值取修改前的备注，键固定为 `remark` | `nil` |
| ★ `operation.After` | 调用方填写 | `{"remark":"已回访"}`，值取实际保存的备注，键固定为 `remark` | `nil` |
| `businessErr` | 调用方填写 | `nil` | 本次业务返回的错误 |

```go
event := audit.Event{ActionKey: "member.remark.update", StartedAt: startedAt}
operation := audit.Operation{}
if memberCode != "" {
    operation.TargetType = audit.TargetMember
    operation.TargetID = memberCode
}
if businessErr == nil {
    operation.Before = map[string]any{"remark": oldRemark}
    operation.After = map[string]any{"remark": savedRemark}
}
if reportErr := audit.ReportOperationResult(ctx, reporter, event, operation, businessErr); reportErr != nil {
    slog.WarnContext(ctx, "report member remark update", "error", reportErr)
}
```

[CRM 修改备注源码](../../operator-crm/service/crm/rpc/internal/logic/member/update_remark_logic.go)

## 案例 3 批量创建会员

**传入** `ctx, reporter, event, operation, businessErr`。**返回** `reportErr error`。

| 传入字段 | 谁来填 | 成功时传 | 失败时传 |
| --- | --- | --- | --- |
| `event.ActionKey` | 固定 | `"member.batch.create"` | 同成功 |
| ★ `operation.TargetType`、`operation.TargetID` | 固定 | 都留空 | 同成功 |
| ★ `operation.Before` | 固定 | `nil` | 同成功 |
| ★ `operation.After` | 调用方填写 | `{"agentId":"25","createdCount":12}`，填代理 ID 字符串和实际创建数 | `nil` |
| `businessErr` | 调用方填写 | `nil` | 本次业务返回的错误 |

```go
event := audit.Event{ActionKey: "member.batch.create", StartedAt: startedAt}
operation := audit.Operation{}
if businessErr == nil {
    operation.After = map[string]any{"agentId": agentID, "createdCount": createdCount}
}
if reportErr := audit.ReportOperationResult(ctx, reporter, event, operation, businessErr); reportErr != nil {
    slog.WarnContext(ctx, "report member batch create", "error", reportErr)
}
```

[CRM 批量创建源码](../../operator-crm/service/crm/rpc/internal/logic/member/batch_create_logic.go)

## 案例 4 导出翻译词条

**传入** `ctx, reporter, event, operation, businessErr`。**返回** `reportErr error`。

| 传入字段 | 谁来填 | 成功时传 | 失败时传 |
| --- | --- | --- | --- |
| `event.ActionKey` | 固定 | `"i18n.export"` | 同成功 |
| ★ `operation.TargetType`、`operation.TargetID` | 固定 | 都留空 | 同成功 |
| ★ `operation.Before` | 固定 | `nil` | 同成功 |
| ★ `operation.After` | 调用方填写 | `{"affectedCount":12}`，值取返回词条数，零条传 `0` | `nil` |
| `businessErr` | 调用方填写 | `nil` | 本次业务返回的错误 |

```go
event := audit.Event{ActionKey: "i18n.export", StartedAt: startedAt}
operation := audit.Operation{}
if businessErr == nil {
    operation.After = map[string]any{"affectedCount": len(items)}
}
if reportErr := audit.ReportOperationResult(ctx, reporter, event, operation, businessErr); reportErr != nil {
    slog.WarnContext(ctx, "report translation export", "error", reportErr)
}
```

[Core 翻译导出源码](../../core/rpc/internal/logic/i18n/export_i18n_logic.go)

## 案例 5 关闭活动

**传入** `ctx, reporter, event, operation, businessErr`。**返回** `reportErr error`。

| 传入字段 | 谁来填 | 成功时传 | 失败时传 |
| --- | --- | --- | --- |
| `event.ActionKey` | 固定 | `"activity.close"` | 同成功 |
| `operation.TargetType` | 固定 | `audit.TargetActivity` | 目标已确认时同成功，否则留空 |
| ★ `operation.TargetID` | 调用方填写 | 被关闭活动的 ID 字符串，例如 `"42"` | 已确认时原样传入，否则留空 |
| ★ `operation.Before` | 调用方填写 | `{"status":2}`，值取关闭前的状态，键固定为 `status` | `nil` |
| ★ `operation.After` | 调用方填写 | `{"status":3}`，值取实际保存的状态，键固定为 `status` | `nil` |
| `businessErr` | 调用方填写 | `nil` | 本次业务返回的错误 |

代码里的 `snapshots` 由保存层填入 `TargetID`、`Before` 和 `After`，再转换为 `operation`。

```go
event := audit.Event{ActionKey: "activity.close", StartedAt: startedAt}
operation := snapshots.Operation(audit.TargetActivity, businessErr)
if reportErr := audit.ReportOperationResult(ctx, reporter, event, operation, businessErr); reportErr != nil {
    slog.WarnContext(ctx, "report activity close", "error", reportErr)
}
```

[活动关闭源码](../../operator-activity/internal/logic/activityservice/close_logic.go)

## 案例 6 修改活动参与模式

**传入** `ctx, reporter, event, operation, businessErr`。**返回** `reportErr error`。

| 传入字段 | 谁来填 | 成功时传 | 失败时传 |
| --- | --- | --- | --- |
| `event.ActionKey` | 固定 | `"activity.update"` | 同成功 |
| `operation.TargetType` | 固定 | `audit.TargetActivity` | 目标已确认时同成功，否则留空 |
| ★ `operation.TargetID` | 调用方填写 | 被修改活动的 ID 字符串，例如 `"42"` | 已确认时原样传入，否则留空 |
| ★ `operation.Before` | 调用方填写 | `{"applyMode":1}`，值取修改前的参与模式（例：自动参与），键固定为 `applyMode` | `nil` |
| ★ `operation.After` | 调用方填写 | `{"applyMode":2}`，值取实际保存的参与模式（例：手动参与），键固定为 `applyMode` | `nil` |
| `businessErr` | 调用方填写 | `nil` | 本次业务返回的错误 |

```go
event := audit.Event{ActionKey: "activity.update", StartedAt: startedAt}
operation := audit.Operation{}
if activityID != "" {
	operation.TargetType = audit.TargetActivity
	operation.TargetID = activityID
}
if businessErr == nil {
	operation.Before = map[string]any{"applyMode": oldApplyMode}
	operation.After = map[string]any{"applyMode": savedApplyMode}
}
if reportErr := audit.ReportOperationResult(ctx, reporter, event, operation, businessErr); reportErr != nil {
	slog.WarnContext(ctx, "report activity update", "error", reportErr)
}
```

[活动修改源码](../../operator-activity/internal/logic/activityservice/update_logic.go)

## 案例 7 修改代理出款限制

**传入** `ctx, reporter, event, operation, businessErr`。**返回** `reportErr error`。

| 传入字段 | 谁来填 | 成功时传 | 失败时传 |
| --- | --- | --- | --- |
| `event.ActionKey` | 固定 | `"agent.payout-restricted.update"` | 同成功 |
| `operation.TargetType` | 固定 | `audit.TargetAgent` | 目标已确认时同成功，否则留空 |
| ★ `operation.TargetID` | 调用方填写 | 代理主表的 `account`，例如 `"bob"` | 已确认时原样传入，否则留空 |
| ★ `operation.Before` | 调用方填写 | 从数据库读到的旧出款限制枚举，键固定为 `payoutRestricted` | `nil` |
| ★ `operation.After` | 调用方填写 | 实际保存的新出款限制枚举，键固定为 `payoutRestricted` | `nil` |
| `businessErr` | 调用方填写 | `nil` | 本次业务返回的错误 |

```go
event := audit.Event{ActionKey: "agent.payout-restricted.update", StartedAt: startedAt}
operation := audit.Operation{}
if agentAccount != "" {
	operation.TargetType = audit.TargetAgent
	operation.TargetID = agentAccount
}
if businessErr == nil {
	operation.Before = map[string]any{"payoutRestricted": oldPayoutRestricted}
	operation.After = map[string]any{"payoutRestricted": savedPayoutRestricted}
}
if reportErr := audit.ReportOperationResult(ctx, reporter, event, operation, businessErr); reportErr != nil {
	slog.WarnContext(ctx, "report agent payout restriction update", "error", reportErr)
}
```

[代理出款限制源码](../../operator-crm/service/crm/rpc/internal/logic/agentservice/update_agent_payout_restricted_logic.go)

## 案例 8 记录后台页面访问（结构待定）

本节仅演示 SDK 调用方式。行为动作键和 `Ext` 字段结构待定。

**传入** `ctx, reporter, event, behavior`。**返回** `reportErr error`。

| 传入字段 | 谁来填 | 成功时传 | 失败时传 |
| --- | --- | --- | --- |
| `event.ActionKey` | 调用方填写 | 已分配的行为动作键 | 同成功 |
| `event.Outcome` | 调用方填写 | `audit.Success` | `audit.Failed`，结果未知时传 `audit.Unknown` |
| `behavior.Ext` | 调用方填写（可选） | `{"page":"/member/list","entry":"menu"}`（仅示例） | 有页面或入口信息时可照传 |

```go
event := audit.Event{ActionKey: behaviorActionKey, Outcome: audit.Success}
if businessErr != nil {
    event.Outcome = audit.Failed
}
behavior := audit.Behavior{Ext: map[string]any{"page": pagePath, "entry": entry}}
if reportErr := audit.ReportBehavior(ctx, reporter, event, behavior); reportErr != nil {
    slog.WarnContext(ctx, "report page visit", "error", reportErr)
}
```

## 案例 9 重置代理登录密码

**传入** `ctx, reporter, event, operation, businessErr`。**返回** `reportErr error`。

| 传入字段 | 谁来填 | 成功时传 | 失败时传 |
| --- | --- | --- | --- |
| `event.ActionKey` | 固定 | `"agent.password.reset"` | 同成功 |
| `operation.TargetType` | 本案例固定 | `audit.TargetAgent` | 已确认目标时同成功，否则留空 |
| ★ `operation.TargetID` | 调用方填写 | 代理主表的 `account`，例如 `"bob"` | 已取得时照传，否则留空 |
| ★ `operation.Before` | 调用方组装 | `credentialConfigured` 填重置前是否已设置密码 | `nil` |
| ★ `operation.After` | 调用方组装 | `credentialConfigured` 固定填 `true` | `nil` |
| `businessErr` | 调用方填写 | `nil` | 原业务错误 |

密码和哈希都不传。

```go
event := audit.Event{ActionKey: "agent.password.reset", StartedAt: startedAt}
operation := audit.Operation{}
if agentAccount != "" {
    operation.TargetType = audit.TargetAgent
    operation.TargetID = agentAccount
}
if businessErr == nil {
    operation.Before = map[string]any{"credentialConfigured": wasConfigured}
    operation.After = map[string]any{"credentialConfigured": true}
}
if reportErr := audit.ReportOperationResult(ctx, reporter, event, operation, businessErr); reportErr != nil {
    slog.WarnContext(ctx, "report agent.password.reset", "error", reportErr)
}
```

[业务源码](../../operator-crm/service/crm/rpc/internal/logic/agentservice/reset_login_password_logic.go)

## 案例 10 修改分站开放语言

**传入** `ctx, reporter, event, operation, businessErr`。**返回** `reportErr error`。

| 传入字段 | 谁来填 | 成功时传 | 失败时传 |
| --- | --- | --- | --- |
| `event.ActionKey` | 固定 | `"site.languages.update"` | 同成功 |
| `operation.TargetType` | 本案例固定 | `"site"` | 已确认目标时同成功，否则留空 |
| ★ `operation.TargetID` | 调用方填写 | 认证上下文中的站点编码，例如 `"site-a"` | 已取得时照传，否则留空 |
| ★ `operation.Before` | 调用方组装 | `codes` 填修改前启用的语言编码列表 | `nil` |
| ★ `operation.After` | 调用方组装 | `codes` 填保存后的完整语言编码列表，`names` 填本次取得的语言编码到名称映射 | `nil` |
| `businessErr` | 调用方填写 | `nil` | 原业务错误 |

两个 `codes` 都传完整列表，例如修改前 `[]string{"en"}`，修改后 `[]string{"en", "zh-CN"}`。

```go
event := audit.Event{ActionKey: "site.languages.update", StartedAt: startedAt}
operation := audit.Operation{}
if operatorCode != "" {
    operation.TargetType = "site"
    operation.TargetID = operatorCode
}
if businessErr == nil {
    operation.Before = map[string]any{"codes": previousCodes}
    operation.After = map[string]any{"codes": savedCodes, "names": languageNames}
}
if reportErr := audit.ReportOperationResult(ctx, reporter, event, operation, businessErr); reportErr != nil {
    slog.WarnContext(ctx, "report site.languages.update", "error", reportErr)
}
```

[业务源码](../../operator-base/rpc/internal/logic/operatorservice/update_site_languages_logic.go)

## 案例 11 更新会员任务奖励状态

**传入** `ctx, reporter, event, operation, businessErr`。**返回** `reportErr error`。

| 传入字段 | 谁来填 | 成功时传 | 失败时传 |
| --- | --- | --- | --- |
| `event.ActionKey` | 固定 | `"task.reward.status.update"` | 同成功 |
| `operation.TargetType` | 本案例固定 | `audit.TargetTaskReward` | 已确认目标时同成功，否则留空 |
| ★ `operation.TargetID` | 调用方填写 | 奖励记录 ID 转字符串，例如 `"42"` | 已取得时照传，否则留空 |
| ★ `operation.Before` | 调用方组装 | `status` 取旧状态 `1`（待领取），`orderNo` 取订单号 | `nil` |
| ★ `operation.After` | 调用方组装 | `status` 取实际保存的 `2`（待派发），`orderNo` 取同一订单号 | `nil` |
| `businessErr` | 调用方填写 | `nil` | 原业务错误 |

`TargetID` 用奖励记录 ID。订单号放在快照的 `orderNo`。

```go
event := audit.Event{ActionKey: "task.reward.status.update", StartedAt: startedAt}
operation := audit.Operation{}
if rewardID != "" {
    operation.TargetType = audit.TargetTaskReward
    operation.TargetID = rewardID
}
if businessErr == nil {
    operation.Before = map[string]any{"status": previousStatus, "orderNo": orderNo}
    operation.After = map[string]any{"status": savedStatus, "orderNo": orderNo}
}
if reportErr := audit.ReportOperationResult(ctx, reporter, event, operation, businessErr); reportErr != nil {
    slog.WarnContext(ctx, "report task.reward.status.update", "error", reportErr)
}
```

[业务源码](../../operator-activity/internal/logic/taskservice/member_task_reward_update_status_logic.go)

## 填写目标和快照

| 场景 | 调用方填写 |
| --- | --- |
| 单会员 | `TargetType: audit.TargetMember`，`TargetID` 填会员 `code` |
| 单代理 | `TargetType: audit.TargetAgent`，`TargetID` 填代理主表的 `account`（`agent_user.account`），查询响应从 `target.id` 取这个账号 |
| 批量操作、导出 | 无单个目标时两个目标字段都留空，成功后快照填实际完成数量 |
| 新增 / 删除 | 新增传后快照，单条删除传删除前的快照 |
| 修改 | 前后快照用同一个字段键，取保存前后的实际值。需要中文枚举说明时用 `_display` |

密码、令牌、验证码及密码哈希不得写入快照。会员手机号和邮箱变更可记录前后值，无法解密时只记录变更字段名。其他敏感字段按对应业务的现有约定记录变更标记。

写操作也可沿用项目里的 `defer audit.Change(ctx, reporter, actionKey, &err, buildOperation)()`。在业务开始时注册，`err` 指向具名错误返回值，`buildOperation` 在业务返回时组装明细。使用了 `audit.Change` 的方法只调用一次上报入口。

## 活动和任务操作审计

活动和任务使用同一操作上报入口。`TargetID` 和快照按业务结果填写，以下是常见字段。

| 动作键 | 目标 | 快照 |
| --- | --- | --- |
| `activity.create` | `activity`，新活动 ID | 后快照的 `name`、`status` |
| `activity.update` | `activity`，活动 ID | 实际变更字段的前后值，包括已保存的 `settings` |
| `activity.publish` / `activity.close` | `activity`，活动 ID | 前后快照的 `status` |
| `task.config.update` | `task_config`，配置 ID | 前后快照的 `settings`，例如 `status`、`payoutMode`、`sort` |
| `task.reward.status.update` | `task_reward`，奖励记录 ID | 前后快照的 `status`，可附 `orderNo` |
| `task.global-config.update` | `task_global_config`，站点编码 | 前后快照的 `settings`，预约场景填实际保存的 `effectTime` |

[完整动作清单](audit-endpoints.md) · [HTTP 查询接口](log-center-api.md)

## 各动作的目标与前后快照对照

表中快照为成功时的传参。省略表示对应字段留空。修改类操作的前后快照用相同的键，取实际保存前后的值。

| 动作 | 目标 | `Before` | `After` |
| --- | --- | --- | --- |
| `menu.create` | `menu` 和新菜单 ID | 省略 | `title`、`name` |
| `menu.update` | `menu` 和菜单 ID | 更新前的菜单字段 | 更新后的菜单字段 |
| `menu.delete` | 单条填菜单 ID，批量省略 | 单条填 `title`、`name` | 批量填 `affectedCount` |
| `user.update`、`user.password.reset`、`user.roles.update`、`user.ip-whitelist.update` | `admin_user` 和用户 ID | 有字段或集合变更时传旧值，密码重置省略 | `username`，有字段或集合变更时带实际新值 |
| `user.delete`、`role.delete`、`api.delete`、`i18n.delete`、`i18n.lang.delete` | 单条填对应类型和 ID，批量省略 | 单条分别填 `username`、`roleName`、`endpoint`、`transKey`、`name` | 省略 |
| `user.create`、`role.create`、`api.create`、`i18n.create`、`i18n.lang.create` | 对应类型和新记录 ID | 省略 | 分别填 `username`、`roleName`、`endpoint`、`transKey`、`name` |
| `i18n.export` | 省略 | 省略 | `affectedCount`，零条也传 `0` |
| `member.create` | `member` 和新会员编码 | 省略 | `memberId`、`memberCode`、`agentId` |
| `member.batch.create` | 省略 | 省略 | `agentId`、实际 `createdCount` |
| `member.export` | 省略 | 省略 | `exportedCount`，取 CRM 成功发送的行数 |
| `member.status.update`、`agent.status.update`、`member.level.auto.update`、`member.level.fixed.update` | 单会员填会员编码，单代理填 `account` | 原状态或层级 ID，可带 `_display` | 新状态或层级 ID，可带 `_display` |
| `member.contact.update`、`agent.profile.update` | 单会员填会员编码，单代理填 `account` | 可展示字段的旧值，会员手机和邮箱按现有规则传值 | 可展示字段的新值。会员敏感字段用 `_changedFields`，代理用 `changedFields` |
| `member.auth.errors.reset` | `member` 和会员编码 | 对应计数的旧值，例如 `login_password_error_count` | 同一字段填 `0` |
| `member.contact.binding-codes.send` | `member` 和已取得的会员编码 | 省略 | 省略 |
| `member.vip.config.update` | `member_vip_config` 和站点编码 | 省略 | 省略 |
| `member.vip.icon.update`、`member.vip.icon.reset` | `member_vip_icon_group` 和图标组编号 | 省略 | 省略 |
| `member.vip.level.create` | `member_vip_level` 和新等级记录 ID | 省略 | `level` |
| `agent.create`、`agent.sub.create` | `agent` 和新代理 `account` | 省略 | `agentId`、`agentCode`、`parentId`、`shareRate` |
| `agent.apply.add`、`agent.apply.review` | `agent_application` 和申请单 ID | 审批时填待审核状态 | `applicationId`、`auditStatus`、`applyShareRate`，有已创建代理时附 `agentId` |
| `agent.level.update` | `agent_level` 和站点编码 | 省略 | 实际 `updatedCount` 和响应的 `levels` |
| `agent.config.update` | `agent_config` 和站点编码 | 旧配置，首次创建时省略 | 实际保存的新配置 |
| `agent.password.reset`、`agent.password.update`、`agent.withdraw-password.reset` | `agent` 和代理 `account` | `credentialConfigured` 旧值 | `credentialConfigured` 新值 |
| `agent.payout-restricted.update` | `agent` 和代理 `account` | `payoutRestricted` 旧值 | `payoutRestricted` 新值 |
| `activity.update`、`activity.auto-audit.update` | `activity` 和活动 ID | 变更前的 `applyMode`、`autoAudit`、`autoAuditMaxAmt` 或相关 `settings` | 同一字段的实际新值 |
| `activity.order.audit` | `activity_order` 和订单号 | 审核前状态 | 审核后状态，可附 `action` |
| `activity.order.claim` | `activity_order` 和订单号 | 省略 | `memberCode`、`activityId`、可用时附 `activityName` |
| `activity.checkin` | `member` 和会员编码 | 省略 | `cycleRound`、`dayOfCycle` |
