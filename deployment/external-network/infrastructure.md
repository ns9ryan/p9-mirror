# P9 外网基础服务资料

> 资料来源：运维最初提供的 v2_copy 文档，以及后续群聊中的服务交付清单和补充信息。
> 本文区分已提供的连接信息、部署要求和待实地核实事项。未记录任何密码或 Token。

## 1. PostgreSQL

| 项目 | 信息 |
|---|---|
| 部署主机 | ec2-v2-dev-infra-01 |
| 内网地址 | 10.1.122.92 |
| 端口 | 5432 |
| 运维沟通版本 | PostgreSQL 16（实际运行版本待核实） |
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
| 运维沟通版本 | Redis 7（实际运行版本待核实） |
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
- 运维沟通版本：Kafka 3.8.0，实际运行版本待核实。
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

| 服务 | 运维沟通中提及的版本 | 第一轮实测镜像 Tag / 状态 |
|---|---|---|
| PostgreSQL | 16 | 镜像 Tag 为 `postgres:16`；容器运行中，精确 server_version 待核实 |
| Redis | 7 | 镜像 Tag 为 `redis:7`；容器运行中，精确版本待核实 |
| Kafka | 3.8.0 | 镜像 Tag 为 `apache/kafka:3.8.0`；容器运行中，Broker/集群状态待核实 |
| Doris | 未提供 | FE/BE 镜像 Tag 均为 `2.1.7`；容器运行中，精确版本及集群状态待核实 |
| Kafbat UI | 未提供 | 镜像 Tag 为 `v1.5.1`；容器运行中 |
| MinIO | 未提供 | 自定义镜像 Tag 为 `dev-20260212-7aac2a2`；容器运行中，服务版本待核实 |
| etcd | 未提供 | 镜像 Tag 为 `3.6.17`；容器运行中 |



## 9. Infra01 实地核查记录（第一轮）

> 核查时间：2026-12-03 15:14:38（服务器本地时间，UTC+08:00）
> 证据来源：服务器上的 `docker ps -a`、`docker images`、`docker inspect`、`ss -lntup` 和 Compose 文件路径扫描结果。
> 本节记录已观察到的容器运行信息和挂载关系；尚未读取 Compose 文件正文或应用配置中的敏感参数。

### 10.1 容器与 Compose 项目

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

### 10.2 宿主机挂载与数据目录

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

### 10.3 已观察到的端口监听与映射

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

Doris 容器在 `docker ps` 中未显示常规端口发布，但宿主机 `ss` 能看到 Doris FE/BE 进程监听。需要下一轮核对容器 `NetworkMode`、Compose 网络配置和实际端口归属，暂不推断其网络模式。

### 10.4 本轮尚未确认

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

## 10. 后续核查清单

- PostgreSQL：实际版本、实例状态、数据库列表、角色权限、配置文件、数据目录、备份策略。
- Redis：实际版本、配置文件、ACL、持久化方式、数据目录。
- Kafka：三个 Broker 的运行状态、集群元数据、Topic、分区、副本、ISR、保留策略、认证和 ACL。
- Kafbat UI：容器位置、版本、连接集群、登录认证和反向代理。
- Doris：FE/BE 运行状态、版本、数据目录、数据库和用户权限。
- MinIO：服务端位置、版本、Bucket、数据目录及访问策略。
- etcd：成员列表、集群状态、客户端地址、认证及数据目录。

实地核查时以服务器实际输出和配置文件为准，补齐本资料，不根据管理 UI 地址推测后端服务部署位置。
