# P9 外网基础服务资料

> 资料来源：运维最初提供的 v2_copy 文档，以及后续群聊中的服务交付清单和补充信息。
> 本文区分已提供的连接信息、部署要求和待实地核实事项。未记录任何密码或 Token。

## 1. PostgreSQL

| 项目 | 信息 |
|---|---|
| 部署主机 | ec2-v2-dev-infra-01 |
| 内网地址 | 10.1.122.92 |
| 端口 | 5432 |
| 运维沟通版本 | PostgreSQL 16；Infra01 实测 16.16 |
| 已提供的连接账号 | crm |
| 访问范围 | App 服务器安全组 |

### 数据库

| 数据库 | 来源及状态 |
|---|---|
| crm | 最初连接资料中列出 |
| p9_platform | 后续新增数据库清单中列出 |
| p9_operator_node01 | 后续新增数据库清单中列出 |
| p9_operator_node02 | 后续新增数据库清单中列出 |
| temporal_operator_node01 | Temporal 部署要求指定，实际创建状态待核实 |
| temporal_operator_node02 | Temporal 部署要求指定，实际创建状态待核实 |

PostgreSQL 5432 应在 Infra01 对 App 服务器安全组开放；不需要在 App01 单独开放该端口。数据库账号、权限及实际数据库列表需要登录服务器后核实。

## 2. Redis

| 项目 | 信息 |
|---|---|
| 部署主机 | ec2-v2-dev-infra-01 |
| 内网地址 | 10.1.122.92 |
| 端口 | 6379 |
| 运维沟通版本 | Redis 7；Infra01 实测 7.4.12 |
| 认证方式 | 密码认证 |
| 访问范围 | App 服务器安全组 |

Infra01 实测 Redis 7.4.12。Compose 发布 6379（未指定 host_ip）和 6380（绑定 10.1.122.92）；Redis ACL 用户、Key 范围、6379/6380 的具体用途及持久化策略仍待核实。

## 3. Kafka

### 3.1 Broker 集群

后续服务交付清单列出一套三节点 KRaft 集群：

| Broker | 主机 | 内网 IP | 端口 | Node ID |
|---|---|---|---:|---:|
| Broker 1（Main） | ec2-v2-dev-infra-01 | 10.1.122.92 | 9092 | 1 |
| Broker 2（Node01） | ec2-v2-dev-app-01 | 10.1.122.84 | 9092 | 2 |
| Broker 3（Node02） | ec2-v2-dev-app-02 | 10.1.122.198 | 9092 | 3 |

- 集群模式：KRaft。
- 运维沟通版本：Kafka 3.8.0；Infra01 容器内实测 3.8.0。
- 当前业务 CLIENT 使用 `SASL_PLAINTEXT` / `SCRAM-SHA-512`，不启用 TLS（2026-12-04 运维反馈三节点官方 CLI 认证成功；2026-12-07 App01 容器配置实测一致）。CONTROLLER、INTERNAL 仍使用 SSL（App01 实测）。12 月 3 日的 SASL_SSL 记录为历史配置，最新核查及 ACL 规则见第 17 节。
- Infra01 实测 Node ID 为 1，角色为 broker,controller；Controller Quorum Voters 指向三台规划节点。Infra01 的 advertised.listeners、监听协议及数据目录已核实，集群 ID、其他 Broker 实际配置和整体集群状态仍待核实。

### 3.2 钱包消息要求与 Topic 规划

以下是目前讨论中提出的钱包消息配置要求，不能据此认定 Topic 和 Broker 配置已经完成：

- Topic 副本数：3。
- min.insync.replicas：2。
- 生产者 acks：all。
- 钱包消息永久保留，不设置自动过期时间。
- 测试环境两个分站运行节点共用一套 Kafka 集群，钱包 Topic 按运行节点区分。

| 运行节点 | Topic 规划 | 分区数 | 副本数 |
|---|---|---:|---:|
| App01 / operator-node01 | p9-operator-node01-wallet-events | 32 | 3 |
| App02 / operator-node02 | p9-operator-node02-wallet-events | 32 | 3 |

钱包当前消费者使用固定 Partition，并通过 PostgreSQL Checkpoint 管理消费进度，没有使用 Kafka Consumer Group。后续核查 Topic 和消费者配置时，应保留这一实现背景，不要将 Consumer Group 误记为钱包当前已使用的机制。

活动、任务等业务按业务类型划分 Topic；是否使用 Consumer Group 由具体消费者实现决定。业务账号按 Topic、Consumer Group、Transactional ID 前缀隔离，规则见第 17 节；实际资源授权仍需在部署验证中确认。

## 4. Kafbat UI

| 项目 | 信息 |
|---|---|
| 产品 | Kafbat UI |
| 管理地址 | https://kafbat-ui-v2.ecosysoft.com |
| 访问端口 | 443 |
| 管理账号 | p9_kafbat_admin |
| 用途 | Kafka 集群 Web 管理界面 |
| 部署主机 | ec2-v2-dev-infra-01（第一轮容器核查已确认） |

后续群聊交付清单已提供管理页面地址和账号。Infra01 已发现 Kafbat UI 容器（镜像 Tag 为 `v1.5.1`，宿主机 `10.1.122.92:8085`）。2026-12-03 第四轮历史核查确认其 bootstrap servers 为 `10.1.122.92:9092`、`10.1.122.84:9092`、`10.1.122.198:9092`，使用 SASL_SSL 和 SCRAM-SHA-512，Truststore 类型为 PKCS12。该 SASL_SSL 配置是历史快照；CLIENT 协议已调整，Kafbat 当前配置与连接状态尚未重新核实。

## 5. Doris

| 项目 | 信息 |
|---|---|
| 部署主机 | ec2-v2-dev-infra-01（来自最初服务器资源清单） |
| 内网地址 | 10.1.122.92 |
| MySQL 协议端口 | 9030 |
| 账号 | root |
| 部署组件 | FE / BE |
| 数据库 | ns9_statistics |

群聊已反馈 ns9_statistics 数据库创建成功。Infra01 已发现 Doris FE/BE 容器，镜像 Tag 分别为 `fe-2.1.7` 和 `be-2.1.7`，均使用 host 网络模式；实际软件版本、集群成员及数据库状态仍待核实。

## 6. MinIO

| 项目 | 信息 |
|---|---|
| 控制台 | https://minio-v2.ecosysoft.com/ |
| S3 API | https://s3-v2.ecosysoft.com |
| 管理账号 | p9_minio_admin |
| 用途 | 对象存储控制台及 S3 兼容 API |
| 部署主机 | ec2-v2-dev-infra-01（第一轮容器核查已确认） |

群聊反馈 MinIO UI 和 S3 API 地址已提供，可以验收。Infra01 已发现 MinIO 容器（自定义镜像 Tag 为 `dev-20260212-7aac2a2`），容器内版本输出为 DEVELOPMENT.2026-02-12T20-18-48Z（Commit `7aac2a2c5b7c882e68c1ce017d8256be2feea27f`），数据挂载目录为 `/data/minio`，宿主机发布端口为 9000、9001；Bucket、内部访问地址及域名反向代理关系仍待核实。

## 7. etcd

| 项目 | 信息 |
|---|---|
| 管理界面 | https://etcd-ui-v2.ecosysoft.com/login |
| 管理账号 | p9_etcd_admin |
| 用途 | etcd 管理界面 |
| 服务端部署位置 | ec2-v2-dev-infra-01（第一轮已发现 `p9-etcd` 容器） |

