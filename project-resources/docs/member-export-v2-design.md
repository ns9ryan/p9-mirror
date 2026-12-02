# 会员 CSV 导出 V2：设计与本地联调

更新日期：2026-11-19。

本文说明 `POST /member/export/v2` 从筛选会员、生成 CSV 到上传私有对象存储并返回下载链接的完整链路，记录本次本地联调配置与故障处理。实现依据为当前工作区代码；桶创建成功不代表完整导出下载已验证成功。

## 1. 设计目标与职责

导出采用同步请求：operator-admin-api 接收请求，CRM RPC 查询并流式输出 CSV，admin 校验文件后调用 OSS HTTP 上传，OSS 写入 MinIO 并返回私有签名链接。`task_id` 用于跟踪本次请求，不对应后台异步任务。

| 组件 | 职责 |
| --- | --- |
| operator-admin-api | HTTP 鉴权、筛选参数和列白名单、Redis 租户锁、CSV 校验及列投影、调用 OSS、核验上传结果 |
| CRM RPC | 再次验证令牌和权限、约束租户范围、探测导出集合、分批查询、生成 CSV 流 |
| Core RPC | 验证令牌、客户端 IP 和权限，保存操作及错误日志 |
| Redis | 同一租户的导出互斥锁 |
| OSS API | 校验场景与扩展名、选择桶、生成对象 key、上传及生成访问链接 |
| OSS RPC | 获取默认服务商配置、保存文件档案；与对象存储分开部署 |
| MinIO / S3 | 保存私有 CSV 对象，验证下载签名 |

## 2. 架构设计图

```mermaid
flowchart LR
    Client["浏览器 / Postman"] -->|"POST /member/export/v2"| Admin["operator-admin-api\n本机 38010"]
    Admin -->|"令牌 / 权限"| Core["Core RPC\n本机 39000"]
    Admin -->|"租户互斥锁"| Redis[("Redis\n本机 16379")]
    Admin -->|"gRPC Export 流"| CRM["CRM RPC\n本机 39002"]
    CRM -->|"令牌 + 原始客户端 IP"| Core
    CRM --> DB[("CRM PostgreSQL")]
    CRM -->|"CSV 数据块"| Admin
    Admin --> Temp["临时 CSV\n校验 / 列投影"]
    Admin -->|"multipart: scene + file\n透传 Bearer token"| OSS["OSS API\n本机 8020"]
    OSS -->|"鉴权"| Core
    OSS -->|"服务商 / 档案"| RPC["OSS RPC\n本机 8021"]
    RPC --> Archive[("OSS PostgreSQL")]
    OSS -->|"S3 PutObject"| MinIO[("MinIO\n192.168.10.220:9200 HTTP")]
    Admin -->|"返回私有签名 URL"| Client
    Client -->|"GET 签名 URL"| MinIO
```

admin 不持有 S3 凭证、不直接连接 MinIO、不自行签名下载链接。浏览器下载时直接访问对象存储，因此签名 URL 中的地址必须对下载端可达。

## 3. 导出流程图

```mermaid
flowchart TD
    Start["接收导出请求"] --> Auth["验证分站 access 身份与接口权限"]
    Auth --> Validate["校验 JSON / 筛选条件 / columns 白名单"]
    Validate --> Deps{"Redis / CRM 客户端 / OSS 地址已配置？"}
    Deps -->|否| E503["503: private export dependencies unavailable"]
    Deps -->|是| Lock{"取得租户锁？"}
    Lock -->|其他导出占用| E409["409: another member export is running"]
    Lock -->|成功| RPC["调用 CRM Export 流"]
    RPC --> ReAuth["CRM 向 Core 二次鉴权\n透传原始客户端 IP"]
    ReAuth --> Probe["按 ID 倒序探测最多 5001 个会员"]
    Probe --> Limit{"超过 5000 行？"}
    Limit -->|是| E413["413: 超出行数上限"]
    Limit -->|否| Batch["每批 100 个 ID 查询并输出 CSV"]
    Batch --> File["admin 写临时文件\n验证表头 / 行数 / ID / 完成标记"]
    File --> Project["按 columns 投影并排序输出列"]
    Project --> Check["检查锁归属"]
    Check --> Upload["POST OSS /p9/oss/file/upload\nscene=member_export"]
    Upload --> Store["OSS 选择私有桶并 PutObject"]
    Store --> Result["返回 key / 私有 URL / 有效期"]
    Result --> Verify["admin 校验所属厅 key / scene / visibility / 有效期"]
    Verify --> Return["再次检查锁并返回导出结果"]
    Return --> Cleanup["删除临时文件并释放锁"]
```

