# Log Center 部署与故障排查

## 启动与模式

1. 全新部署在 Doris 的 `ns9_statistics` 数据库执行 [Doris 建表脚本](../internal/ingest/bootstrap_doris.sql)。已有环境按编号应用尚未执行的增量迁移，核对三列唯一键、月分区和目录明细列。
2. 在 `SecretsEtcd.Key` 指定的 YAML 中配置 `doris_dsn` 和 `mongo_uri`。本机配置可用 `Ingest.MongoURI` 提供后备地址。启用上报时，RPC 在 `Ingest.MongoDatabase` 中幂等创建集合和索引，并补齐缺失的审计目录项。默认库名为 `log_center`。Doris 账号需能读写两张事件表。
3. 配置 [RPC YAML](../rpc/etc/log_center.yaml) 中的 `Ingest.Mode` 和实例唯一的 `EventNodeID`。Kafka 模式启动时检查配置的 Topic。缺失时用 Kafka 集群的默认分区数和副本数创建，因此需要创建权限。也可预建 Topic 并为运行账号配置读写及消费组权限。内存模式使用 `Ingest.Memory.QueueCapacity`。Compose 启动包含统一 worker 的 RPC。
4. 容器的停止宽限期应覆盖 `Ingest.ShutdownTimeout` 和 RPC 关闭时间。默认容器宽限期为 40 秒。纯内存模式超时或进程崩溃时，尚未写入 MongoDB 的事件无法恢复。

本机 Docker Desktop 可通过以下命令启动 MongoDB。具名卷保留数据，端口仅绑定到本机。

```powershell
docker run -d --name p9-log-center-mongodb --restart unless-stopped -p 127.0.0.1:27017:27017 -v p9-log-center-mongodb-data:/data/db mongo:8.0
```

宿主机 RPC 使用 `mongodb://127.0.0.1:27017` 和本地 etcd `127.0.0.1:12379`。容器化 RPC 使用容器可达的 MongoDB 地址。

## 从 PostgreSQL 迁移

停止旧版消费后，在新版 RPC 首次初始化 MongoDB 审计目录前执行一次迁移。迁移命令从 etcd 读取旧版 `postgres_dsn`，以只读事务复制目录原 ID、规则和启用状态，以及已有保留边界和待补写 Doris 的事件。新版 RPC 使用原 Kafka 消费组和 offset。仅保存在历史 PG 或 Doris 的事件，如需在审计接口查询，须先导入 MongoDB。

```powershell
go run ./cmd/migrate-postgres
go run ./cmd/migrate-postgres -apply -mongo-uri mongodb://127.0.0.1:27017
```

第一条命令只统计待迁移数据。第二条写入目标 MongoDB 并保留源库数据。完成后 RPC 的凭据只需保留运行时使用的字段。

## 从旧消费组切换

1. 停止旧 PG 和 Doris 消费者并记录各组在 broker 上最终提交的每分区下一条 offset。旧版本停机时中止的批次由新组重放。旧 producer 可在协调 offset 的过程中继续写入。
2. 在新组未运行时，将新组的每分区起点设为 `log-center-postgres-v1` 和 `log-center-doris-v1` 对应提交位置中的较小值。缺少提交位置时使用最早保留位置，并核查是否需要从归档补齐。核对重叠区间历史 Doris 键和 PG 的 `event_id / operator_code / occurred_at`，提前修复冲突键。
3. 用新组启动 RPC，观察 lag、保留缺口、持久化拒绝、Doris 待写量和双库对账。旧消息中的分类快照及快照别名仍可读取。下线旧部署留存的消费者实例，避免继续消费。
4. Kafka 切到内存前，先停 Kafka 新写入并消费、提交至各分区末尾。反向切换前先关闭内存接收并确认排空。

## 批处理、字段与状态

从批次首条事件计时，达 `BatchSize` 或 `FlushInterval` 立即 flush。内存队列整批接收或返回 `ResourceExhausted`。Kafka 超出并发上限也返回 `ResourceExhausted`，broker 超时按接收结果未知处理。重试使用原事件 ID。