群聊反馈 etcd UI 已部署并可以验收。第一轮核查已在 Infra01 发现 etcd 服务端容器（镜像 Tag 为 `3.6.17`）及 etcd UI 容器；服务端宿主机发布端口为 2379，数据目录为 `/data/etcd`。etcd 成员列表、集群状态、TLS/认证及管理域名的反向代理关系仍待核实。

## 8. 版本信息汇总

| 服务 | 运维沟通中提及的版本 | Infra01 实测镜像 Tag | 容器内版本输出 |
|---|---|---|---|
| PostgreSQL | 16 | `postgres:16` | PostgreSQL 16.16（Debian 16.16-1.pgdg13+1） |
| Redis | 7 | `redis:7` | Redis 7.4.12 |
| Kafka | 3.8.0 | `apache/kafka:3.8.0` | Kafka 3.8.0 |
| Doris FE | 未提供 | `apache/doris:fe-2.1.7` | 尚未查询 |
| Doris BE | 未提供 | `apache/doris:be-2.1.7` | 尚未查询 |
| Kafbat UI | 未提供 | `ghcr.io/kafbat/kafka-ui:v1.5.1` | 尚未查询 |
| MinIO | 未提供 | `p9-local/minio-community:dev-20260212-7aac2a2` | DEVELOPMENT.2026-02-12T20-18-48Z，Commit `7aac2a2c5b7c882e68c1ce017d8256be2feea27f` |
| etcd | 未提供 | `p9-local/etcd:3.6.17` | etcd 3.6.17（Git SHA `0689586`） |
| etcd UI | 未提供 | `p9-local/etcd-ui:20261201-authfix` | 尚未查询 |

镜像 Tag 与容器内实际版本分别记录；未执行版本查询的服务不根据镜像 Tag 推断精确应用版本。



## 9. Infra01 实地核查记录（第一轮）

> 核查时间：2026-12-03 15:14:38（服务器本地时间，UTC+08:00）
> 证据来源：服务器上的 `docker ps -a`、`docker images`、`docker inspect`、`ss -lntup` 和 Compose 文件路径扫描结果。
> 本节记录已观察到的容器运行信息和挂载关系；尚未读取 Compose 文件正文或应用配置中的敏感参数。

### 9.1 容器与 Compose 项目

| 服务 | 容器名称 | 镜像 Tag | 状态 | Compose 文件 |
|---|---|---|---|---|
| PostgreSQL | crm-data-postgres-1 | `postgres:16` | Up 9 days | `/opt/crm-data/docker-compose.yml` |
| Redis | crm-data-redis-1 | `redis:7` | Up 5 days | `/opt/crm-data/docker-compose.yml`、`/opt/crm-data/docker-compose.redis-security.yml` |
| Kafka | p9-kafka-main | `apache/kafka:3.8.0` | Up 6 days | `/docker/p9/kafka/docker-compose.yml`、`/docker/p9/kafka/docker-compose.security.yml` |
| Doris FE | crm-data-doris-fe-1 | `apache/doris:fe-2.1.7` | Up 9 days | `/opt/crm-data/docker-compose.yml` |
| Doris BE | crm-data-doris-be-1 | `apache/doris:be-2.1.7` | Up 9 days | `/opt/crm-data/docker-compose.yml` |
| etcd | p9-etcd | `p9-local/etcd:3.6.17` | Up 4 hours | `/docker/p9/etcd/docker-compose.yml` |
| etcd UI | p9-etcd-ui | `p9-local/etcd-ui:20261201-authfix` | Up 4 hours (healthy) | `/docker/p9/etcd-ui/docker-compose.yml` |
| Kafbat UI | p9-kafbat-ui | `ghcr.io/kafbat/kafka-ui:v1.5.1` | Up 2 days | `/docker/p9/kafbat/docker-compose.yml` |
| MinIO | p9-minio | `p9-local/minio-community:dev-20260212-7aac2a2` | Up 25 hours (healthy) | `/docker/p9/minio/docker-compose.yml` |

Compose 标签显示 Kafka 和 Redis 分别叠加了安全配置 Compose 文件。当前有效配置仍需在后续检查 Compose 正文和运行参数后确认。

服务器的 `/root/` 下还发现多份 PostgreSQL、Redis 和 Kafka 的历史 Compose 备份文件。本轮未读取、执行或修改这些备份，也未将其视为当前生效配置。

### 9.2 宿主机挂载与数据目录

| 服务 | 宿主机路径 / Docker Volume | 容器路径 | 当前观察 |
|---|---|---|---|
| PostgreSQL | `/data/postgres` | `/var/lib/postgresql/data` | Bind mount |
| Redis | `/data/redis` | `/data` | Bind mount |
| Redis | `/docker/p9/redis/config` | `/etc/redis` | Bind mount |
| Kafka | `/data/kafka-v2` | `/var/lib/kafka/data` | Bind mount |
| Kafka | `/docker/p9/kafka/secrets` | `/etc/kafka/secrets` | Bind mount；不读取密钥内容 |
| Kafka | Docker Volume `2f97d24c5d2a84ab2ad93f688fe223dc4055457f1cb62d2b7b9373ded98f95f1` | `/mnt/shared/config` | 匿名 Docker local volume，实际用途待核实 |
| Kafka | `/docker/p9/kafka/security-entrypoint.sh` | `/opt/p9/security-entrypoint.sh` | Bind mount |
| Doris BE | `/data/doris-be/storage` | `/opt/apache-doris/be/storage` | Bind mount |
| Doris BE | `/data/doris-be/conf/be.conf` | `/opt/apache-doris/be/conf/be.conf` | Bind mount |
| Doris FE | `/data/doris-fe/meta` | `/opt/apache-doris/fe/doris-meta` | Bind mount |
| Doris FE | `/data/doris-fe/conf/fe.conf` | `/opt/apache-doris/fe/conf/fe.conf` | Bind mount |
| etcd | `/data/etcd` | `/var/lib/etcd` | Bind mount |
| etcd | `/docker/p9/etcd/tls` | `/etc/etcd/tls` | Bind mount；不读取私钥内容 |
| Kafbat UI | `/docker/p9/kafbat/application.yml` | `/etc/kafbat/application.yml` | Bind mount |
| Kafbat UI | `/docker/p9/kafbat/secrets/truststore.p12` | `/etc/kafbat/secrets/truststore.p12` | Bind mount；不读取证书/密钥内容 |
| MinIO | `/data/minio` | `/data` | Bind mount |
| etcd UI | Docker Volume `p9-etcd-ui-data` | `/app/data` | Named volume |

### 9.3 已观察到的端口监听与映射

| 服务 | 宿主机监听 / 发布端口 | 绑定地址 | 说明 |
|---|---|---|---|
| PostgreSQL | 5432 | `0.0.0.0`、`::` | Docker 发布端口；监听所有 IPv4/IPv6 接口 |
| Redis | 6379 | `0.0.0.0`、`::` | Docker 发布端口；监听所有 IPv4/IPv6 接口 |
| Redis | 6380 | `10.1.122.92` | Docker 发布端口；具体用途待核实 |
| Kafka | 9092、9093、9094 | `10.1.122.92` | Docker 发布端口；各 Listener 的协议和用途待检查配置 |
| etcd | 2379 | `10.1.122.92` | Docker 发布端口；容器端口 2380 未见宿主机发布 |
| etcd UI | 8081 | `10.1.122.92` | Docker 发布端口 |
| Kafbat UI | 8085 | `10.1.122.92` | Docker 发布端口 |
| MinIO | 9000、9001 | `10.1.122.92` | Docker 发布端口 |
| Doris FE | 9030、9020、9010、8030 | `*` / `10.1.122.92` | `ss` 显示宿主机监听进程为 `java`；容器端口发布模式待检查 |
| Doris BE | 9060、9050、8040、8060 | `*` | `ss` 显示宿主机监听进程为 `doris_be`；容器端口发布模式待检查 |