取得锁后的失败、取消或超时路径同样执行临时文件清理与锁释放。CSV 完整接收、验证后才上传；流式接收失败不会交付部分文件。

## 4. 调用时序图

```mermaid
sequenceDiagram
    participant U as 调用方
    participant A as Admin API
    participant R as Redis
    participant C as CRM RPC
    participant K as Core RPC
    participant O as OSS API
    participant S as MinIO
    U->>A: POST /member/export/v2 + Bearer token
    A->>K: CheckToken / Enforce
    A->>R: SET NX 租户锁，TTL 60 秒
    A->>C: Export(filters) + token / 身份 / 客户端 IP
    C->>K: CheckToken(token)，转发客户端 IP
    C->>K: Enforce(/member/export/v2, POST)
    C-->>A: CSV 数据块及最终 complete 标记
    Note over A: 写临时文件、验证、按 columns 投影
    A->>R: 检查锁归属
    A->>O: multipart(scene=member_export, file=CSV)
    O->>K: CheckToken / Enforce
    Note over O: 读取生效存储配置，校验场景和扩展名
    O->>S: PutObject 私有桶
    S-->>O: 写入成功
    Note over O: 尝试写档案，生成私有 GET 签名链接
    O-->>A: key / url / visibility / url_expires_in
    A->>R: 再次检查锁归属
    A-->>U: 导出结果
    A->>R: Lua 按锁令牌释放
    U->>S: GET 签名 URL 下载 CSV
```

## 5. HTTP 契约与数据设计

```http
POST http://127.0.0.1:38010/member/export/v2
Authorization: Bearer <有效的分站 access token>
Content-Type: application/json
```

```json
{
  "status": 1,
  "agent_type": 1,
  "include_demo": true,
  "columns": ["member_code", "username", "nickname", "status", "agent_account", "created_at"]
}
```

`status: 1` 筛选正常会员，`agent_type: 1` 筛选现金类型代理所属会员。`include_demo: true` 包含试玩会员，false 或省略仍排除试玩；该选项不取消状态、代理类型及租户限制。条件之间按 AND 组合；`columns` 决定导出列及顺序，不改变会员集合。省略或传空数组时使用默认列。未知列、重复列、未知筛选字段、重复 JSON 字段及 null 会被拒绝。

| 返回 data 字段 | 含义 |
| --- | --- |
| task_id | 同步请求跟踪号 |
| url | OSS 生成的私有签名下载链接 |
| key | 对象逻辑 key，应保留此值用于对象定位 |
| rows | 实际会员行数，不包含 CSV 表头 |
| started_at | CRM 开始探测前的 Unix 毫秒时间 |
| expires_at | 根据 OSS 返回有效期计算的链接到期时间，Unix 毫秒 |
| visibility | admin 校验必须为 private |

对象存储布局：

```text
member-export-private/                  # MinIO 桶，禁止匿名读取
└── OP_<厅编码>/
    └── member_export/
        └── yyyyMMdd/
            └── <32位随机十六进制>.csv
```

admin 核验返回的 scene 为 `member_export`、key 属于当前厅且符合日期和 CSV 路径规则、visibility 为 private、链接有效期大于 0 且不超过 3600 秒。当前配置为 600 秒。

空查询结果允许成功导出，仅包含表头；本次请求日志中的 CSV 只有表头，不是导致存储上传失败的原因。

## 6. 本地配置与启动

以下地址对应本次联调环境；其他开发机应按实际部署调整。示例不包含实际令牌或存储密钥。

### 6.1 operator-admin-api

在启动参数 `-f` 指定的 YAML 中配置：

```yaml
OssApiBaseURL: "http://127.0.0.1:8020"
MemberExport:
  RedisAddr: "127.0.0.1:16379"
  RedisPassword: ""
  RedisDB: 0
```

`OssApiBaseURL` 是根地址，不带 `/p9/oss`，代码会自动拼接上传路径。CRM 连接复用已有 `CrmRpc`。

### 6.2 CRM RPC

在 `operator-crm/service/crm/rpc/etc/crm.yaml` 或实际使用的 `crm.intranet.yaml` 中配置同一分站 Core：

```yaml
OperatorCoreRpc:
  Etcd:
    Hosts: [127.0.0.1:12379]
    Key: operator-core-rpc
  NonBlock: true
  Timeout: 2000
```

CRM 的 `Authorize` 已补充客户端 IP 从 incoming metadata 到 outgoing metadata 的透传。gRPC 不会自动把入站 metadata 传给下一跳；缺少此步骤会导致 Core 的令牌 IP 校验失败。

### 6.3 OSS API

本地文件为 `oss/api/etc/oss.local.yaml`。下面展示导出所需项；合并时保留原有场景、扩展名和公共桶：