| 输入 | 写入规则 |
|---|---|
| `event_id`、站点、时间 | MongoDB 使用事件 ID 作为 `_id` 并保存消息指纹，Doris 使用固定的 ID、站点和 UTC 毫秒键。无站点用空字符串。 |
| `CatalogID`、`apiDesc` | worker 按目录 ID 或来源和动作键批内去重查询，校验启用状态、来源和类型。分类使用同一批次快照，SDK 的描述参数原样绑定为 `description_key`。 |
| 扩展数据、快照和会话 ID | MongoDB 保留规范化事件 JSON 字节和 BSON 查询明细，Doris 使用合法 JSON 文本。沿用脱敏和明细会话 ID 提取规则。 |

| 状态 | 处理与提交 |
|---|---|
| 目录暂时不可用 | 保留批次并重试，Kafka 不推进。 |
| 单条永久校验失败 | 剔除该条，Kafka 拒绝结果按 topic、partition、offset 持久化后才能越过。 |
| MongoDB 写入失败 | 批次重试，Kafka 不推进。已落库的单条事件按 ID 和指纹复用。 |
| MongoDB 已写，Doris 待写 | 用 MongoDB 保存的事件快照重试 Doris 两张表，Kafka 不推进。 |
| 双库确认后提交失败 | 重试提交，重放从 MongoDB 事件及补写状态恢复。 |
| 停机 | 关闭入口、停止 Kafka 新拉取、flush 并提交已接管的批次。超时后 Kafka 未提交消息重放，MongoDB 待写 Doris 记录由 worker 恢复。 |

MongoDB 事件记录承担长期 ID 去重，清理前需考虑 Kafka 重放窗口。

## Etcd 凭据

Log Center 在启动时读取 `SecretsEtcd.Key` 指向的单个 YAML 文档。`SecretsEtcd.Hosts` 默认是 `127.0.0.1:12379`，可用逗号分隔的 `ETCD_ENDPOINTS` 覆盖。etcd 启用认证时，可在 `SecretsEtcd` 下配置 `User` 和 `Pass`，也可沿用进程环境中的 `ETCD_USERNAME` 和 `ETCD_PASSWORD`。账号需有对应键的读权限。旧配置的 `SecretsEtcdEndpoints` 和 `SecretsEtcdKey` 仍可用。

启用服务注册时，go-zero 使用顶层 `Etcd.Hosts` 和 `Etcd.Key`。etcd 启用认证时，可在 `Etcd` 下配置 go-zero 的 `User` 和 `Pass`，账号需有注册前缀的写权限。Core 的查询 RPC 地址由 `LogCenterRpc` 配置。

部署时按下表为当前环境准备各 Etcd 键的 YAML 内容。可用 `etcdctl put <键名> < <文件.yaml>` 导入（POSIX Shell）。

| 默认键 | YAML 字段 |
|---|---|
| `/log-center/secrets-rpc` | `signing_key`、`reporters`、`doris_dsn`、`mongo_uri` |

`remark` 和 `debug` 可作为备注字段，凭据读取器会忽略它们。RPC 在启动时统一读取两库 DSN。`reporters` 登记允许上报的 `source`，可用 `site_code` 限制站点。只配置来源时可用空对象。签名密钥至少 32 字节，由 RPC 实例共享，轮换前处理完待重试凭证。

Core API 可通过 `LogCenterRpc.Endpoints` 直连本节点的 Log Center RPC。同一 Docker 网桥内可使用 `log-center-rpc:19089`，共用网络命名空间时可使用 `127.0.0.1:19089`。查询 RPC 依赖 Core API 校验管理员权限并传入查询范围，Log Center RPC 端口仅供受信任的内部服务访问。


按表配置 Etcd 后再启动新版。凭据更新后重启相关进程。RPC 监听回环地址，调用方需要与 Log Center 共享网络命名空间。

## 总站与分站 Compose 部署

