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

Redis ACL 用户、Key 范围、持久化策略及数据目录尚未从现有资料确认。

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
- 最初连接资料注明暂无认证；当前认证及 ACL 状态待核实。
- Broker 的 advertised.listeners、监听协议、集群 ID、数据目录和实际集群状态待实地核实。

### 3.2 钱包消息要求与 Topic 规划

以下是目前讨论中提出的钱包消息配置要求，不能据此认定 Topic 和 Broker 配置已经完成：

- Topic 副本数：3。
- min.insync.replicas：2。
- 生产者 acks：all。
- 钱包消息永久保留，不设置自动过期时间。
- 测试环境两个分站运行节点共用一套 Kafka 集群，钱包 Topic 按运行节点区分。

| 运行节点 | Topic 规划 | 分区数 | 副本数 |
|---|---|---:|---:|
| App01 / operator-node01 | p9-wallet-events-node01 | 32 | 3 |
| App02 / operator-node02 | p9-wallet-events-node02 | 32 | 3 |

钱包当前消费者使用固定 Partition，并通过 PostgreSQL Checkpoint 管理消费进度，没有使用 Kafka Consumer Group。后续核查 Topic 和消费者配置时，应保留这一实现背景，不要将 Consumer Group 误记为钱包当前已使用的机制。

活动、任务等业务按业务类型划分 Topic；是否使用 Consumer Group 由具体消费者实现决定。不同业务及节点的访问权限通过 Kafka ACL 规划，实际 ACL 配置待核实。

## 4. Kafbat UI

| 项目 | 信息 |
|---|---|
| 产品 | Kafbat UI |
| 管理地址 | https://kafbat-ui-v2.ecosysoft.com |
| 访问端口 | 443 |
| 管理账号 | p9_kafbat_admin |
| 用途 | Kafka 集群 Web 管理界面 |
| 部署主机 | ec2-v2-dev-infra-01（第一轮容器核查已确认） |

后续群聊交付清单已提供管理页面地址和账号。第一轮核查已在 Infra01 发现 Kafbat UI 容器（镜像 Tag 为 `v1.5.1`，宿主机端口 8085）。管理页面域名与该容器之间的反向代理关系、实际连接的 Kafka 集群及认证方式仍需核实。

## 5. Doris

| 项目 | 信息 |
|---|---|
| 部署主机 | ec2-v2-dev-infra-01（来自最初服务器资源清单） |
| 内网地址 | 10.1.122.92 |
| MySQL 协议端口 | 9030 |
| 账号 | root |
| 部署组件 | FE / BE |
| 数据库 | ns9_statistics |

群聊已反馈 ns9_statistics 数据库创建成功。第一轮核查已在 Infra01 发现 Doris FE/BE 容器，镜像 Tag 均为 2.1.7，并记录数据目录和宿主机监听端口；实际软件版本、集群成员及数据库状态仍待核实。

## 6. MinIO

| 项目 | 信息 |
|---|---|
| 控制台 | https://minio-v2.ecosysoft.com/ |
| S3 API | https://s3-v2.ecosysoft.com |
| 管理账号 | p9_minio_admin |
| 用途 | 对象存储控制台及 S3 兼容 API |
| 部署主机 | ec2-v2-dev-infra-01（第一轮容器核查已确认） |

群聊反馈 MinIO UI 和 S3 API 地址已提供，可以验收。第一轮核查已在 Infra01 发现 MinIO 容器（自定义镜像 Tag 为 `dev-20260212-7aac2a2`），数据挂载目录为 `/data/minio`，宿主机发布端口为 9000、9001；服务精确版本、Bucket、内部访问地址及域名反向代理关系仍待核实。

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

## 12. 后续核查清单

- PostgreSQL：实际版本、实例状态、数据库列表、角色权限、配置文件、数据目录、备份策略。
- Redis：实际版本、配置文件、ACL、持久化方式、数据目录。
- Kafka：三个 Broker 的运行状态、集群元数据、Topic、分区、副本、ISR、保留策略、认证和 ACL。
- Kafbat UI：容器位置、版本、连接集群、登录认证和反向代理。
- Doris：FE/BE 运行状态、版本、数据目录、数据库和用户权限。
- MinIO：服务端位置、版本、Bucket、数据目录及访问策略。
- etcd：成员列表、集群状态、客户端地址、认证及数据目录。

实地核查时以服务器实际输出和配置文件为准，补齐本资料，不根据管理 UI 地址推测后端服务部署位置。
