# platform-operator 调用 di 任务 WS

## 在哪里使用

在 `platform-operator/rpc/internal/logic/` 的业务 Logic 中，复用 `l.svcCtx.DispatchWS` 提交节点任务。

连接由 RPC 启动入口统一建立，不需要每个接口重新连接。当前客户端属于本仓库的 `internal` 包，其他仓库不能直接导入。

```text
业务 Logic → DispatchWS.SubmitTask → di /ws/service → 节点 agent → 分站任务处理
```

## 使用什么配置和方法

配置文件：`rpc/etc/platform_operator.yaml` 中的 `DispatchWS`。

| 配置 | 填什么 |
| --- | --- |
| `Enabled` | `true`，开启连接 |
| `URL` | di 的 WS/WSS 地址，路径为 `/ws/service`；使用实际部署地址 |
| `ServiceCode` | 固定 `platform-operator` |
| `Username`、`Password` | 沿用现有配对配置，与 di 的 `ServiceAccounts` 对应 |
| `MaxAttempts` | 连续连接失败的最大次数，包含首次；非正值用 5，认证成功后清零，耗尽后需重启服务重试 |
| `RetryInterval` | 重连等待毫秒数，非正值用 5000 |

普通节点任务调用 `l.svcCtx.DispatchWS.SubmitTask(ctx, request)`。方法实现在 [`rpc/internal/dispatchws/submit.go`](../rpc/internal/dispatchws/submit.go)。

请求类型：`dispatchpb.SubmitTaskRequest`，导入路径为：

```go
nodedispatchdispatchpb "oa.98ent.com/p9/node-dispatch/rpc/pb/nodedispatchrpc/dispatchpb"
```

## 调用参数

| 参数 | 类型 | 用途 | 发布域名示例 |
| --- | --- | --- | --- |
| `ctx` | `context.Context` | 使用当前请求上下文，控制取消和超时 | `l.ctx` |
| `RequestNo` | `string` | 业务请求编号；同一次任务重试保持不变，新任务使用新编号 | `domain-publish-001` |
| `Target` | `string` | 分站目标服务，须为 agent 已支持的目标 | `operator-base` |
| `TaskType` | `string` | 执行的业务任务，须在 agent 中有对应处理 | `PUBLISH_DOMAIN` |
| `NodeCode` | `string` | 执行节点编码，由业务查询分站绑定节点取得 | 目标分站实际绑定的节点编码 |
| `Params` | `string` | 对应任务的 JSON 参数字符串 | `{"operator_code":"OP_EXAMPLE"}` |

`Params` 的字段由具体任务决定；发布域名需要 `operator_code`，不是域名 ID。

## 演示：提交发布域名任务

在 [`rpc/internal/logic/operatordomainservice/publish_logic.go`](../rpc/internal/logic/operatordomainservice/publish_logic.go) 的现有 `PublishLogic` 中使用。先保留原有域名、分站及节点查询和校验，取得 `requestNo`、`nodeData.Code`、`operatorCode` 后，提交任务：

```go
params, err := json.Marshal(struct {
    OperatorCode string `json:"operator_code"`
}{
    OperatorCode: operatorCode, // 已核实的分站编码。
})
if err != nil {
    return nil, err
}

taskResult, err := l.svcCtx.DispatchWS.SubmitTask(
    l.ctx,
    &nodedispatchdispatchpb.SubmitTaskRequest{
        RequestNo: requestNo,         // 本次业务编号，重试保持不变。
        Target:    "operator-base",   // 分站基础服务。
        TaskType:  "PUBLISH_DOMAIN",  // agent 已支持的发布域名任务。
        NodeCode:  nodeData.Code,     // 从分站绑定关系查出的节点。
        Params:    string(params),    // 分站编码的 JSON 字符串。
    },
)
if err != nil {
    return nil, err
}

l.Infof("域名发布任务已提交，task_no=%s", taskResult.TaskNo)
```

`json.Marshal` 使用标准库 `encoding/json`；此示例所在文件已导入它和上述 `nodedispatchdispatchpb`。

## 返回结果

成功返回 `SubmitTaskResponse.TaskNo`，表示 di 已接受任务，最终执行结果仍走原有回执流程。

WS 未启用或未连接时，提交返回不可用；等待回复最多 10 秒，也受 `ctx` 限制。超时、断线可能表示结果未知，先按原 `RequestNo` 查询，不能换新编号重复提交。

维护后台专用 `SubmitMaintenance` 返回额外的分站保存状态；普通任务使用上述 `SubmitTask`。