总站和每个接入的分站各运行一个 `log-center-rpc`。每个节点的两个 Core 进程与本节点的日志 RPC 共用 `core-rpc` 的网络命名空间，因此都能访问 `127.0.0.1:19089`。各实例使用同一个 Kafka Topic、同一套审计 MongoDB 和 Doris。Kafka 模式下，各 RPC 实例的后台 worker 加入同一个消费组。按实例累计两库的连接池上限，避免六个分站同时接入后超出数据库连接预算。

| 部署目录 | Core API 端口 | Core RPC 端口 | `EventNodeID` 示例 |
| --- | --- | --- | --- |
| `deploy/platform` | `18000` | `19000` | `0` |
| `deploy/operator/node01` | `38000` | `39000` | `1` |
| 其余分站 | 保留各节点现有端口 | 保留各节点现有端口 | `2` 到 `6` |

`EventNodeID` 在所有写入同一套审计表的日志 RPC 实例中唯一，范围为 `0–1023`。上表编号使用前先核对占用情况。

### Compose 网络

在分站 Compose 的 `services` 下添加以下服务。总站如已定义同名服务，沿用其挂载和网络配置。示例假定每个项目的 Core RPC 服务名均为 `core-rpc`。

```yaml
log-center-rpc:
  image: ${DOCKER_REPO:-192.168.10.220:5000/p9}/log-center-rpc:${VERSION:-1.0.0}
  restart: unless-stopped
  network_mode: "service:core-rpc"
  volumes:
    - ./etc/log-center/log_center.yaml:/app/etc/log_center.yaml:ro
  command: ["-f", "/app/etc/log_center.yaml"]
```

1. 将 `core-api` 改为 `network_mode: "service:core-rpc"`，保留原镜像、配置挂载和依赖。
2. 删除 `core-api` 上的 `networks` 和 `ports`，将原 HTTP 端口映射移到同项目的 `core-rpc.ports`。`node01` 示例为 `"38000:38000"`，总站为 `"18000:18000"`。保留 `core-rpc` 原有的 RPC 端口映射和网络。
3. 从 [RPC 配置模板](../rpc/etc/log_center.yaml) 准备 `./etc/log-center/log_center.yaml`，设 `ListenOn: 127.0.0.1:19089`，分配 `EventNodeID`，并启用 `Reporting.Enabled` 和 `AuditQuery.Enabled`。部署 Etcd 示例地址为 `http://192.168.10.220:2379`。检查该网络命名空间能访问 Etcd、Kafka 和凭据里配置的两个审计数据库地址。

### Core 配置

在 `etc/core/core-api.yaml` 中，将 `CoreRpc.Endpoints` 改为本节点的回环地址。总站示例为 `127.0.0.1:19000`，`node01` 为 `127.0.0.1:39000`。再加入查询配置：

```yaml
LogCenterRpc:
  # Endpoints:
  #   - 127.0.0.1:19089
  Etcd:
    Hosts:
      - 127.0.0.1:12379
    Key: log-center-rpc
  NonBlock: true
  Timeout: 3000
```

总站使用 `PartnerMode: "off"`，分站使用 `PartnerMode: "on"`。两者通过回环地址调用查询 RPC。查询用户通过各自的 Core 登录，列表和详情分别按角色授权。

Core 登录当前沿用原有登录日志。Log Center 查询可用于读取已入库的审计事件。

### 切换与验证

在对应节点的 Compose 目录执行。先准备凭据和配置，再切换。重建 Core 容器期间该节点会短暂中断。

```sh
docker compose config -q &&
docker compose pull log-center-rpc &&
docker compose stop core-api log-center-rpc &&
docker compose up -d --force-recreate core-rpc core-api log-center-rpc

docker compose ps -a core-rpc core-api log-center-rpc
docker compose logs --tail=50 log-center-rpc
```

在 Linux 宿主机验证监听实际出现在当前 `core-rpc` 的网络命名空间：

```sh
pid=$(docker inspect -f '{{.State.Pid}}' "$(docker compose ps -q core-rpc)")
nsenter -t "$pid" -n ss -lnt | grep ':19089'
docker compose logs -f --tail=0 core-rpc log-center-rpc
```