另外，宿主机 SSH 监听 TCP 22。PostgreSQL 5432 和 Redis 6379 绑定所有 IPv4/IPv6 接口，只能说明主机本地监听范围较宽；是否能从其他主机或公网访问，还取决于 AWS 安全组、网络 ACL 和主机防火墙。本轮没有核实这些规则，不作公网可达性判断。

第一轮未取得 Doris 的网络模式；第二轮通过 Docker Inspect 已确认 Doris FE/BE 均使用 `host` 网络模式。

### 9.4 第一轮尚未确认

- PostgreSQL、Redis、Kafka、Doris、MinIO 的容器内精确软件版本。
- PostgreSQL 数据库、角色和权限的实际清单。
- Redis ACL、6379/6380 的具体用途及认证配置。
- Kafka Node ID、Cluster ID、listeners、advertised.listeners、KRaft quorum、Topic、ISR、ACL 和数据保留策略。
- Doris FE/BE 的网络模式、集群成员和数据库状态。
- etcd 成员列表、TLS/认证配置及集群健康状态。
- Kafbat UI 实际连接的 Kafka 集群和认证方式。
- AWS 安全组、网络 ACL 和主机防火墙规则。
- Compose 文件正文、非敏感配置参数和各服务日志目录。

后续检查只读取必要的配置项；不得输出密码、Token、私钥、证书私钥或 truststore 内容。

## 10. Infra01 实地核查记录（第二轮）

> 核查时间：2026-12-03；以本轮用户提供的服务器命令输出为准。
> 本轮检查容器运行参数、指定服务版本、配置文件清单和数据目录所在文件系统。未读取配置文件正文、环境变量值或密钥内容。

### 10.1 容器网络、重启策略与 Healthcheck

| 服务 | Network Mode | Restart Policy | Healthcheck |
|---|---|---|---|
| PostgreSQL | `crm-data_default` | always | 未配置 |
| Redis | `crm-data_default` | always | 未配置 |
| Kafka | `p9-kafka-net` | always | 未配置 |
| Doris FE | `host` | always | 未配置 |
| Doris BE | `host` | always | 未配置 |
| etcd | `p9-etcd-net` | always | 未配置 |
| etcd UI | `p9-etcd-net` | unless-stopped | healthy |
| Kafbat UI | `kafbat_default` | unless-stopped | 未配置 |
| MinIO | `p9-minio-net` | unless-stopped | healthy |

“未配置”表示容器没有配置 Docker Healthcheck，不代表应用本身不健康。Doris FE/BE 使用 host 网络模式，与宿主机直接观察到 Doris 进程监听端口的现象一致。

### 10.2 容器内精确版本

- PostgreSQL：`postgres --version` 输出 16.16（Debian 16.16-1.pgdg13+1）。
- Redis：`redis-server --version` 输出 7.4.12。
- Kafka：`kafka-topics.sh --version` 输出 3.8.0。
- etcd：`etcd --version` 输出 3.6.17，Git SHA 为 `0689586`。
- MinIO：`minio --version` 输出 DEVELOPMENT.2026-02-12T20-18-48Z，Commit 为 `7aac2a2c5b7c882e68c1ce017d8256be2feea27f`，Go 版本 go1.26.11。
- Doris FE/BE、Kafbat UI、etcd UI：本轮尚未查询容器内精确版本，当前仅记录镜像 Tag。

MinIO 当前运行的是 DEVELOPMENT 构建；是否为预期部署版本需要进一步确认，不据此直接判定为故障。

### 10.3 配置文件清单

本轮仅记录路径、文件大小和修改时间，没有读取环境变量、ACL、TLS 私钥或 truststore 内容。

| 目录 | 已发现的文件 |
|---|---|
| `/opt/crm-data` | `docker-compose.yml`、`.env`、`docker-compose.redis-security.yml` |
| `/docker/p9/kafka` | `docker-compose.yml`、`docker-compose.security.yml`、`.env`、`security-entrypoint.sh`；另有 `.bak-20261127-142903` 备份 |
| `/docker/p9/redis/config` | `redis.conf`、`users.acl`、TLS 目录下的 CA 和 server 公共证书 |
| `/docker/p9/etcd` | `docker-compose.yml`、TLS 目录下的 CA 和 server 公共证书、etcd/etcdctl/etcdutl 构建文件；另有 `docker-compose.yml.bak` |
| `/docker/p9/etcd-ui` | `docker-compose.yml`、`.env`；另有 `docker-compose.yml.bac` |
| `/docker/p9/kafbat` | `docker-compose.yml`、`.env`、`application.yml` |
| `/docker/p9/minio` | `docker-compose.yml`、`.env`、`.gitignore` |
| `/data/doris-fe/conf` | `fe.conf` |
| `/data/doris-be/conf` | `be.conf` |

上述备份文件只作为历史文件记录，不视为当前生效配置。Redis ACL、环境变量、TLS 私钥、truststore 和其他凭据内容均未读取，也不得复制到公开仓库。

### 10.4 数据目录所在文件系统

以下路径均通过 `findmnt -T` 确认落在根文件系统：

| 服务数据目录 | 文件系统 | 设备 |
|---|---|---|
| `/data/postgres` | ext4 | `/dev/nvme0n1p1` |
| `/data/redis` | ext4 | `/dev/nvme0n1p1` |
| `/data/kafka-v2` | ext4 | `/dev/nvme0n1p1` |
| `/data/doris-fe/meta` | ext4 | `/dev/nvme0n1p1` |
| `/data/doris-be/storage` | ext4 | `/dev/nvme0n1p1` |
| `/data/etcd` | ext4 | `/dev/nvme0n1p1` |
| `/data/minio` | ext4 | `/dev/nvme0n1p1` |

上述设备对应 100G NVMe 系统盘，根文件系统容量约 96G。Docker Root Dir `/var/lib/docker` 也位于根文件系统。本轮没有发现独立挂载的数据文件系统。

### 10.5 第二轮尚未确认

- Compose 文件合并后的最终生效配置及各项目网络定义。
- PostgreSQL 数据库、角色、权限和运行参数。
- Redis ACL 用户、权限、6379/6380 的用途及 TLS 配置。
- Kafka Node ID、Cluster ID、listeners、advertised.listeners、KRaft quorum、Topic、ISR、ACL 和保留策略。
- Doris FE/BE 精确版本、网络端口、集群成员和数据库状态。
- etcd 成员列表、集群健康状态、TLS/认证配置。
- Kafbat UI、etcd UI 的精确应用版本及实际连接关系。
- MinIO DEVELOPMENT 构建是否为预期版本、Bucket 和服务状态。
- AWS 安全组、网络 ACL 和主机防火墙规则。

## 11. Infra01 实地核查记录（第三轮：Compose 配置解析）