```yaml
port: "8020"
upload:
  allowed_extensions: [jpg, png, csv]
  default_scene: public
  scenes:
    public:
      visibility: public
    member_export:
      visibility: private
oss:
  driver: s3
  endpoint: "http://192.168.10.220:9200"
  file_url: "http://192.168.10.220:9200"
  access_key: "<存储账号>"
  secret_key: "<存储密钥>"
  path_style: true
  buckets:
    oss-bucket:
      mode: public
    member-export-private:
      mode: private
      sign_ttl: 600
core_rpc:
  endpoints: [127.0.0.1:39000]
  timeout: 10000
operator_core_rpc:
  endpoints: [127.0.0.1:39000]
  timeout: 10000
oss_rpc:
  endpoints: [127.0.0.1:8021]
  timeout: 10000
```

`mode: private` 控制服务的选桶和链接生成，不会替代 MinIO 的桶策略；实际桶仍需创建并禁止匿名读取。私有下载链接由 S3 客户端签名，通常使用 S3 endpoint，不能仅靠修改公开 `file_url` 改写签名链接域名。

总站与分站共用一个 OSS API 时，原 `core_rpc` 保持总站地址，新增 `operator_core_rpc` 指向分站。上面的两个本机地址仅用于本地联调；服务器配置示例：

```yaml
# 原配置保持不变。
core_rpc:
  endpoints: [platform-core-rpc:19000]
  timeout: 10000
# 新增分站配置，容器名和容器内端口按实际部署填写。
operator_core_rpc:
  endpoints: [operator-core-rpc:19000]
  timeout: 10000
```

admin 导出上传会添加 `X-OSS-Auth-Scope: operator`。OSS 仅允许此标识用于 `POST /p9/oss/file/upload`，使用分站 Core 验证 access 身份和上传权限，并将操作日志写入分站 Core。没有标识的请求保持原鉴权链；分站 Core 未配置时返回 503，不回退到总站。该标识只选择鉴权方，不能代替 token 校验。不支持通过此标识访问文件管理、服务商管理或其他上传接口。

启动时原目录注册仍使用 `core_rpc`；新增分站 Core 只注册上传权限。配置改动需要重启；本次变更需先部署并配置 OSS，再部署会发送该请求头的 admin。

若数据库已有默认服务商，存储驱动采用该服务商配置，并重新绑定场景到同 mode 的桶。因此更改 API YAML 后仍需检查默认服务商是否覆盖 endpoint、凭证或桶列表。

### 6.4 OSS RPC 与启动命令

RPC 本地文件为 `oss/rpc/etc/oss.local.yaml`：

```yaml
database:
  dsn: "host=<数据库地址> port=<端口> user=<用户> password=<密码> dbname=<数据库> sslmode=disable"
rpc:
  listen_on: 0.0.0.0:8021
```

从 `oss` 目录分别开终端运行：

```powershell
# 如已设置，清除以确保使用本地文件；API、RPC 终端各自检查。
Remove-Item Env:ETCD_CONFIG_KEY -ErrorAction SilentlyContinue

# 终端一
go run ./rpc -f rpc/etc/oss.local.yaml

# 终端二
go run ./api -f api/etc/oss.local.yaml
```

本地 YAML 修改后需重启对应进程。设置 `ETCD_CONFIG_KEY` 后启动入口会优先选择 etcd，显式传入 `-f` 也不会强制使用文件。`OSS_ENDPOINT`、`OSS_FILE_URL`、`POSTGRES_DSN` 环境变量也可能覆盖文件中的对应项。

## 7. 并发、超时与数据边界

| 项目 | 当前实现 |
| --- | --- |
| admin 导出任务 | 总期限 40 秒，CRM 子调用 22 秒，OSS 上传子调用 12 秒 |
| CRM 流 | 20 秒，每次数据库查询 5 秒 |
| Redis 操作 | 2 秒；租户锁 TTL 60 秒，无续租 |
| 并发 | admin、CRM 各进程最多 2 个导出；Redis 额外限制同厅互斥 |
| 数据量 | 最多 5000 行，每批查询 100 个 ID，CSV 最多 32 MiB |
| CSV 防护 | 标准 CSV 转义；公式前缀和编号等字段按既有规则保护；不输出密码等非白名单字段 |
| 联系方式 | 当前导出中联系方式为脱敏标记，未绑定值使用缺失标记 |
| 一致性 | 固定 ID 集合后分批读取，不持有完整快照事务；选中对象被删除等情况可能导致导出失败 |
| 取消清理 | 临时文件与锁按 defer 清理；上传成功但响应未交付时可能留下对象 |

链接过期不代表对象已删除。专用桶应另行配置生命周期回收，例如保留一天；本次只创建并检查桶，未配置生命周期。

