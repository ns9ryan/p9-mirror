# 会员 H5 注册接口

## 接口约定

| 项目 | 约定 |
| --- | --- |
| HTTP 方法 | `POST` |
| 服务直连 | `http://127.0.0.1:38012/member/register` |
| 网关路径 | `/api/member/register`，适用于已配置转发的环境 |
| 请求格式 | `Content-Type: application/json` |
| 鉴权 | 公开接口，无需登录令牌 |
| 响应方式 | 同步等待注册结果，HTTP 路由超时为 15 秒 |

网关转发规则见 [P9 API 路径前缀约定](./api-prefix.md)。网关需保留原始 HTTP Host。以下 cURL 使用服务直连地址。

### 请求字段

| 字段 | 类型 | 必填 | 校验 |
| --- | --- | --- | --- |
| `account` | string | 是 | 去除首尾空白后为 4～20 个字符，仅允许英文字母、数字、连字符和下划线。同厅账号不区分大小写，须唯一 |
| `password` | string | 是 | 8～32 个可见 ASCII 字符，可使用标点，禁止空格，保留原值 |

H5 从 HTTP Host 提取域名，Operator Base 按 `operator_domain.domain_name` 和 `domain_type = 3` 查询所属厅。CRM 读取该厅的 `cash_production_agent_id`，并校验该代理为正常的二级代理。可通过后台的 `/agent/config` 和 `/agent/operator/list?level=2` 核对默认代理。

### 成功响应

HTTP `200 OK`，JSON 示例：

```json
{
  "id": 12345,
  "code": "123456789012"
}
```

`id` 为会员数据库主键，类型为整数。`code` 为 12 位对外会员编号，类型为字符串。

### 错误响应

| HTTP 状态 | 响应 `message` | 触发条件 |
| --- | --- | --- |
| `400` | `invalid registration request` | JSON 或参数不合法、所属代理不符合要求，或同厅账号已存在且命中 CRM 的预检查 |
| `404` | `registration site not found` | HTTP Host 未登记为会员域名 |
| `409` | `account already exists` | CRM 返回唯一约束冲突，例如并发提交同一账号时命中数据库唯一约束 |
| `502` | `registration service error` | CRM 返回其他未单独映射的错误 |
| `503` | `registration service unavailable` | 默认代理缺失或不符合条件、注册队列关闭、依赖 RPC 不可用或资源耗尽 |
| `504` | `registration timed out` | 注册处理返回截止时间超时 |

例如普通重复注册返回 `400` 和 `{"message":"invalid registration request"}`。若请求先触发 go-zero 的 HTTP 路由超时，中间件可能直接返回 `503` 和纯文本 `Request Timeout`。超时后，CRM 事务可能已经提交，重试时应留意重复账号响应。

## 注册流程

```mermaid
flowchart TD
    A["H5 或 Postman 提交账号和密码"] --> B{"JSON 和基础参数校验通过？"}
    B -->|否| C["返回 HTTP 400"]
    B -->|是| D["注册任务进入本地 FIFO 队列"]
    D --> E{"等待数超过 BalanceCount？"}
    E -->|否| F["由一个协程领取队首任务"]
    E -->|是| G["空闲协程按队列顺序领取，最多 Workers 个在途"]
    F --> H{"按 Host 和域名类型 3 找到所属厅？"}
    G --> H
    H -->|否| I["返回对应的 HTTP 错误"]
    H -->|是| J["调用 CRM Member.Register"]
    J --> K["CRM 校验账号和密码格式并哈希密码"]
    K --> L["CRM 事务内选择并校验代理，检查账号，创建会员及认证记录，更新代理会员计数"]
    L --> M{"事务提交成功？"}
    M -->|否| N["返回对应的 HTTP 错误"]
    K -->|校验或哈希失败| N
    M -->|是| O["CRM 返回会员 ID 和对外编号"]
    O --> P["钱包 RPC 调用位置已预留"]
    P --> Q["返回 HTTP 200"]
```

FIFO 约束任务领取顺序，响应按实际完成时间返回。低负载时已有的并行任务继续执行，后续领取恢复单协程。队列保存在本进程内存中。HTTP 请求在等待中取消或超时后，尚未开始执行的任务被跳过。

一次成功注册会在 CRM 事务内新增 `member` 和 `member_auth`，并更新所属代理的会员计数。`first_login_at` 保持 `NULL`，`member_profile`、`member_stats` 和 VIP 晋级进度暂缓初始化。

## 联调准备

启动 Operator Base RPC、CRM RPC 和 `member-h5-api`，在 H5 服务的 `etc/member_h5_api.yaml` 中配置以下参数。

| 配置 | 本地默认值 | 用途 |
| --- | --- | --- |
| `OperatorBaseRpc.Endpoints` | `127.0.0.1:39001` | Operator Base RPC 直连地址 |
| `OperatorBaseRpc.Timeout` | `2000` | Operator Base RPC 超时，单位毫秒 |
| `CrmRpc.Endpoints` | `127.0.0.1:39002` | CRM RPC 直连地址 |
| `CrmRpc.Timeout` | `2000` | CRM RPC 超时，单位毫秒 |
| `Registration.Workers` | `4` | 最大并行消费协程数 |
| `Registration.BalanceCount` | `4` | 等待队列长度的分流阈值 |

联调厅须已有会员域名、默认自动层级和 VIP 0。默认代理用例还需配置正常的二级现金生产代理。成功用例会写入测试环境，首次执行前请选择未使用的账号。

## Postman 测试用例

在 Postman 通过 **Import** 粘贴单条 cURL，然后发送请求。将 member.example.test 替换成实际登记的会员域名，示例密码仅供测试。

### 1. 注册成功

```bash
curl --request POST 'http://127.0.0.1:38012/member/register' \
  --header 'Host: member.example.test' \
  --header 'Content-Type: application/json' \
  --data-raw '{"account":"h5_test_001","password":"H5-Test_2026!"}'
```

预期 HTTP `200`，返回正整数 `id` 和 12 位数字字符串 `code`。可在测试库核对同一会员 ID 下的 `member`、`member_auth` 及代理会员计数。

### 2. 同厅重复账号

先执行成功用例，再发送下列请求。账号大小写不同，用于覆盖同厅不区分大小写的重复检查。

```bash
curl --request POST 'http://127.0.0.1:38012/member/register' \
  --header 'Host: member.example.test' \
  --header 'Content-Type: application/json' \
  --data-raw '{"account":"H5_TEST_001","password":"H5-Test_2026!"}'
```

预期 HTTP `400`，响应为 `{"message":"invalid registration request"}`。会员和认证记录各只有一条，代理会员计数只增加一次。

### 3. 密码长度不足

```bash
curl --request POST 'http://127.0.0.1:38012/member/register' \
  --header 'Host: member.example.test' \
  --header 'Content-Type: application/json' \
  --data-raw '{"account":"h5_test_short","password":"short"}'
```

预期 HTTP `400`，响应为 `{"message":"invalid registration request"}`，请求在进入队列前被拒绝。

### 4. 未登记的会员域名

```bash
curl --request POST 'http://127.0.0.1:38012/member/register' \
  --header 'Host: unknown.example.test' \
  --header 'Content-Type: application/json' \
  --data-raw '{"account":"h5_test_unrouted","password":"H5-Test_2026!"}'
```

使用未登记的域名，预期 HTTP `404`，响应为 `{"message":"registration site not found"}`。