> 核查时间：2026-12-03；证据来自用户执行的 `docker compose config --format json` 输出。
> 输出经过 jq 白名单过滤，仅包含镜像、容器名、网络模式、重启策略、端口、挂载、依赖、网络、Healthcheck 和卷定义；没有输出 environment、command、entrypoint 或凭据值。

### 11.1 /opt/crm-data

合并文件：`docker-compose.yml` + `docker-compose.redis-security.yml`。

| Compose 服务 | 镜像 | 网络模式 / 网络 | 发布端口 | 数据及配置挂载 |
|---|---|---|---|---|
| doris-fe | `apache/doris:fe-2.1.7` | host | Compose 未配置 ports | `/data/doris-fe/meta`、`/data/doris-fe/conf/fe.conf` |
| doris-be | `apache/doris:be-2.1.7` | host | Compose 未配置 ports | `/data/doris-be/storage`、`/data/doris-be/conf/be.conf` |
| postgres | `postgres:16` | 默认网络 `crm-data_default` | 5432；未指定 host_ip | `/data/postgres` |
| redis | `redis:7` | 默认网络 `crm-data_default` | 6379 未指定 host_ip；6380 绑定 `10.1.122.92` | `/data/redis`；`/docker/p9/redis/config` 只读挂载 |
| kafka | `apache/kafka:3.8.0` | 默认网络 `crm-data_default` | 9092；未指定 host_ip | `/data/kafka` |

**需要重点核对：** `/opt/crm-data` 的 Compose 配置仍定义了一个名为 `kafka` 的服务，数据目录为 `/data/kafka`，仅声明 9092 端口，且没有设置 `container_name`。本轮已知实际运行的 Kafka 容器是 `p9-kafka-main`，其独立 Compose 目录为 `/docker/p9/kafka`，数据目录为 `/data/kafka-v2`，发布 9092/9093/9094 到 `10.1.122.92`。

目前只能确认两个 Compose 文件中都存在 Kafka 服务定义；尚未确认 `/opt/crm-data` 中的 Kafka 是否存在对应容器、是否已停止或属于历史配置。不能据此认定运行了两个 Broker，也不能直接将其判定为废弃配置。

PostgreSQL 的 5432 和 Redis 的 6379 未在 Compose 中指定 host_ip；这与首轮观察到的宽地址监听相符。是否可从其他主机或公网访问仍取决于安全组、网络 ACL 和主机防火墙。

### 11.2 /docker/p9/kafka

合并文件：`docker-compose.yml` + `docker-compose.security.yml`。

| 项目 | 解析结果 |
|---|---|
| 服务 / 容器名 | kafka / `p9-kafka-main` |
| 镜像 | `apache/kafka:3.8.0` |
| 网络 | Bridge，`p9-kafka-net` |
| 重启策略 | always |
| 端口 | 9092、9093、9094 均绑定 `10.1.122.92` |
| 数据目录 | `/data/kafka-v2` → `/var/lib/kafka/data` |
| 安全目录 | `/docker/p9/kafka/secrets` → `/etc/kafka/secrets`，只读 |
| 安全启动脚本 | `security-entrypoint.sh` → `/opt/p9/security-entrypoint.sh`，只读 |

本轮过滤结果没有输出 Kafka 环境变量、启动命令和 entrypoint，因此尚不能从这份结果确认 INTERNAL、CONTROLLER、EXTERNAL Listener 的具体值、协议映射、Node ID、Cluster ID 或认证参数。

### 11.3 其他 Compose 项目

| Compose 项目 | 服务镜像 | 网络 | 发布端口 | 数据 / 配置挂载 |
|---|---|---|---|---|
| etcd | `p9-local/etcd:3.6.17` | `p9-etcd-net` | 2379 绑定 `10.1.122.92` | `/data/etcd`；TLS 目录只读 |
| etcd UI | `p9-local/etcd-ui:20261201-authfix` | 外部网络 `p9-etcd-net` | 容器 8080 → 宿主机 8081，绑定 `10.1.122.92` | Named Volume `p9-etcd-ui-data` → `/app/data` |
| Kafbat UI | `ghcr.io/kafbat/kafka-ui:v1.5.1` | `kafbat_default` | 容器 8080 → 宿主机 8085，绑定 `10.1.122.92` | `application.yml` 和 truststore 只读 |
| MinIO | `p9-local/minio-community:dev-20260212-7aac2a2` | Bridge，`p9-minio-net` | 9000、9001 均绑定 `10.1.122.92` | `/data/minio` → `/data` |

补充观察：

- etcd UI 的 Compose 解析结果没有声明 Healthcheck，但第二轮 Docker Inspect 显示容器状态为 healthy。Healthcheck 可能来自镜像配置；具体来源尚未通过容器 Inspect 的 Healthcheck 定义核实。
- MinIO 的 Compose 配置明确声明了存活检查：每 30 秒请求容器内 `http://127.0.0.1:9000/minio/health/live`，超时 5 秒，重试 3 次，启动宽限期 30 秒；与第二轮容器 healthy 状态相符。
- Kafbat UI 使用 `kafbat_default`，Kafka 使用 `p9-kafka-net`；当前 Compose 定义未显示二者共享 Docker 网络。Kafbat 实际通过哪个地址连接 Kafka，仍需查看非敏感连接参数并核对运行时网络附件。

### 11.4 本轮尚未确认

- `/opt/crm-data` 中 Kafka 服务是否有对应容器、当前状态及其 Compose project/service 标签。
- Compose 文件定义与实际运行容器的完整对应关系，尤其是 CRM Data 项目。
- Kafka 的 Listener、advertised.listeners、Node ID、Cluster ID、KRaft quorum、协议映射及认证配置。
- Kafbat UI 的 Kafka bootstrap servers、连接协议及认证方式。
- etcd UI Healthcheck 的实际定义来源。
- PostgreSQL、Redis、Kafka、Doris、etcd、MinIO 的运行参数及集群状态。
- AWS 安全组、网络 ACL 和主机防火墙规则。

## 12. Infra01 实地核查记录（第四轮：Compose 实例对应关系与 Kafka 连接配置）

> 核查时间：2026-12-03；证据来自用户执行的 `docker compose ps -a`、`docker inspect` 和对指定非敏感配置项的筛选输出。未读取或记录密码、SASL JAAS 凭据、私钥及证书内容。

### 12.1 CRM Data 项目中的 Kafka 定义

在 `/opt/crm-data` 目录使用基础 Compose 文件和 Redis 安全覆盖文件执行 `docker compose ps -a`，结果仅列出以下四个容器：

- `crm-data-doris-be-1`
- `crm-data-doris-fe-1`
- `crm-data-postgres-1`
- `crm-data-redis-1`

结果中没有 CRM Data 项目下的 Kafka 容器。容器 Compose 标签进一步确认：

| 容器 | Compose project | service | 配置文件 |
|---|---|---|---|
| `crm-data-postgres-1` | crm-data | postgres | `/opt/crm-data/docker-compose.yml` |
| `crm-data-redis-1` | crm-data | redis | 基础文件 + `docker-compose.redis-security.yml` |
| `crm-data-doris-fe-1` | crm-data | doris-fe | `/opt/crm-data/docker-compose.yml` |
| `crm-data-doris-be-1` | crm-data | doris-be | `/opt/crm-data/docker-compose.yml` |
| `p9-kafka-main` | kafka | kafka | `/docker/p9/kafka/docker-compose.yml` + `docker-compose.security.yml` |
| `p9-kafbat-ui` | kafbat | kafbat-ui | `/docker/p9/kafbat/docker-compose.yml` |