使用 Core 的 Bearer Token 查询已入库的历史事件。详情路径和权限见 [审计查询接口](../../project-resources/docs/log-center-api.md)。

旧部署完成验证后，可停止并移除仍存在的 `log-center-api`、`log-center-platform-port` 和 `log-center-operator-port` 容器，再从原 Compose 删除对应服务块。保留日志 RPC。

### 重建容器后连接被拒绝

`network_mode: "service:core-rpc"` 关联的是具体容器的网络命名空间。重建 `core-rpc` 时一起重建 `log-center-rpc` 和 `core-api`。若日志 RPC 已显示启动，但上面的 `ss` 在当前分站 Core RPC 中查不到监听，先核对 Compose 网络设置，再用下面的命令重新挂接日志 RPC：

```sh
docker compose up -d --no-deps --force-recreate log-center-rpc
```

若 `core-api` 也仍挂在旧命名空间，按相同方式重建 `core-api`。用 `--tail=0` 跟踪新请求，避免把此前的 `connection refused` 当作切换后的结果。

## 构建与启动

参考 Core 服务，在 `log-center` 目录构建并推送 RPC 镜像。

```sh
make docker
make publish-docker
```

独立宿主机网络部署使用仓库自带的 `deploy/compose.yaml`。按上节把日志 RPC 加入 Core Compose 时，跳过这里的独立 Compose 启动命令。

在 Linux 服务器上保留 `deploy/compose.yaml` 和它引用的 RPC 配置的相对路径。按服务器环境准备 Etcd、Kafka、MongoDB 和 Doris 后，在服务器的 `log-center` 目录创建或更新容器。

```sh
docker compose -f deploy/compose.yaml up -d --pull always --remove-orphans
```

Compose 使用 Linux 宿主机网络，使配置里的回环地址能够访问宿主机上的依赖和 RPC。调用上报 RPC 的业务服务也须共享该网络命名空间。`DOCKER_REPO` 和 `VERSION` 默认与 Core 的构建目标一致。覆盖 Make 参数时，在服务器上为 Compose 设置相同的环境变量。

构建并启动。服务的配置路径均可用 `-f` 覆盖。

```sh
make build-linux
./log_center_rpc -f rpc/etc/log_center.yaml
```

后台 worker 由 RPC 进程启动。共用网络命名空间时，RPC 可监听 `127.0.0.1:19089`。独立容器部署时，可让 Log Center 与调用方加入同一个受控 Docker 网桥，并设置 `ListenOn: 0.0.0.0:19089`。调用方使用 Compose 服务名和端口（例如 `log-center-rpc:19089`），容器间调用无需发布宿主机端口。上报按来源和站点校验，查询权限由 Core API 校验。监控监听默认绑定回环地址。

## 已有审计表升级

已有库先暂停 Log Center RPC，再升级两边表结构。若旧库尚未添加分类列，先执行对应的 002 脚本。

- MongoDB 核对 `audit_events`、`ingest_rejections`、`api_event_catalog` 和 `audit_retention` 集合。目录上的 `source_action` 唯一索引与数值 `_id` 保证来源动作键和目录 ID 稳定。审计列表、详情和汇总均从 MongoDB 读取。只启用审计查询的 RPC 实例无需配置 `doris_dsn`。
- Doris 确认旧表的 `light_schema_change` 已启用，再执行 `internal/ingest/migrations/003_doris_audit_events_storage.sql`。旧表的 `site_code` 已经是 NOT NULL。完成表名迁移后，对仍使用 `site_code` 的 `ns9_statistics.audit_events` 执行 `internal/ingest/migrations/004_doris_audit_events_operator_code.sql`。切换时暂停 RPC，执行 DDL 并核对列名、唯一键与分桶定义，再启动新版服务。脚本逐条重命名列和表，若中途失败，先用 `SHOW CREATE TABLE` 核对已完成的步骤，再执行剩余语句。