## 8. 本次故障定位记录

| 现象 | 根因或含义 | 处理 |
| --- | --- | --- |
| 503 `private export dependencies unavailable` | admin 缺少 Redis 或 OSS 地址等依赖配置 | 补充实际启动 YAML 的 MemberExport、OssApiBaseURL |
| 503 `member export dependency failed` | CRM 返回 Unavailable；本次发现 CRM 未配置 Core | 补充 OperatorCoreRpc 并重启 CRM |
| 401 `export authentication failed` | 本次发现 CRM 再调用 Core 时遗漏客户端 IP | 补充 metadata 透传，并通过回归测试 |
| 400 `OSS CSV upload rejected` | OSS 不接受 member_export 场景或 CSV | 增加场景、csv 后缀及私有桶映射 |
| 连接 127.0.0.1:9200 被拒绝 | 该本机端口无 MinIO 服务 | 改用实际可达的 MinIO 地址 |
| 12 秒后 context canceled | admin 上传子调用超时并取消；本次检查发现存储域名解析失败 | 修复 DNS 或改用实际 S3 地址 |
| HTTPS 请求失败 | 192.168.10.220:9200 提供 HTTP | endpoint 和 file_url 改为 HTTP，健康检查返回 200 |
| 500 `NoSuchBucket`，admin 返回 502 | MinIO 上不存在配置所指向的桶 | 已创建 member-export-private |
| 127.0.0.1:4317 refused | OpenTelemetry 收集器不可达 | 单独配置或启动追踪收集器，与 NoSuchBucket 分开处理 |

admin 会把 OSS HTTP 5xx 转为 502 `OSS CSV upload rejected`，所以需要继续查看 OSS 同一次请求的真实异常。Core 的 createErrorLog / createAdminActionLog 是记录这些业务失败，不代表 Core 自身发生同样故障。不同服务的 trace 不一定相同，排查应同时结合时间、路径和调用链。

### 连通性检查

```powershell
Resolve-DnsName <存储域名>
curl.exe --noproxy "*" -i --connect-timeout 5 http://192.168.10.220:9200/minio/health/live
curl.exe --noproxy "*" -i --connect-timeout 5 http://192.168.10.220:9200/member-export-private
```

健康检查应为 200；私有桶的匿名访问应被拒绝。若出现 NoSuchBucket，需要在相同 endpoint、相同账号权限范围下确认桶名和实际存在情况，修改 YAML 不会自动创建桶。

## 9. 已验证结果与后续验收

2026-11-19 本次已完成：

- CRM 客户端 IP 透传修复；`go test -mod=readonly ./pkg/memberexport ./service/crm/rpc/internal/logic/member` 通过。
- MinIO `http://192.168.10.220:9200/minio/health/live` 返回 200。
- 创建 `member-export-private` 桶；GetBucketPolicy 返回 NoSuchBucketPolicy，匿名桶访问返回 403。
- 已调整本地 OSS 场景、后缀、私有桶和 Core 配置。

尚需完整请求验收：重试导出，确认响应 code 为 0、visibility 为 private、key 属于当前厅、签名链接可以下载；分别验证空结果表头文件与有数据文件。另需验证链接到期后的访问、并发租户锁、对象生命周期及实际部署的权限配置。

当前观察到 OSS HTTP 错误日志会输出 Authorization 和 multipart 内容，操作日志也可能保存响应正文；上线前应处理这些日志，避免记录令牌、CSV 内容及签名 URL。本文不将日志脱敏描述为已完成能力。

## 10. 实现入口

以下路径以各仓库在同一 p9 工作目录为前提：

- [导出 HTTP 逻辑](../../operator-admin-api/internal/logic/member/manage/export_logic.go)
- [CSV 上传及私有响应校验](../../operator-admin-api/internal/logic/member/manage/export_oss.go)
- [Redis 导出锁](../../operator-admin-api/internal/logic/member/manage/export_lock.go)
- [CRM CSV 流](../../operator-crm/service/crm/rpc/internal/logic/member/export_logic.go)
- [CRM 二次鉴权及 IP 透传](../../operator-crm/pkg/memberexport/csv.go)
- [OSS 上传实现](../../oss/api/internal/logic/upload/upload_logic.go)
- [OSS 存储配置选择](../../oss/api/internal/svc/service_context.go)
- [S3 上传与签名](../../oss/common/oss/s3.go)
- [导出 API 详细说明](../../operator-admin-api/docs/member-export-v2.md)
- [OSS 公共 API 文档](oss-api.md)


启用 include_demo 需要同时更新 operator-admin-api 和 CRM RPC，先部署 CRM，再部署 admin；旧 CRM 不识别该字段时仍按原规则排除试玩。