因此，`/opt/crm-data/docker-compose.yml` 虽然仍定义 Kafka 服务，但本次 `docker compose ps -a` 结果中没有该项目对应的 Kafka 容器。当前实际运行的 `p9-kafka-main` 属于独立的 `kafka` Compose 项目。尚不能据此判定 CRM Data 中的 Kafka 定义已废弃，未对其进行修改或清理。

### 12.2 实际 Docker 网络附件

| 容器 | Docker 网络 | 容器 IP |
|---|---|---|
| `p9-kafka-main` | `p9-kafka-net` | `172.19.0.2` |
| `p9-kafbat-ui` | `kafbat_default` | `172.21.0.2` |
| `p9-etcd` | `p9-etcd-net` | `172.20.0.2` |
| `p9-etcd-ui` | `p9-etcd-net` | `172.20.0.3` |

Kafbat UI 与 Kafka 当前没有共享 Docker 网络。Kafbat 配置使用宿主机内网地址作为 Broker bootstrap servers，具体连接参数见下文。

### 12.3 Infra01 Kafka 实际运行配置（2026-12-03 历史快照）

从 `p9-kafka-main` 容器环境变量中筛选出的非敏感配置：

| 参数 | 实际值 |
|---|---|
| `KAFKA_NODE_ID` | `1` |
| `KAFKA_PROCESS_ROLES` | `broker,controller` |
| `KAFKA_CONTROLLER_LISTENER_NAMES` | `CONTROLLER` |
| `KAFKA_INTER_BROKER_LISTENER_NAME` | `INTERNAL` |
| `KAFKA_LISTENERS` | `CLIENT://0.0.0.0:9092,CONTROLLER://0.0.0.0:9093,INTERNAL://0.0.0.0:9094` |
| `KAFKA_ADVERTISED_LISTENERS` | `CLIENT://10.1.122.92:9092,INTERNAL://10.1.122.92:9094` |
| `KAFKA_LISTENER_SECURITY_PROTOCOL_MAP` | `CLIENT:SASL_SSL,CONTROLLER:SSL,INTERNAL:SSL` |
| `KAFKA_CONTROLLER_QUORUM_VOTERS` | `1@10.1.122.92:9093,2@10.1.122.84:9093,3@10.1.122.198:9093` |
| `KAFKA_AUTHORIZER_CLASS_NAME` | `org.apache.kafka.metadata.authorizer.StandardAuthorizer` |

这表明 Infra01 Broker 使用 KRaft 的 broker/controller 复合角色；CLIENT、CONTROLLER、INTERNAL 三类 Listener 分别使用 SASL_SSL、SSL、SSL。Broker 间通信使用 INTERNAL Listener，Controller 使用 CONTROLLER Listener。Quorum Voters 地址与已收集的三节点规划一致。

以上只确认 Infra01 的实际环境变量配置，不代表 App01、App02 的实际配置已经核实，也不代表三节点 Quorum 当前健康。

### 12.4 Kafbat UI 的实际 Kafka 连接参数（2026-12-03 历史快照）

从 `/docker/p9/kafbat/application.yml` 筛选出的非敏感配置：

| 参数 | 实际值 |
|---|---|
| Bootstrap servers | `10.1.122.92:9092,10.1.122.84:9092,10.1.122.198:9092` |
| `security.protocol` | `SASL_SSL` |
| `sasl.mechanism` | `SCRAM-SHA-512` |
| `ssl.truststore.type` | `PKCS12` |

筛选结果没有显示 Truststore location，不能据此确认具体路径；也没有读取或记录 SASL 凭据和 Truststore 内容。

Kafbat 配置的三个 Bootstrap 地址均使用 CLIENT 端口 9092。Kafka 与 Kafbat 不共享 Docker 网络，当前配置通过 Infra01/App01/App02 的宿主机内网地址连接 Broker。实际连接成功状态、各 Broker 返回的 Metadata 和认证结果仍需验证。

### 12.5 第四轮后仍待确认

- App01、App02 Kafka Broker 的 Node ID、Process Roles、Listener、advertised.listeners、协议映射和 Quorum Voters 已在第 14 节核实；三台节点的对应配置一致，Node ID 分别为 1、2、3。
- 三节点 Kafka 的实际 Quorum 状态、Broker 注册状态、Cluster ID、Topic、Partition、Replica、ISR、ACL 和保留策略。
- Kafbat UI 是否已成功连接全部三个 Broker；管理域名的反向代理及登录认证仍待核实。
- CRM Data 中未创建对应容器的 Kafka 服务定义是否为历史遗留或预留配置；不擅自清理。
- PostgreSQL 数据库、角色和权限；Redis ACL、端口 6379/6380 用途及持久化配置。
- Doris FE/BE 实际版本、集群成员及数据库状态。
- etcd 集群成员和健康状态、TLS/认证配置。
- MinIO Bucket、访问策略及域名反向代理。
- AWS 安全组、网络 ACL 和主机防火墙规则。

## 13. Infra01 实地核查记录（第五轮：Kafka 节点间 TCP 连通性）

> 核查时间：2026-12-03；测试从 Infra01（10.1.122.92）发起，使用 `nc -vz -w 3` 检查 TCP 连接。结果只反映本次测试方向和时点，不代表 TLS/SASL 认证或 Kafka 协议可用。

### 13.1 TCP 端口测试

| 目标节点 | 9092 CLIENT | 9093 CONTROLLER | 9094 INTERNAL |
|---|---|---|---|
| Infra01（10.1.122.92） | 成功 | 成功 | 成功 |
| App01（10.1.122.84） | 成功 | 超时 | 超时 |
| App02（10.1.122.198） | 成功 | 超时 | 超时 |

测试发起位置为 Infra01。9092 在三个地址均可建立 TCP 连接；Infra01 本机的 9092/9093/9094 均可连接；从 Infra01 到 App01、App02 的 9093 和 9094 连接超时。

**后续核查结果：** App01、App02 已确认本机均监听并发布 9092/9093/9094，且两台分别发起到三个节点全部九项 TCP 测试均成功。与本轮结果相比，Infra01 此前发起到 App01/App02 的 9093/9094 曾超时，表现为测试方向不一致。Infra01 尚未复测，因此此前超时是否持续仍待确认；不能直接归因于 AWS Security Group、主机防火墙或路由。

### 13.2 Kafka 密钥目录及客户端配置文件清单

本轮只列出密钥目录中的文件名和大小，没有读取文件内容：

- `ca.crt`
- `keystore.p12`
- `keystore.password`
- `truststore.p12`
- `truststore.password`

在 `p9-kafka-main` 容器内，对 `/etc/kafka` 和 `/opt/kafka/config` 执行不超过三层的文件名筛选，未找到文件名匹配 `*client*`、`*controller*` 或 `*.properties` 的文件。该结果仅表示本次指定路径和筛选条件下未找到，不代表系统其他位置不存在客户端配置。

没有读取或记录证书、Truststore、Keystore、密码文件的内容，也没有找到可直接复用的客户端 properties 配置。

### 13.3 本轮记录边界

本轮 TCP 结果作为当时的实测记录保留。根据本项目调整后的工作范围，不继续复测或诊断 9093/9094 的方向性差异；如后续部署使用时发现连接问题，记录现象并交由运维处理。

Kafka 的地址、端口、Compose 目录、数据目录和密钥目录参考本节及第 14 节；最新 CLIENT 安全协议以第 17 节为准。后续只补齐配置文件引用和凭据获取位置，不检查 Quorum、Topic、ISR、ACL 等运维内部状态。