新库直接使用两边的 001 建表脚本（按环境调整 Doris DDL 的分桶和副本数）。两边核对表名、字段和约束后启动新版进程。快照字段在 Kafka 和 HTTP 统一使用 `before_snapshot`、`after_snapshot`。新库还需应用两侧明细表和后续迁移。

升级 PostgreSQL 与 Doris 明细表、查询授权和增强配置见[业务事件 SDK 与 DDL](../README.md#business-event-sdk-and-schema-upgrade)。

### 保留边界

MongoDB 的 `audit_retention` 集合通过 `_id: "singleton"` 记录 `retained_from`。迁移时只复制已设置的边界，边界可以向前推进。该字段是历史保留元数据，列表默认查询北京时间当月及前两个自然月。启动时会从已有 MongoDB 文档的事件原文补齐查询字段。

## 监控

服务状态通过 gRPC Health Check 查询。事件拒绝和写入重试通过服务日志排查。

## 故障排查

| 现象 | 检查 |
| --- | --- |
| Core API 读取 Etcd 失败 | 检查容器中的 `ETCD_ENDPOINTS` 覆盖值、挂载配置中的 Etcd 地址，以及账号对查询键的读取权限 |
| 上报未确认 | 检查 RPC 日志、Broker、Topic 和 ISR。确认丢失的上报用原预分配凭证及原数据重试 |
| Kafka 有消息、数据库无记录 | 检查统一消费组的已提交 Offset、积压和 `ingest_rejections` |
| `write` 错误增长 | 检查连接、权限、表结构、PG SQLSTATE 和 Doris 错误号。数据库恢复后当前批次自动重试 |
| `commit` 错误增长 | 检查 Broker 和消费者组协调器。数据库可能已落盘，重启后重放由数据库唯一键去重 |
| `invalid_envelope` 拒绝增长 | 用日志中的 Topic、分区和 Offset 定位消息。修复出错的写入方或消费者兼容性，再恢复消费。记录修复操作 |
| 分站查询 403 或 404 | 检查令牌站点与事件 `siteCode` 是否一致。没有目标站点权限的详情按 404 处理 |
| Doris 日期不符 | 检查上报毫秒时间和 `SHOW PARTITIONS FROM audit_events`，分区按 UTC 日期计算 |

```sql
-- 在 postgres_dsn 指向的站点数据库验证 PG 普通表和幂等键
SELECT relkind FROM pg_class WHERE oid = 'public.audit_events'::regclass;
SELECT pg_get_constraintdef(oid) FROM pg_constraint
WHERE conrelid = 'public.audit_events'::regclass AND contype = 'p';

-- 在 ns9_statistics 验证 Doris 月分区和分桶
SHOW CREATE TABLE audit_events;
SHOW PARTITIONS FROM audit_events;
```

## 尚未实现的生产保护

- **关键操作 Transactional Outbox**。业务事务提交与日志上报之间仍存在崩溃窗口。需要业务侧在同一事务中写 Outbox，再由可靠投递器按持久化的事件凭证重试。SDK 序列化待发送事件是实现工具，业务事务仍需负责原子性。
- **死信与可审计恢复**。坏消息逐条剔除并记录位置与原因。审核补偿和恢复工具尚未实现。
- **端到端对账与保留策略**。Kafka 可能重复投递，PG 以 `event_id` 去重，Doris 依赖 `event_id`、`operator_code` 和 `event_time` 保持稳定。超出 Kafka 保留时间的消息需要备份或对账来源。历史清理策略与可重放窗口仍需一起确定。
- **生产容量与故障演练**。隔离联调覆盖了短时断连和消费者重启。多副本再平衡、Broker 或节点故障、TLS/SASL 接入、密钥轮换与持续压力仍需在实际部署拓扑验证。
- **Kafka 单副本**。目标 Topic 目前为 1 分区、1 副本，`min.insync.replicas=1`。现有 `acks=all` 只能取得该副本的确认，Broker 或磁盘故障期间缺少副本接管。