## 14. App01、App02 Kafka 节点实地核查（首轮）

> 核查时间：2026-12-03；本节记录 App01、App02 提供的服务器实测输出。只核查 Kafka 容器、监听、Compose 标签、非敏感环境变量及 TCP 连通性，不代表两台服务器的完整部署盘点已经完成。

### 14.1 Broker 实例信息

| 项目 | App01 | App02 |
|---|---|---|
| 主机名 | `ec2-v2-dev-app-01` | `ec2-v2-dev-app-02` |
| 内网 IP | `10.1.122.84` | `10.1.122.198` |
| 容器名 | `p9-kafka-node01` | `p9-kafka-node02` |
| 镜像 | `apache/kafka:3.8.0` | `apache/kafka:3.8.0` |
| 容器状态 | Up 6 days（核查时） | Up 6 days（核查时） |
| Compose project / service | `kafka` / `kafka` | `kafka` / `kafka` |
| Compose 工作目录 | `/docker/p9/kafka` | `/docker/p9/kafka` |
| Compose 文件 | `docker-compose.yml` + `docker-compose.security.yml` | `docker-compose.yml` + `docker-compose.security.yml` |
| Docker 网络 | `p9-kafka-net` | `p9-kafka-net` |
| 容器 IP | `172.19.0.2` | `172.18.0.2` |
| 宿主机端口发布 | `10.1.122.84:9092-9094` | `10.1.122.198:9092-9094` |

两个容器均由各自宿主机的 `docker-proxy` 监听对应私网地址上的 9092、9093、9094。

### 14.2 App01、App02 Kafka 非敏感配置（2026-12-03 历史快照）

| 参数 | App01 | App02 |
|---|---|---|
| `KAFKA_NODE_ID` | `2` | `3` |
| `KAFKA_PROCESS_ROLES` | `broker,controller` | `broker,controller` |
| `KAFKA_LISTENERS` | CLIENT 9092、CONTROLLER 9093、INTERNAL 9094，均绑定 `0.0.0.0` | 与 App01 相同 |
| `KAFKA_ADVERTISED_LISTENERS` | CLIENT `10.1.122.84:9092`；INTERNAL `10.1.122.84:9094` | CLIENT `10.1.122.198:9092`；INTERNAL `10.1.122.198:9094` |
| `KAFKA_LISTENER_SECURITY_PROTOCOL_MAP` | CLIENT:SASL_SSL、CONTROLLER:SSL、INTERNAL:SSL | 与 App01 相同 |
| `KAFKA_INTER_BROKER_LISTENER_NAME` | INTERNAL | INTERNAL |
| `KAFKA_CONTROLLER_LISTENER_NAMES` | CONTROLLER | CONTROLLER |
| `KAFKA_CONTROLLER_QUORUM_VOTERS` | `1@10.1.122.92:9093,2@10.1.122.84:9093,3@10.1.122.198:9093` | 与 App01 相同 |
| `KAFKA_AUTHORIZER_CLASS_NAME` | `org.apache.kafka.metadata.authorizer.StandardAuthorizer` | 与 App01 相同 |

与 Infra01 已核实配置对照，三台 Broker 的角色、Listener 类型、安全协议映射和 Quorum Voters 一致；Node ID 分别为 1、2、3，advertised.listeners 使用各自宿主机私网地址。

### 14.3 App01、App02 发起的 TCP 连通性

App01、App02 分别使用 `nc -vz -w 3` 测试三个节点的 9092、9093、9094。两台服务器各自发起的九项测试全部成功。

| 发起主机 | 目标主机 | 9092 CLIENT | 9093 CONTROLLER | 9094 INTERNAL |
|---|---|---|---|---|
| App01 | Infra01 | 成功 | 成功 | 成功 |
| App01 | App01 | 成功 | 成功 | 成功 |
| App01 | App02 | 成功 | 成功 | 成功 |
| App02 | Infra01 | 成功 | 成功 | 成功 |
| App02 | App01 | 成功 | 成功 | 成功 |
| App02 | App02 | 成功 | 成功 | 成功 |

与第 13 节 Infra01 发起的首次测试相比，App01、App02 到所有节点均成功，而 Infra01 到 App01、App02 的 9093/9094 曾超时。当前尚未从 Infra01 复测，故将其记录为待复核的方向性差异，不据此判断具体网络设备或策略存在故障。

### 14.4 本轮未核查的范围

- App01、App02 的完整操作系统、CPU、内存、磁盘及 Docker 版本。
- Kafka Compose 文件正文、最终合并配置、数据目录和配置文件清单。
- Kafka 容器内精确软件版本（当前确认镜像 Tag 为 3.8.0，尚未在两台容器内执行版本命令）。
- Kafka TLS/SASL 握手、KRaft Quorum、Broker 注册、Cluster ID、Topic、Partition、Replica、ISR、ACL 和保留策略。
- 两台服务器上的其他业务容器和服务。

## 15. 后续部署资料补齐清单

第六轮已补齐 Infra01 各服务的 Compose 环境变量名称、指定 `.env` 文件中的变量名称，以及 Kafka、etcd、Redis、Kafbat 的证书/密钥文件路径，详见第 16 节。

仍需补齐的部署参考信息：

- PostgreSQL：账号名称、各业务库实际连接用途，以及授权获取数据库密码的渠道；不核查数据库权限。
- Redis：6379 与 6380 分别供哪些客户端使用；只需确认连接入口和认证材料获取方式，不展开 ACL 或持久化诊断。
- Kafka：App01、App02 的 Compose、环境变量和密钥目录；Infra01 的客户端认证材料如何由授权人员提供给业务服务。
- etcd：客户端实际使用的连接协议/地址，以及业务服务所需账号凭据的授权获取方式。
- Doris：FE/BE 连接入口、账号名称及凭据获取渠道。
- Kafbat UI、etcd UI：管理入口、登录账号和密码的授权获取渠道。
- MinIO：S3 API/Console 连接入口、Bucket 使用资料及访问凭据获取渠道。

不得输出真实密码、Token、私钥、证书私钥或敏感环境变量值。公开资料只记录文件路径、变量名称和授权获取渠道。若发现服务停止、端口不符合现有资料或配置明显不一致，记录现象并反馈运维，不自行排障或修改。

## 16. Infra01 实地核查记录（第六轮：Compose 环境变量与认证材料位置）

> 核查时间：2026-12-03；证据来自用户在 Infra01 执行的 `docker compose config --format json` 白名单筛选、`.env` 变量名提取、指定密钥目录文件清单和 `stat`。没有读取或记录任何环境变量值、密码、ACL 内容、证书或私钥内容。

### 16.1 Compose 环境变量与配置入口

本轮 `env_file` 字段在所有服务中均为空，表示解析后的服务定义没有配置显式的 service-level `env_file`。项目目录中的 `.env` 是 Compose 插值输入，不代表其中所有变量都会自动传入容器；容器环境变量以各 service 的 `environment` 配置为准。

| Compose 项目 / 服务 | 镜像 | Compose 网络键 | 容器环境变量名称（仅名称） |
|---|---|---|---|
| CRM Data / `doris-fe` | `apache/doris:fe-2.1.7` | host | `FE_ID`、`FE_SERVERS` |
| CRM Data / `doris-be` | `apache/doris:be-2.1.7` | host | `BE_ADDR`、`FE_SERVERS` |
| CRM Data / `postgres` | `postgres:16` | default | `POSTGRES_DB`、`POSTGRES_PASSWORD`、`POSTGRES_USER`、`TZ` |
| CRM Data / `redis` | `redis:7` | default | Compose 未列出 `environment` 键 |
| CRM Data / `kafka` | `apache/kafka:3.8.0` | default | `KAFKA_ADVERTISED_LISTENERS`、`KAFKA_CONTROLLER_LISTENER_NAMES`、`KAFKA_CONTROLLER_QUORUM_VOTERS`、`KAFKA_HEAP_OPTS`、`KAFKA_LISTENERS`、`KAFKA_LISTENER_SECURITY_PROTOCOL_MAP`、`KAFKA_LOG_RETENTION_HOURS`、`KAFKA_NODE_ID`、`KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR`、`KAFKA_PROCESS_ROLES`、`KAFKA_TRANSACTION_STATE_LOG_MIN_ISR`、`KAFKA_TRANSACTION_STATE_LOG_REPLICATION_FACTOR` |
| Kafka 独立项目 / `kafka` | `apache/kafka:3.8.0` | `kafka-net`（Compose 网络键） | `CLUSTER_ID`、`KAFKA_ADVERTISED_LISTENERS`、`KAFKA_ALLOW_EVERYONE_IF_NO_ACL_FOUND`、`KAFKA_AUTHORIZER_CLASS_NAME`、`KAFKA_AUTO_CREATE_TOPICS_ENABLE`、`KAFKA_CONTROLLER_LISTENER_NAMES`、`KAFKA_CONTROLLER_QUORUM_VOTERS`、`KAFKA_DEFAULT_REPLICATION_FACTOR`、`KAFKA_GROUP_INITIAL_REBALANCE_DELAY_MS`、`KAFKA_HEAP_OPTS`、`KAFKA_INTER_BROKER_LISTENER_NAME`、`KAFKA_LISTENERS`、`KAFKA_LISTENER_NAME_CLIENT_SCRAM___SHA___512_SASL_JAAS_CONFIG`、`KAFKA_LISTENER_NAME_CLIENT_SSL_CLIENT_AUTH`、`KAFKA_LISTENER_NAME_CONTROLLER_SSL_CLIENT_AUTH`、`KAFKA_LISTENER_NAME_INTERNAL_SSL_CLIENT_AUTH`、`KAFKA_LISTENER_SECURITY_PROTOCOL_MAP`、`KAFKA_LOG_CLEANUP_POLICY`、`KAFKA_LOG_DIRS`、`KAFKA_LOG_RETENTION_BYTES`、`KAFKA_LOG_RETENTION_MS`、`KAFKA_MIN_INSYNC_REPLICAS`、`KAFKA_NODE_ID`、`KAFKA_NUM_PARTITIONS`、`KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR`、`KAFKA_PROCESS_ROLES`、`KAFKA_SASL_ENABLED_MECHANISMS`、`KAFKA_SSL_CLIENT_AUTH`、`KAFKA_SSL_ENABLED_PROTOCOLS`、`KAFKA_SSL_ENDPOINT_IDENTIFICATION_ALGORITHM`、`KAFKA_SSL_KEYSTORE_TYPE`、`KAFKA_SSL_PRINCIPAL_MAPPING_RULES`、`KAFKA_SSL_TRUSTSTORE_TYPE`、`KAFKA_SUPER_USERS`、`KAFKA_TRANSACTION_STATE_LOG_MIN_ISR`、`KAFKA_TRANSACTION_STATE_LOG_REPLICATION_FACTOR`、`KAFKA_UNCLEAN_LEADER_ELECTION_ENABLE` |
| etcd / `etcd` | `p9-local/etcd:3.6.17` | `etcd-net`（Compose 网络键） | Compose 未列出 `environment` 键 |
| etcd UI / `etcd-ui` | `p9-local/etcd-ui:20261201-authfix` | `p9-etcd-net` | `AUTH_SESSION_SECRET`、`AUTH_USERS`、`ETCD_ENDPOINTS`、`ETCD_PASSWORD`、`ETCD_UI_CLUSTER_NAME`、`ETCD_UI_CORS_ORIGINS`、`ETCD_UI_DATA_DIR`、`ETCD_UI_ETCDCTL`、`ETCD_UI_K8S_DISCOVERY`、`ETCD_UI_LOG_LEVEL`、`ETCD_UI_SESSION_TTL_SECONDS`、`ETCD_UI_TLS`、`ETCD_USERNAME` |
| Kafbat UI / `kafbat-ui` | `ghcr.io/kafbat/kafka-ui:v1.5.1` | default | `DYNAMIC_CONFIG_ENABLED`、`JAVA_TOOL_OPTIONS`、`KAFBAT_LOGIN_PASSWORD`、`KAFBAT_LOGIN_USERNAME`、`KAFKA_TRUSTSTORE_PASSWORD`、`KAFKA_UI_KAFKA_PASSWORD`、`SPRING_CONFIG_ADDITIONAL-LOCATION` |
| MinIO / `minio` | `p9-local/minio-community:dev-20260212-7aac2a2` | `p9-minio-net` | `MINIO_ROOT_PASSWORD`、`MINIO_ROOT_USER` |

CRM Data 中的 Kafka 服务仍是 Compose 文件定义，当前没有对应运行容器；不要将其与独立 Kafka Compose 项目的 `p9-kafka-main` 混为一谈。Compose 网络键与 Docker 实际网络名称可能不同，实际运行网络以此前 Docker Inspect 记录为准。

### 16.2 指定 `.env` 文件中的变量名称

以下只记录变量名称，不记录变量值：

| 文件路径 | 变量名称 |
|---|---|
| `/opt/crm-data/.env` | `HOST_IP`、`PG_PASSWORD`、`REDIS_PASSWORD` |
| `/docker/p9/kafka/.env` | `CLUSTER_ID`、`NODE_ID`、`NODE_NAME`、`HOST_IP` |
| `/docker/p9/etcd-ui/.env` | `ETCD_USERNAME`、`ETCD_PASSWORD`、`AUTH_USERS`、`AUTH_SESSION_SECRET` |
| `/docker/p9/kafbat/.env` | `KAFKA_UI_KAFKA_PASSWORD`、`KAFKA_TRUSTSTORE_PASSWORD`、`KAFBAT_LOGIN_USERNAME`、`KAFBAT_LOGIN_PASSWORD` |
| `/docker/p9/minio/.env` | `MINIO_ROOT_USER`、`MINIO_ROOT_PASSWORD` |

在本轮检查的路径中，未找到 `/docker/p9/etcd/.env` 和 `/docker/p9/redis/.env`。这只表示指定路径不存在该文件，不代表其他路径没有相关配置。

注意：`.env` 变量与 service 环境变量的具体插值映射，应以 Compose 文件正文为准。本轮只确认变量名集合，不根据名称猜测一一对应关系。

### 16.3 认证材料与配置文件路径

| 服务 | 宿主机路径 | 文件 / 用途 |
|---|---|---|
| Kafka | `/docker/p9/kafka/secrets/` | `ca.crt`、`keystore.p12`、`keystore.password`、`truststore.p12`、`truststore.password`；目录只读挂载到容器 `/etc/kafka/secrets` |
| Kafka | `/docker/p9/kafka/security-entrypoint.sh` | 安全启动脚本；只读挂载到容器 `/opt/p9/security-entrypoint.sh` |
| Kafbat UI | `/docker/p9/kafbat/application.yml` | Kafka UI 连接配置；只读挂载到容器 `/etc/kafbat/application.yml` |
| Kafbat UI | `/docker/p9/kafbat/secrets/truststore.p12` | Truststore；只读挂载到容器 `/etc/kafbat/secrets/truststore.p12` |
| etcd | `/docker/p9/etcd/tls/` | `ca.crt`、`server.crt`、`server.key`；目录只读挂载到容器 `/etc/etcd/tls` |
| Redis | `/docker/p9/redis/config/` | `redis.conf`、`users.acl`、`tls/ca.crt`、`tls/server.crt`、`tls/server.key`；配置目录只读挂载到容器 `/etc/redis` |
| Doris FE | `/data/doris-fe/conf/fe.conf` | FE 配置文件；挂载到容器 `/opt/apache-doris/fe/conf/fe.conf` |
| Doris BE | `/data/doris-be/conf/be.conf` | BE 配置文件；挂载到容器 `/opt/apache-doris/be/conf/be.conf` |

Redis 的 `redis.conf` 和 `users.acl` 本轮只通过 `stat` 确认文件存在及权限为 `0600`，没有读取内容。Redis TLS 目录中的 `server.key`、etcd TLS 目录中的 `server.key`，以及 Kafka Keystore/Truststore 密码文件均为敏感材料；不得复制到公开仓库或在聊天中粘贴内容。

### 16.4 Compose 解析得到的端口与挂载补充

| 服务 | 宿主机端口 | 重要挂载 / 备注 |
|---|---|---|
| PostgreSQL | `0.0.0.0:5432` → `5432` | `/data/postgres` → `/var/lib/postgresql/data` |
| Redis | `0.0.0.0:6379` → `6379`；`10.1.122.92:6380` → `6380` | `/data/redis` → `/data`；配置目录只读挂载 |
| CRM Data Compose 中的 Kafka 定义 | `0.0.0.0:9092` → `9092` | `/data/kafka` → `/var/lib/kafka/data`；当前无对应运行容器 |
| 独立 Kafka | `10.1.122.92:9092-9094` | `/data/kafka-v2` → `/var/lib/kafka/data`；密钥目录只读挂载 |
| etcd | `10.1.122.92:2379` → `2379` | `/data/etcd` → `/var/lib/etcd`；TLS 目录只读挂载 |
| etcd UI | `10.1.122.92:8081` → `8080` | Named Volume `etcd_ui_data` → `/app/data` |
| Kafbat UI | `10.1.122.92:8085` → `8080` | `application.yml` 和 Truststore 只读挂载 |
| MinIO | `10.1.122.92:9000` → `9000`；`10.1.122.92:9001` → `9001` | `/data/minio` → `/data` |

Doris FE/BE 使用 host 网络模式，Compose 未配置 `ports`；其宿主机监听端口沿用前文实测记录。

### 16.5 本轮结论与边界

- Infra01 的 Compose 服务环境变量名称、指定 `.env` 文件变量名称、主要配置文件及认证材料路径已形成清单。
- `env_file` 为空不表示没有 `.env`；项目 `.env` 用于 Compose 插值，容器环境变量仍由 service 的 `environment` 等配置决定。
- 本轮没有读取配置值、密码、ACL、私钥或证书内容，也没有验证认证是否成功。
- 不再检查 Kafka Quorum、Topic、ISR、ACL、数据库权限或网络策略；发现连接问题时记录现象并交由运维处理。
- Infra01 的部署资料盘点已基本完成。下一步转向 App01 的 Docker/Compose 和全部实际运行服务，不再围绕 Kafka 做专项排查。

## 17. 外网部署（02）：Kafka CLIENT 协议及 ACL 更新（2026-12-07）

来源：2026-12-04 运维群聊及官方 CLI 认证测试反馈；2026-12-07 用户在 App01 对运行容器的只读核查。以下区分实测与反馈，不覆盖历史快照。

- App01 `p9-kafka-node01`（Kafka 3.8.0）运行中。实际协议映射：`CLIENT:SASL_PLAINTEXT,CONTROLLER:SSL,INTERNAL:SSL`。
- CLIENT 9092：SASL 开启，机制 SCRAM-SHA-512，TLS 关闭；`KAFKA_LISTENER_NAME_CLIENT_SSL_CLIENT_AUTH=none`。业务客户端无需 CA、Truststore 或客户端证书。
- CONTROLLER 9093、INTERNAL 9094：SSL，客户端证书认证为 required（App01 实测）；现有 Kafka secrets 目录及安全启动脚本继续保留，不调整服务端。
- 运维反馈使用 node01 业务账号通过 Kafka 官方 CLI 对三个 Broker 的 9092 进行 SASL_PLAINTEXT / SCRAM-SHA-512 认证，均成功。Infra01、App02 尚未在 12 月 7 日重新读取容器配置。
- Kafbat UI 当前连接配置未重新核实；12 月 3 日 SASL_SSL / PKCS12 仅为历史快照。

### 17.1 业务账号及 ACL 前缀（12 月 4 日运维明确规则）

| 业务账号 | Topic 前缀 | Consumer Group 前缀 | Transactional ID 前缀 |
|---|---|---|---|
| p9_platform | p9-platform- | p9-platform- | p9-platform- |
| p9_operator_node01 | p9-operator-node01- | p9-operator-node01- | p9-operator-node01- |
| p9_operator_node02 | p9-operator-node02- | p9-operator-node02- | p9-operator-node02- |

业务账号按资源前缀隔离，不是按 Broker 分配。运维说明 Topic 允许读取、写入、创建和查看配置，Group 允许读取、查看，Transactional ID 允许写入、查看；具体资源实际授权仍待使用对应账号验证。真实凭据仅经授权渠道获取，不记录密码。

### 17.2 钱包部署要求

- 内网独立钱包 Kafka 保持 PLAINTEXT，Topic 保持 `p9-wallet-events`。
- 外网测试环境共用 Kafka 集群，node01 使用 `p9-operator-node01-wallet-events`，node02 后续使用 `p9-operator-node02-wallet-events`；旧名称不符合运维公布的 ACL 前缀。用户已确认外网尚无业务数据、允许切换 Topic；新 Topic 是否存在尚待核实。
- 钱包 Topic 要求 32 Partition、3 Replica、min.insync.replicas=2、cleanup.policy=delete、retention.ms=-1、retention.bytes=-1；Producer 保留 acks=all 和幂等生产。新 Topic 首次初始化要求所有分区起止 Offset 均为 0。
- 钱包固定 Partition 消费，使用 PostgreSQL Checkpoint，不配置 Consumer Group 或 Transactional ID。不得通过删除 Checkpoint、重置 Offset 或关闭幂等生产规避故障。
- 2026-12-07 后续进展：钱包镜像 1.0.0 已推送至 Web01 外网 Registry，并由 App01 内网 Registry 拉取成功；Digest 为 sha256:ce777fc529f926ef27d18fc8cfe272e06dc338d0ee41848a6612e2b3ac016abd。App01 钱包启动时对 p9-operator-node01-wallet-events 返回 UNKNOWN_TOPIC_OR_PARTITION。Topic 存在性、分区/副本/配置/Offset、Checkpoint 实际行数及 ACL 尚待核实；尚未创建 Topic，也未修改 Kafka 服务端配置或其他服务。详见 project-services.md 第 13 节。
