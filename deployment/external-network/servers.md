# P9 外网服务器配置资料

> 资料来源：运维最初提供的 v2_copy 文档，以及后续群聊补充信息。
> 本文区分运维资料、部署规划与服务器实地核查结果；未标注为实测的信息不代表当前实际运行状态。

## 1. 服务器资源清单

| 主机名 | 当前规划用途 | CPU / 内存 | 磁盘 | 内网 IP | 公网 IP |
|---|---|---:|---|---|---|
| ec2-v2-dev-app-01 | 分站运行节点 01；当前也计划临时承载总网服务 | 4C / 8G | 50GB gp3 | 10.1.122.84 | 无 |
| ec2-v2-dev-app-02 | 分站运行节点 02 | 4C / 8G | 50GB gp3 | 10.1.122.198 | 无 |
| ec2-v2-dev-web-01 | Web 公网访问入口 | 2C / 4G | 50GB gp3 | 10.1.122.130 | 52.221.223.194 |
| ec2-v2-dev-infra-01 | 公共基础服务节点 | 4C / 8G | 100GB gp3 | 10.1.122.92 | 无 |

App01 暂时承载总网服务属于当前部署安排，具体有哪些总网服务以及是否已经全部部署，需要在后续服务器核查中确认。

## 2. 域名与 DNS

### 2.1 主域名

运维资料列出的主域名均使用 A 记录指向 Web01 公网 IP，并限制代理出口 IP 白名单访问。

| 域名 | 记录类型 | 目标 IP | 资料中的解析状态 | 访问限制 |
|---|---|---|---|---|
| adorray.net | A | 52.221.223.194 | 已解析 | 代理 IP 白名单 |
| terakk.net | A | 52.221.223.194 | 已解析 | 代理 IP 白名单 |
| ds16699.com | A | 52.221.223.194 | 已解析 | 代理 IP 白名单 |

### 2.2 二级域名规划

后续群聊提供了以下域名规划。截图列出的目标 IP 为 DNS 目标，不代表这些公网 IP 已全部绑定到当前服务器；实际 IP 资源归属及解析结果需要后续核实。

| 用途 | 域名 | 数量 | 目标 IP |
|---|---|---:|---|
| 总网后台 | platform.adorray.net | 1 | 52.221.223.194 |
| 分站后台 | operator01～operator20.adorray.net | 20 | 52.221.223.194 |
| 代理后台 | agent01～agent20.adorray.net | 20 | 52.221.223.195 |
| 会员端 | member01～member20.adorray.net | 20 | 52.221.223.196 |
| 代理推广 | promo-agent01～promo-agent20.adorray.net | 20 | 52.221.223.197 |
| 会员推广 | promo-member01～promo-member20.adorray.net | 20 | 52.221.223.198 |
| **合计** | | **101** | |

域名访问策略：仅允许加入白名单的代理出口 IP 访问，非白名单 IP 不允许访问；开发人员通过公司指定代理访问相关域名。

### 2.3 HTTPS 证书

群聊反馈以下证书已生成，并提供了证书目录：

| 域名 | 证书状态 | 证书目录 |
|---|---|---|
| adorray.net | 已生成 | /etc/letsencrypt/live/adorray.net/ |
| terakk.net | 已生成 | /etc/letsencrypt/live/terakk.net/ |
| ds16699.com | 已生成 | /etc/letsencrypt/live/ds16699.com/ |

证书所在服务器及实际 Nginx/TLS 引用配置尚未核实。

## 3. 网络访问与安全策略

### 3.1 服务器访问方式

- App01、App02、Web01、Infra01 均通过 JMS 堡垒机进行 SSH 管理。
- SSH 使用 TCP 22，不直接向公网开放服务器 SSH。
- Web01 是当前资料中唯一列出公网 IP 的服务器。
- 基础服务服务器未配置公网 IP。

JMS 堡垒机：https://jps.ecosyssoft.com/

Keycloak 账户管理：https://keycloak.ecosyssoft.com/realms/Company/account/

个人堡垒机账号由授权渠道单独分配，本文不记录用户名和密码。

### 3.2 基础服务访问规则

| 来源 | 目标服务 | 协议 / 端口 | 资料中的访问策略 |
|---|---|---|---|
| App 服务器安全组 | PostgreSQL | TCP 5432 | 允许 |
| App 服务器安全组 | Redis | TCP 6379 | 允许 |
| App 服务器安全组 | Kafka Broker | TCP 9092 | 允许 |
| App 服务器安全组 | Doris | TCP 9030 | 允许 |
| JMS 堡垒机 | 所有 V2 Dev 服务器 | TCP 22 | 允许 |
| 公网 | Infra01 基础服务 | 所有端口 | 禁止 |

PostgreSQL 的 5432 端口由运维后续明确修正为在 Infra01 开放，App01 不需要单独开放 5432。

### 3.3 Web 与 App 服务端口

群聊中反馈 App01 已开放以下业务端口，具体服务映射尚未提供：

- 18000、18001、18002、18003、18004、18005、18006、28001
- 38000、38001、38003、38004、38009、38010、38011、38012

App02 的业务端口清单尚未提供。后续应结合实际容器端口和安全组规则核实。

## 4. Docker 环境

群聊中运维反馈 App01、App02 已安装 Docker 和 Docker Compose。版本、安装方式、Docker 数据目录及 Compose 文件位置待实地核实。

## 5. Infra01 实地核查记录（第一轮）

> 核查时间：2026-12-03 15:14:38（服务器本地时间，UTC+08:00）
> 核查方式：通过 JMS 登录后执行只读命令。以下为服务器实际输出，不是运维规划值。

### 5.1 主机与资源

| 项目 | 实际核查结果 |
|---|---|
| 主机名 | ec2-v2-dev-infra-01 |
| Static hostname | ip-10-1-122-92 |
| 内网 IP | 10.1.122.92 |
| EC2 实例规格标识 | c6a.xlarge |
| 操作系统 | Ubuntu 26.04.1 LTS |
| 内核 | Linux 7.0.0-1018-aws |
| 架构 | x86-64 |
| CPU | 4 Core |
| 内存 | 7.5 GiB（实例规格资料为 8G） |
| 根文件系统 | ext4，96G；已用 18G（19%） |
| 系统盘设备 | 100G NVMe（/dev/nvme0n1） |
| Swap | 未配置 |

第二轮已通过 `findmnt -T` 逐一确认下文列出的服务数据目录均落在根文件系统 `/dev/nvme0n1p1`（ext4）上；未发现独立挂载的数据文件系统。

### 5.2 Docker 环境

| 项目 | 实际核查结果 |
|---|---|
| Docker Client | 29.10.0 |
| Docker Engine | 29.10.0 |
| Docker Compose | v5.8.0 |
| Storage Driver | overlayfs |
| Docker Root Dir | /var/lib/docker |
| Cgroup Driver | systemd |
| Docker 服务 | systemd 中 active/running |

本轮 `docker ps -a` 共发现 9 个容器，均处于运行状态。容器和服务对应关系见 [infrastructure.md](infrastructure.md) 的 Infra01 实地核查记录。

### 5.3 第一轮核查边界

第一轮已确认主机、资源、Docker 版本和容器盘点结果；Compose 文件正文、服务配置、集群状态及 AWS 安全组规则仍需后续核对。端口监听情况按服务整理在基础服务资料中，不据此推断公网可达性。

### 5.4 第二轮核查：容器运行参数与软件版本

| 服务 | Network Mode | Restart Policy | Healthcheck | 已取得的容器内版本 |
|---|---|---|---|---|
| PostgreSQL | `crm-data_default` | always | 未配置 | PostgreSQL 16.16 |
| Redis | `crm-data_default` | always | 未配置 | Redis 7.4.12 |
| Kafka | `p9-kafka-net` | always | 未配置 | Kafka 3.8.0 |
| Doris FE | `host` | always | 未配置 | 尚未查询 |
| Doris BE | `host` | always | 未配置 | 尚未查询 |
| etcd | `p9-etcd-net` | always | 未配置 | etcd 3.6.17 |
| etcd UI | `p9-etcd-net` | unless-stopped | healthy | 尚未查询 |
| Kafbat UI | `kafbat_default` | unless-stopped | 未配置 | 尚未查询 |
| MinIO | `p9-minio-net` | unless-stopped | healthy | DEVELOPMENT.2026-02-12，Commit `7aac2a2` |

“未配置”表示容器没有配置 Docker Healthcheck，不代表服务本身不健康。MinIO 当前输出为 DEVELOPMENT 构建，是否为预期版本仍需确认。

Doris FE/BE 使用 host 网络模式，与第一轮宿主机直接观察到 Doris 进程监听端口的现象一致。

### 5.5 第二轮核查：数据目录所在文件系统

以下路径均通过 `findmnt -T` 确认落在同一根文件系统：

| 服务数据目录 | 文件系统 | 设备 |
|---|---|---|
| `/data/postgres` | ext4 | `/dev/nvme0n1p1` |
| `/data/redis` | ext4 | `/dev/nvme0n1p1` |
| `/data/kafka-v2` | ext4 | `/dev/nvme0n1p1` |
| `/data/doris-fe/meta` | ext4 | `/dev/nvme0n1p1` |
| `/data/doris-be/storage` | ext4 | `/dev/nvme0n1p1` |
| `/data/etcd` | ext4 | `/dev/nvme0n1p1` |
| `/data/minio` | ext4 | `/dev/nvme0n1p1` |

该设备对应 100G NVMe 系统盘，根文件系统容量约 96G。本轮没有发现单独挂载的数据盘。Docker Root Dir `/var/lib/docker` 也位于该根文件系统。

### 5.6 第二轮核查：配置文件清单

本轮只确认文件路径、大小和修改时间，没有读取环境变量或密钥内容。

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

上述备份文件仅作为历史文件记录，不视为当前生效配置。Redis ACL、环境变量、TLS 私钥、truststore 和其他凭据内容均未读取，也不得复制到公开仓库。

### 5.7 第六轮核查：Compose 环境变量与认证材料位置

> 核查时间：2026-12-03；只提取 Compose 服务环境变量名称、指定 `.env` 文件变量名称和认证材料文件路径，没有读取或记录任何敏感值。

**Compose 环境变量名称：**

| Compose 项目 / 服务 | 环境变量名称 |
|---|---|
| CRM Data / Doris FE | `FE_ID`、`FE_SERVERS` |
| CRM Data / Doris BE | `BE_ADDR`、`FE_SERVERS` |
| CRM Data / PostgreSQL | `POSTGRES_DB`、`POSTGRES_PASSWORD`、`POSTGRES_USER`、`TZ` |
| CRM Data / Redis | Compose 未列出 `environment` 键 |
| CRM Data / Kafka（无对应运行容器） | `KAFKA_ADVERTISED_LISTENERS`、`KAFKA_CONTROLLER_LISTENER_NAMES`、`KAFKA_CONTROLLER_QUORUM_VOTERS`、`KAFKA_HEAP_OPTS`、`KAFKA_LISTENERS`、`KAFKA_LISTENER_SECURITY_PROTOCOL_MAP`、`KAFKA_LOG_RETENTION_HOURS`、`KAFKA_NODE_ID`、`KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR`、`KAFKA_PROCESS_ROLES`、`KAFKA_TRANSACTION_STATE_LOG_MIN_ISR`、`KAFKA_TRANSACTION_STATE_LOG_REPLICATION_FACTOR` |
| 独立 Kafka | 见 `infrastructure.md` 第 16.1 节；包含 Broker、Listener、TLS/SASL 和授权相关环境变量名称 |
| etcd | Compose 未列出 `environment` 键 |
| etcd UI | `AUTH_SESSION_SECRET`、`AUTH_USERS`、`ETCD_ENDPOINTS`、`ETCD_PASSWORD`、`ETCD_UI_CLUSTER_NAME`、`ETCD_UI_CORS_ORIGINS`、`ETCD_UI_DATA_DIR`、`ETCD_UI_ETCDCTL`、`ETCD_UI_K8S_DISCOVERY`、`ETCD_UI_LOG_LEVEL`、`ETCD_UI_SESSION_TTL_SECONDS`、`ETCD_UI_TLS`、`ETCD_USERNAME` |
| Kafbat UI | `DYNAMIC_CONFIG_ENABLED`、`JAVA_TOOL_OPTIONS`、`KAFBAT_LOGIN_PASSWORD`、`KAFBAT_LOGIN_USERNAME`、`KAFKA_TRUSTSTORE_PASSWORD`、`KAFKA_UI_KAFKA_PASSWORD`、`SPRING_CONFIG_ADDITIONAL-LOCATION` |
| MinIO | `MINIO_ROOT_PASSWORD`、`MINIO_ROOT_USER` |

**指定 `.env` 文件变量名称：**

| 文件 | 变量名称 |
|---|---|
| `/opt/crm-data/.env` | `HOST_IP`、`PG_PASSWORD`、`REDIS_PASSWORD` |
| `/docker/p9/kafka/.env` | `CLUSTER_ID`、`NODE_ID`、`NODE_NAME`、`HOST_IP` |
| `/docker/p9/etcd-ui/.env` | `ETCD_USERNAME`、`ETCD_PASSWORD`、`AUTH_USERS`、`AUTH_SESSION_SECRET` |
| `/docker/p9/kafbat/.env` | `KAFKA_UI_KAFKA_PASSWORD`、`KAFKA_TRUSTSTORE_PASSWORD`、`KAFBAT_LOGIN_USERNAME`、`KAFBAT_LOGIN_PASSWORD` |
| `/docker/p9/minio/.env` | `MINIO_ROOT_USER`、`MINIO_ROOT_PASSWORD` |

在指定位置未找到 `/docker/p9/etcd/.env` 和 `/docker/p9/redis/.env`。本轮所有 service 的 Compose `env_file` 字段均为空；项目 `.env` 用于 Compose 插值，不代表变量会自动注入容器。变量到服务配置的具体映射以 Compose 文件正文为准。

**认证材料与配置文件：**

- Kafka：`/docker/p9/kafka/secrets/`，包含 `ca.crt`、`keystore.p12`、`keystore.password`、`truststore.p12`、`truststore.password`；安全启动脚本为 `/docker/p9/kafka/security-entrypoint.sh`。
- Kafbat UI：`/docker/p9/kafbat/application.yml`；Truststore 为 `/docker/p9/kafbat/secrets/truststore.p12`。
- etcd：`/docker/p9/etcd/tls/`，包含 `ca.crt`、`server.crt`、`server.key`。
- Redis：`/docker/p9/redis/config/redis.conf`、`users.acl`，TLS 文件位于 `/docker/p9/redis/config/tls/`，包括 `ca.crt`、`server.crt`、`server.key`。
- Doris FE/BE：`/data/doris-fe/conf/fe.conf`、`/data/doris-be/conf/be.conf`。

Kafka、etcd、Redis 的证书私钥及密码文件均为敏感材料，只记录路径，不读取或复制内容。Redis 的 `redis.conf` 和 `users.acl` 本轮仅确认文件存在和权限为 `0600`，没有读取内容。

**本轮补充的宿主机端口：** PostgreSQL `0.0.0.0:5432`；Redis `0.0.0.0:6379` 和 `10.1.122.92:6380`；独立 Kafka `10.1.122.92:9092-9094`；etcd `10.1.122.92:2379`；etcd UI `10.1.122.92:8081`；Kafbat UI `10.1.122.92:8085`；MinIO `10.1.122.92:9000-9001`。CRM Data 中另有一个 `0.0.0.0:9092` 的 Kafka Compose 定义，但当前没有对应运行容器。

## 6. App01、App02 Kafka 节点实地核查（首轮）

> 历史快照：2026-12-03 的 CLIENT SASL_SSL 已由后续调整替代。2026-12-07 App01 实测为 CLIENT:SASL_PLAINTEXT，CONTROLLER/INTERNAL 仍为 SSL；详见第 13 节及 infrastructure.md 第 17 节。

> 核查时间：2026-12-03；本轮只核查 Kafka 容器、宿主机监听、Compose 标签、非敏感 Kafka 环境变量及 TCP 连通性。不能据此认定两台服务器的操作系统、资源、全部容器和业务服务已完成核查。

### 6.1 App01

| 项目 | 实际核查结果 |
|---|---|
| 主机名 | `ec2-v2-dev-app-01` |
| 内网 IP | `10.1.122.84` |
| Kafka 容器 | `p9-kafka-node01` |
| 镜像 | `apache/kafka:3.8.0` |
| 容器状态 | Up 6 days（核查时） |
| Compose project / service | `kafka` / `kafka` |
| Compose 工作目录 | `/docker/p9/kafka` |
| Compose 文件 | `docker-compose.yml` + `docker-compose.security.yml` |
| Docker 网络 / 容器 IP | `p9-kafka-net` / `172.19.0.2` |
| 宿主机端口 | `10.1.122.84:9092-9094` |

宿主机 `ss -lntp` 显示 9092、9093、9094 均由 `docker-proxy` 监听在 `10.1.122.84`。

Kafka 非敏感配置：

| 参数 | 实际值 |
|---|---|
| `KAFKA_NODE_ID` | `2` |
| `KAFKA_PROCESS_ROLES` | `broker,controller` |
| `KAFKA_LISTENERS` | `CLIENT://0.0.0.0:9092,CONTROLLER://0.0.0.0:9093,INTERNAL://0.0.0.0:9094` |
| `KAFKA_ADVERTISED_LISTENERS` | `CLIENT://10.1.122.84:9092,INTERNAL://10.1.122.84:9094` |
| `KAFKA_LISTENER_SECURITY_PROTOCOL_MAP` | `CLIENT:SASL_SSL,CONTROLLER:SSL,INTERNAL:SSL` |
| `KAFKA_INTER_BROKER_LISTENER_NAME` | `INTERNAL` |
| `KAFKA_CONTROLLER_LISTENER_NAMES` | `CONTROLLER` |
| `KAFKA_CONTROLLER_QUORUM_VOTERS` | `1@10.1.122.92:9093,2@10.1.122.84:9093,3@10.1.122.198:9093` |
| `KAFKA_AUTHORIZER_CLASS_NAME` | `org.apache.kafka.metadata.authorizer.StandardAuthorizer` |

### 6.2 App02

| 项目 | 实际核查结果 |
|---|---|
| 主机名 | `ec2-v2-dev-app-02` |
| 内网 IP | `10.1.122.198` |
| Kafka 容器 | `p9-kafka-node02` |
| 镜像 | `apache/kafka:3.8.0` |
| 容器状态 | Up 6 days（核查时） |
| Compose project / service | `kafka` / `kafka` |
| Compose 工作目录 | `/docker/p9/kafka` |
| Compose 文件 | `docker-compose.yml` + `docker-compose.security.yml` |
| Docker 网络 / 容器 IP | `p9-kafka-net` / `172.18.0.2` |
| 宿主机端口 | `10.1.122.198:9092-9094` |

宿主机 `ss -lntp` 显示 9092、9093、9094 均由 `docker-proxy` 监听在 `10.1.122.198`。

Kafka 非敏感配置：

| 参数 | 实际值 |
|---|---|
| `KAFKA_NODE_ID` | `3` |
| `KAFKA_PROCESS_ROLES` | `broker,controller` |
| `KAFKA_LISTENERS` | `CLIENT://0.0.0.0:9092,CONTROLLER://0.0.0.0:9093,INTERNAL://0.0.0.0:9094` |
| `KAFKA_ADVERTISED_LISTENERS` | `CLIENT://10.1.122.198:9092,INTERNAL://10.1.122.198:9094` |
| `KAFKA_LISTENER_SECURITY_PROTOCOL_MAP` | `CLIENT:SASL_SSL,CONTROLLER:SSL,INTERNAL:SSL` |
| `KAFKA_INTER_BROKER_LISTENER_NAME` | `INTERNAL` |
| `KAFKA_CONTROLLER_LISTENER_NAMES` | `CONTROLLER` |
| `KAFKA_CONTROLLER_QUORUM_VOTERS` | `1@10.1.122.92:9093,2@10.1.122.84:9093,3@10.1.122.198:9093` |
| `KAFKA_AUTHORIZER_CLASS_NAME` | `org.apache.kafka.metadata.authorizer.StandardAuthorizer` |

### 6.3 App01、App02 发起的 TCP 连通性测试

App01 和 App02 分别使用 `nc -vz -w 3`，对三个节点的 9092、9093、9094 端口进行测试。两台服务器的测试结果均为九项全部成功。

| 测试发起位置 | 目标节点 | 9092 | 9093 | 9094 |
|---|---|---|---|---|
| App01 | Infra01 / App01 / App02 | 全部成功 | 全部成功 | 全部成功 |
| App02 | Infra01 / App01 / App02 | 全部成功 | 全部成功 | 全部成功 |

本轮结果与第五轮从 Infra01 发起的测试存在方向差异：Infra01 到 App01、App02 的 9093/9094 曾超时；App01、App02 到三个节点的对应端口均成功。尚未在 Infra01 复测，不能判断此前超时是否持续，也不能据此直接归因于安全组、防火墙或路由。

本轮未核查 App01、App02 的 Kafka 数据目录、Compose 正文、配置文件清单、系统资源、操作系统版本和其他业务容器。

## 7. 待实地核实

- App01、App02、Web01 的操作系统、资源和完整 Docker 环境；App01、App02 本轮仅完成 Kafka 节点专项核查。
- 实际公网 IP 绑定情况，特别是 52.221.223.195～52.221.223.198 的资源归属。
- DNS 二级域名的实际解析状态。
- HTTPS 证书实际所在服务器、续期方式及 Web 服务引用配置。
- 各服务器安全组的当前规则。
- App01、App02、Web01 的全部容器、Compose 文件、配置文件、数据目录及业务端口映射；App01、App02 除 Kafka 外的服务尚未核查。
- Infra01 的 Compose 最终生效配置、Kafka/etcd/Doris 集群状态、数据库和权限、AWS 安全组及主机防火墙。

## 8. App01 实地核查记录（第一轮：主机与 Docker 盘点）

> 核查时间：2026-12-03；证据来自用户执行的 `hostnamectl`、`hostname -I`、`/etc/os-release`、`lscpu`、`free`、`df`、`docker version`、`docker info`、`docker ps -a`、`docker images` 和 `docker network ls`。本轮只做基础盘点，不检查应用配置和服务内部状态。

### 8.1 主机与资源

| 项目 | 实际核查结果 |
|---|---|
| 主机名 | `ec2-v2-dev-app-01` |
| Static hostname | `ip-10-1-122-84` |
| 内网 IP | `10.1.122.84` |
| EC2 实例规格标识 | `c6a.xlarge` |
| 操作系统 | Ubuntu 26.04.1 LTS |
| 内核 | Linux `7.0.0-1018-aws` |
| 架构 | x86-64 |
| CPU | 4 Core，AMD EPYC 7R13 Processor |
| 内存 | 7.5 GiB；核查时 available 4.8 GiB |
| 根文件系统 | ext4，48G；已用 8.2G（18%） |
| Swap | 未配置 |

`hostname -I` 还列出 `172.17.0.1`、`172.18.0.1`、`172.19.0.1`、`172.20.0.1`、`172.21.0.1` 等地址；本轮不将这些 Docker 网桥地址作为业务服务连接地址。

### 8.2 Docker 环境

| 项目 | 实际核查结果 |
|---|---|
| Docker Client | 29.10.1 |
| Docker Engine | 29.10.1 |
| Docker Compose | v5.8.0 |
| Docker Root Dir | `/var/lib/docker` |
| Storage Driver | `overlayfs` |
| Cgroup Driver | `systemd` |

### 8.3 容器与镜像概况

- `docker ps -a` 共列出 33 个容器：32 个状态为 Up，`operator-node01-member-wallet-rpc` 状态为 `Restarting (1)`（本次采集时）。只记录该状态，不在本轮进行日志排查或重启操作；如持续异常，反馈运维处理。
- P9 业务镜像引用的仓库地址为 `10.1.122.130:5000/p9/`，本轮列出的业务镜像 Tag 均为 `1.0.0`。
- 另有 `apache/kafka:3.8.0`、`temporalio/server:1.32.2`、`temporalio/admin-tools:1.32.2`、`temporalio/ui:2.54.1` 和 `postgres:16-alpine` 等本地镜像。镜像存在不代表对应容器当前运行；本轮 `docker ps -a` 未列出 Temporal UI 或 PostgreSQL 容器。

### 8.4 Docker 网络

`docker network ls` 列出以下自定义 Bridge 网络：

- `operator-node01_p9-operator-node01-network`
- `p9-platform_p9-platform-network`
- `p9-kafka-net`
- `p9-temporal-node01`

以及默认 `bridge`、`host`、`none` 网络。各业务容器具体加入哪个网络，后续结合 Compose 项目和容器标签记录。

### 8.5 本轮未核查

- 除此前已确认的 Kafka Compose 标签外，其余业务容器对应的 Compose project、工作目录、Compose 文件路径及覆盖文件。
- 业务容器的环境变量文件、配置文件、数据挂载、日志目录和认证材料位置。
- App01 的独立数据盘挂载情况及各业务服务实际连接基础设施的配置。
- 本轮只记录 `operator-node01-member-wallet-rpc` 的 Restarting 状态，不分析原因；由运维按需处理。

## 9. App01 Compose 项目与宿主机挂载核查（第二轮）

> 核查时间：2026-12-03；来源为 App01 执行的 `docker inspect`，读取容器 Compose Labels 和 Mounts。原始输出对多行结果整体执行了 `sort`，因此项目、工作目录和 Compose 文件可按标签确认，但挂载行与具体容器的逐项对应关系未完整保留。本节按已确认项目路径记录挂载来源，不将无法确认的挂载强行归属到某个服务。

### 9.1 Compose 项目

| Compose project | 容器数（本轮容器清单） | 工作目录 | Compose 文件（Labels） |
|---|---:|---|---|
| `p9-platform` | 16 | `/root/docker-compose/platform` | `/root/docker-compose/platform/docker-compose.yml` |
| `operator-node01` | 15 | `/root/docker-compose/operator` | `/root/docker-compose/operator/docker-compose.yml` |
| `kafka` | 1 | `/docker/p9/kafka` | `/docker/p9/kafka/docker-compose.yml`、`/docker/p9/kafka/docker-compose.security.yml` |
| `temporal-node01` | 1 | `/docker/p9/temporal-node01` | `/docker/p9/temporal-node01/docker-compose.yml` |

以上四个项目共对应本轮列出的 33 个容器。Compose 文件路径来自 `com.docker.compose.project.config_files` 标签，工作目录来自 `com.docker.compose.project.working_dir` 标签。

### 9.2 总网项目挂载来源

已发现以下宿主机路径被容器挂载：

- `/root/docker-compose/platform/etc/base/api/platform_base.yaml`
- `/root/docker-compose/platform/etc/base/rpc/platform_base.yaml`
- `/root/docker-compose/platform/etc/core/core-api.yaml`
- `/root/docker-compose/platform/etc/core/core-rpc.yaml`
- `/root/docker-compose/platform/etc/game/api/platform_game.yaml`
- `/root/docker-compose/platform/etc/game/rpc/platform_game.yaml`
- `/root/docker-compose/platform/etc/integration/integration-api.yaml`
- `/root/docker-compose/platform/etc/integration/integration-rpc.yaml`
- `/root/docker-compose/platform/etc/integration/assets/`
- `/root/docker-compose/platform/etc/node-dispatch/api/node_dispatch.yaml`
- `/root/docker-compose/platform/etc/node-dispatch/rpc/node_dispatch.yaml`
- `/root/docker-compose/platform/etc/operator/api/platform_operator.yaml`
- `/root/docker-compose/platform/etc/operator/rpc/platform_operator.yaml`
- `/root/docker-compose/platform/etc/oss/oss-api.yaml`
- `/root/docker-compose/platform/etc/oss/oss-rpc.yaml`
- `/root/docker-compose/platform/etc/oss/init_default_settings.yaml`
- `/root/docker-compose/platform/etc/platform-message/api/platform_message.yaml`
- `/root/docker-compose/platform/etc/platform-message/rpc/platform_message.yaml`

### 9.3 operator-node01 项目挂载来源

已发现以下宿主机路径被容器挂载：

- `/root/docker-compose/operator/etc/node-agent/node_agent.yaml`
- `/root/docker-compose/operator/etc/activity/rpc/operator_activity.yaml`
- `/root/docker-compose/operator/etc/base/api/operator_base.yaml`
- `/root/docker-compose/operator/etc/base/rpc/operator_base.yaml`
- `/root/docker-compose/operator/etc/core/core-api.yaml`
- `/root/docker-compose/operator/etc/core/core-rpc.yaml`
- `/root/docker-compose/operator/etc/crm/api/operator_admin_api.yaml`
- `/root/docker-compose/operator/etc/crm/rpc/operator_crm.yaml`
- `/root/docker-compose/operator/etc/game/api/operator_game.yaml`
- `/root/docker-compose/operator/etc/game/rpc/operator_game.yaml`
- `/root/docker-compose/operator/etc/operator-message/api/operator_message.yaml`
- `/root/docker-compose/operator/etc/operator-message/rpc/operator_message.yaml`
- `/root/docker-compose/operator/etc/report/api/operator_report.yaml`
- `/root/docker-compose/operator/etc/report/rpc/operator_report.yaml`
- `/root/docker-compose/operator/etc/wallet/rpc/member_wallet.yaml`

另有挂载来源 `/home/bbs/docker-compose/nginx/conf.d/node01`，容器目标路径为 `/app/node01`。由于原始多行输出经过排序，本轮不将该挂载归属到某个具体容器；后续如有必要再通过不排序的逐容器输出确认。

### 9.4 Kafka 项目挂载来源

| 宿主机路径 / Docker 卷 | 容器目标路径 |
|---|---|
| `/docker/p9/kafka/secrets` | `/etc/kafka/secrets` |
| `/docker/p9/kafka/security-entrypoint.sh` | `/opt/p9/security-entrypoint.sh` |
| `/data/kafka-v2` | `/var/lib/kafka/data` |
| Docker 卷路径 `/var/lib/docker/volumes/53df2d37c8ba74640f062c03874c0393d7446d8a85e0dca7a350a7abfdc12733/_data` | `/mnt/shared/config` |

### 9.5 Temporal 项目挂载来源

| 宿主机路径 | 容器目标路径 |
|---|---|
| `/docker/p9/temporal-node01/config/dynamicconfig` | `/etc/temporal/config/dynamicconfig` |

### 9.6 尚待确认

- 四个 Compose 工作目录中的 `.env`、其他环境文件及 `env_file` 引用位置尚未核查；不能仅凭工作目录推断 `.env` 一定存在或被容器使用。
- 本轮记录的是 Docker Mounts 中观察到的路径，不代表已完整盘点宿主机目录内的全部配置文件。
- 总网和分站服务配置文件的文件名及挂载来源已确认，但尚未读取配置内容；本轮没有提取任何密码、Token 或密钥。
- Kafka 命名卷的 Docker 卷名、用途和内容尚未进一步检查；只记录 inspect 返回的挂载源路径及容器目标路径。

## 10. App01 环境文件与 env_file 核查（第三轮）

> 核查时间：2026-12-03；来源为用户在 App01 执行的 `find` 文件清单和对四组 Compose 文件的 `grep env_file`。只记录文件路径、权限和引用关系，没有读取 `.env` 文件内容或任何变量值。

### 10.1 `.env` 文件位置与权限

| Compose 项目 | 文件路径 | 文件权限 |
|---|---|---:|
| `p9-platform` | `/root/docker-compose/platform/.env` | `0644` |
| `operator-node01` | `/root/docker-compose/operator/.env` | `0644` |
| `kafka` | `/docker/p9/kafka/.env` | `0600` |
| `temporal-node01` | `/docker/p9/temporal-node01/.env` | `0600` |

本轮在四个指定项目目录（`find -maxdepth 5`）中各发现一个 `.env` 文件；没有发现其他 `.env.*` 文件。此结论仅覆盖本轮指定目录和搜索深度。

### 10.2 Compose `env_file` 引用

| Compose 项目 | Compose 文件 | 显式 `env_file` |
|---|---|---|
| `p9-platform` | `/root/docker-compose/platform/docker-compose.yml` | 未发现 |
| `operator-node01` | `/root/docker-compose/operator/docker-compose.yml` | 未发现 |
| `kafka` | `/docker/p9/kafka/docker-compose.yml`、`docker-compose.security.yml` | 未发现 |
| `temporal-node01` | `/docker/p9/temporal-node01/docker-compose.yml` | `env_file: .env`（第 7–8 行） |

因此，Temporal Compose 明确将 `.env` 声明为容器环境文件；其他三个项目没有在本轮检查的 Compose 文件中声明 `env_file`。

### 10.3 部署时的区别

- Compose 项目目录中的 `.env` 可为 Compose 文件中的 `${VARIABLE}` 表达式提供插值；仅有 `.env` 文件不代表其中变量会自动注入容器。
- `env_file` 用于将指定文件中的变量注入对应服务容器。当前只有 Temporal Compose 明确声明 `env_file: .env`。
- `environment` 仍可能通过 Compose 插值引用 `.env` 中的变量；本轮没有检查变量映射和实际变量名称。

### 10.4 安全与遗留事项

- `.env` 文件权限按实测记录：总网和分站项目为 `0644`，Kafka 和 Temporal 项目为 `0600`。本轮不评价权限是否符合公司安全基线，也不修改权限。
- 未读取 `.env` 内容，因此尚未确认各文件具体包含哪些变量、哪些变量属于账号密码，或凭据应由谁授权提供。
- 公开仓库只记录文件路径、权限和 `env_file` 引用关系，不记录变量值、密码、Token 或密钥。
- App01 的 Compose 项目、主要挂载和环境文件路径已基本盘点。后续转向 App02，不为补全变量值而读取或公开敏感内容。

## 11. App02 主机与 Docker 首轮核查

> 核查时间：2026-12-03；来源为用户在 App02（`ec2-v2-dev-app-02`）执行的 `hostnamectl`、系统资源、Docker、容器、镜像及网络清单。只记录本次实际输出。

### 11.1 主机资源

| 项目 | 实测结果 |
|---|---|
| 主机名 | `ec2-v2-dev-app-02`（Static hostname：`ip-10-1-122-198`） |
| 内网 IP | `10.1.122.198` |
| EC2 实例规格 | `c6a.xlarge` |
| CPU | 4 vCPU，AMD EPYC 7R13 Processor |
| 内存 | 7.5 GiB；本次 available 5.8 GiB |
| 操作系统 | Ubuntu 26.04.1 LTS |
| Kernel | `7.0.0-1018-aws` |
| 根文件系统 | `/dev/root`，ext4，48G；本次已用 4.4G、可用 43G |

### 11.2 Docker 环境

| 项目 | 实测结果 |
|---|---|
| Docker Engine | 29.10.1 |
| Docker Compose | v5.8.0 |
| Docker Root Dir | `/var/lib/docker` |
| Storage Driver | `overlayfs` |
| Cgroup Driver | `systemd` |

### 11.3 容器、镜像与网络

- 本次 `docker ps -a` 仅列出一个容器：`p9-kafka-node02`，镜像 `apache/kafka:3.8.0`，状态 `Up 11 minutes`；宿主机绑定 `10.1.122.198` 的 9092、9093、9094 端口。
- 本次 Docker 网络：默认 `bridge`、`host`、`none`，以及 Kafka 专用网络 `p9-kafka-net`（bridge）。
- 本次本地镜像还包括 `postgres:16-alpine`、`temporalio/admin-tools:1.32.2`、`temporalio/server:1.32.2`、`temporalio/ui:2.54.1` 和 `hello-world:latest`。这些镜像没有对应的运行容器出现在本次 `docker ps -a` 输出中；仅凭镜像存在不能认定 PostgreSQL 或 Temporal 已部署运行。

### 11.4 本轮范围与下一步

- 本轮完成主机、资源、Docker 版本、容器、镜像和网络的基础盘点。
- Kafka 容器的 Compose 项目、文件路径、Node ID、Listener 和 Quorum Voters 已在此前 Kafka 专项核查中记录；本节不重复深入核查。
- App02 其他业务服务、Temporal 是否实际部署、Compose 项目目录、配置文件、`.env`、数据挂载和凭据路径尚未核实。
- 下一步只读检查 App02 现有容器的 Compose Labels 和挂载，确认 Kafka Compose 文件位置；再检查是否存在 Kafka 以外的实际 Compose 项目和配置入口。不得根据本地镜像列表推断服务已经部署。

### 11.5 App02 Kafka Compose 文件与挂载核查（第二轮）

> 核查时间：2026-12-03；来源为 App02 对 `p9-kafka-node02` 的 `docker inspect`，以及在 `/docker/p9`、`/root/docker-compose`、`/opt` 三个目录下执行的 Compose 文件和 `.env` 文件路径清单。未读取配置文件正文或环境变量值。

**Compose 项目入口**

| 项目 | 实测结果 |
|---|---|
| Compose project | `kafka` |
| 工作目录 | `/docker/p9/kafka` |
| Compose 文件 | `/docker/p9/kafka/docker-compose.yml`、`/docker/p9/kafka/docker-compose.security.yml` |
| 环境文件 | `/docker/p9/kafka/.env` |
| `.env` 权限 | `0600` |

**容器挂载**

| 宿主机来源 | 容器目标 |
|---|---|
| `/docker/p9/kafka/secrets` | `/etc/kafka/secrets` |
| `/docker/p9/kafka/security-entrypoint.sh` | `/opt/p9/security-entrypoint.sh` |
| `/data/kafka-v2` | `/var/lib/kafka/data` |
| `/var/lib/docker/volumes/64b8578f5791d9ed33bbcaf688e59d7dce2b1cbd53385dbc628eb1e7d240c8d8/_data`（Docker Volume） | `/mnt/shared/config` |

**指定目录中的文件发现情况**

- 在 `/docker/p9`、`/root/docker-compose`、`/opt` 三个目录的 `find -maxdepth 5` 搜索范围内，只发现上述 Kafka 的两个 Compose 文件。
- 在相同三个目录和搜索深度内，只发现 `/docker/p9/kafka/.env`，权限为 `0600`。
- 本轮没有检查这三个目录以外的文件系统路径，因此不据此断言 App02 其他位置不存在 Compose 文件或环境文件。
- 本轮没有读取 `.env`、Compose 文件正文或 secrets 目录中的文件内容；密码、Token 和密钥值未采集。

**App02 当前结论**

- 已确认本轮容器清单中只有 `p9-kafka-node02` 正在/曾被 Docker 列出，Kafka 的 Compose 文件、环境文件、认证材料目录、数据目录及共享配置挂载入口已找到。
- 本轮指定目录中未发现 PostgreSQL 或 Temporal 的 Compose 文件；本地存在相关镜像不等于对应服务已部署。
- App02 Kafka 部署入口资料已基本齐备。若后续要明确认证材料的文件名，只需列出 `/docker/p9/kafka/secrets` 的文件路径和权限，不读取文件内容。

## 12. Web01 主机与 Web 服务首轮核查

> 核查时间：2026-12-03；来源为用户在 Web01 执行的 `hostnamectl`、`hostname -I`、系统资源、监听端口、Nginx 命令/服务检查、Docker 版本和容器清单。仅记录本次实际输出。

### 12.1 主机资源

| 项目 | 实测结果 |
|---|---|
| 主机名 | `ec2-v2-dev-web-01`（Static hostname：`ip-10-1-122-130`） |
| 内网 IP | `10.1.122.130` |
| 公网 IP | `52.221.223.194`（来自既有部署资料；本轮未核实公网绑定） |
| CPU | 2 vCPU，Intel Xeon E5-2686 v4 @ 2.30GHz |
| 内存 | 3.8 GiB；本次 available 2.8 GiB |
| 操作系统 | Ubuntu 26.04.1 LTS |
| Kernel | `7.0.0-1018-aws` |
| 根文件系统 | `/dev/root`，ext4，48G；本次已用 8.1G、可用 40G |

### 12.2 Docker 环境

| 项目 | 实测结果 |
|---|---|
| Docker Engine | 29.10.1 |
| Docker Compose | v5.8.0 |

### 12.3 Web 相关容器与端口

| 容器 | 镜像 | 本次状态 | 宿主机端口映射 |
|---|---|---|---|
| `docker-compose-nginx-1` | `nginx:1.27-alpine` | Up 27 hours | `0.0.0.0:80 → 80`、`0.0.0.0:443 → 443`；IPv6 同时发布 |
| `docker-compose-registry-1` | `registry:2` | Up 8 days | `0.0.0.0:5000 → 5000`；IPv6 同时发布 |

- 宿主机执行 `nginx -v` 返回 `nginx command not found`，`systemctl is-active nginx` 返回 `failed`；本次 Docker 容器清单显示 Nginx 运行在 `nginx:1.27-alpine` 容器中。
- 宿主机监听检查确认 80、443 由 `docker-proxy` 发布；Docker 容器清单显示 Registry 使用 5000 端口。
- `ps` 可见 Nginx master/worker 进程；结合容器清单，当前 Nginx 服务以容器方式运行。
- 5000 绑定 `0.0.0.0` 表示 Docker 在宿主机所有 IPv4 地址上发布该端口；本轮未检查 AWS 安全组/主机防火墙，不据此判断公网可访问性。

### 12.4 本轮尚未确认

- 域名、TLS 证书实际引用关系、反向代理 upstream 和后端服务地址。
- Registry 认证文件的具体名称、认证环境变量名称及访问限制。

下一步只读列出 Nginx 配置、证书和 Registry auth 目录中的文件名/权限，并提取必要的 Nginx 路由指令；不读取环境变量值、证书私钥或密码。

### 12.5 Web01 Compose 项目与配置挂载核查（第二轮）

> 核查时间：2026-12-03；来源为两个容器的 `docker inspect` Compose Labels、端口和 Mounts，以及 `/root/docker-compose` 下目录、Compose 文件和 `.env` 文件路径清单。未读取 Compose 文件正文或任何凭据值。

**Compose 项目入口**

| 项目 | 实测结果 |
|---|---|
| Compose project | `docker-compose` |
| 工作目录 | `/root/docker-compose` |
| Compose 文件 | `/root/docker-compose/docker-compose.yml` |
| Nginx service | `nginx` |
| Registry service | `registry` |
| `.env` 文件 | 本轮 `/root/docker-compose` 的 `maxdepth 5` 搜索范围内未发现 |

**Nginx 容器挂载**

| 宿主机来源 | 容器目标 | 用途（按挂载位置记录） |
|---|---|---|
| `/root/docker-compose/certs` | `/etc/nginx/certs` | TLS 证书目录 |
| `/root/docker-compose/nginx/conf.d` | `/etc/nginx/conf.d` | 站点配置目录 |
| `/root/docker-compose/nginx/nginx.conf` | `/etc/nginx/nginx.conf` | Nginx 主配置文件 |
| `/root/docker-compose/frontend/dist` | `/usr/share/nginx/html` | 前端静态文件目录 |

宿主机证书目录下本轮观察到四个子目录：`adorray.net`、`ds16699.com`、`ecosyssoft.com`、`terakk.net`。本轮仅确认目录名称，尚未核对证书文件名、有效期或各站点实际引用关系。

前端静态文件目录 `/root/docker-compose/frontend/dist` 下本轮观察到 `headquarter`、`hello`、`outstation` 三个子目录；其与具体域名/业务站点的对应关系尚未核实。

**Registry 容器挂载**

| 宿主机来源 | 容器目标 |
|---|---|
| `/root/docker-compose/auth` | `/auth` |
| Docker 命名卷 `docker-compose_registry-data` | `/var/lib/registry` |

**指定目录中的文件发现情况**

- `/root/docker-compose` 下本轮只发现一个 Compose 文件：`/root/docker-compose/docker-compose.yml`；Nginx 与 Registry 均归属该项目。
- 在相同目录的 `maxdepth 5` 搜索范围内未发现 `.env` 或 `.env.*` 文件。
- 目录结构中可见 `auth`、`certs`、`frontend/dist`、`nginx/conf.d`；本轮尚未列出这些目录中的具体配置文件，也未读取 Nginx 配置正文。

**下一步只读核查**

- 列出 `nginx/conf.d`、`certs` 和 `auth` 中的文件名、权限和大小，不读取证书私钥或认证文件内容。
- 仅提取 Nginx 配置中的 `listen`、`server_name`、`ssl_certificate`、`ssl_certificate_key`、`proxy_pass`、`root`、`include` 等部署映射指令，确认域名、证书路径和反向代理目标。
- Registry 仅确认认证相关环境变量名称（值脱敏）及 `/auth` 下文件名/权限；不输出密码或 htpasswd 文件内容。

### 12.6 Web01 域名、反向代理与认证材料核查（第三轮）

> 核查时间：2026-12-03；来源为 Nginx 配置文件清单、对配置中指定指令的只读提取、证书目录文件清单、Registry auth 文件清单及容器环境变量名称（值已脱敏）。未读取证书、私钥、htpasswd 或任何凭据值。

**Nginx 配置文件**

主配置：`/root/docker-compose/nginx/nginx.conf`。其中 include `/etc/nginx/conf.d/*.conf`。站点配置文件：

- `hello.conf`
- `platform.conf`
- `operato01.conf`
- `s3-v2.ecosyssoft.com.conf`
- `minio-v2.ecosyssoft.com.conf`
- `etcd-ui-v2.ecosyssoft.com.conf`
- `kafbat-ui-v2.ecosyssoft.com.conf`

**域名与前端/后端目标**

| 域名 | 配置文件 | 前端 root 或代理目标 |
|---|---|---|
| `adorray.net` | `hello.conf` | `/usr/share/nginx/html/hello` |
| `platform.adorray.net` | `platform.conf` | 前端 `/usr/share/nginx/html/headquarter`；代理目标 `10.1.122.84:18000`、`:18001`、`:18002`、`:18003`、`:18004`、`:18005`、`:28001/admin/` |
| `operator01.adorray.net` | `operato01.conf` | 前端 `/usr/share/nginx/html/outstation`；代理目标 `10.1.122.84:38000`、`:38001`、`:38003`、`:38010`、`:38004`、`:38009`、`:28001/admin/` |
| `s3-v2.ecosyssoft.com` | `s3-v2.ecosyssoft.com.conf` | `10.1.122.92:9000` |
| `minio-v2.ecosyssoft.com` | `minio-v2.ecosyssoft.com.conf` | `10.1.122.92:9001` |
| `etcd-ui-v2.ecosyssoft.com` | `etcd-ui-v2.ecosyssoft.com.conf` | `10.1.122.92:8081` |
| `kafbat-ui-v2.ecosyssoft.com` | `kafbat-ui-v2.ecosyssoft.com.conf` | `10.1.122.92:8085` |

说明：以上为从 `server_name`、`root` 和 `proxy_pass` 指令提取的配置目标。端口与服务名已结合 App01 的容器端口发布记录交叉核对，见下表。`28001/admin/` 是配置中观察到的带路径代理目标。


**平台/分站代理端口与 App01 服务对应关系**

| Nginx 域名 | 目标端口 | App01 对应服务 |
|---|---:|---|
| `platform.adorray.net` | `18000` | `platform-core-api` |
| `platform.adorray.net` | `18001` | `platform-base-api` |
| `platform.adorray.net` | `18002` | `platform-operator-api` |
| `platform.adorray.net` | `18003` | `platform-game-api` |
| `platform.adorray.net` | `18004` | `platform-message-api` |
| `platform.adorray.net` | `18005` | `integration-api` |
| `platform.adorray.net`、`operator01.adorray.net` | `28001/admin/` | `node-dispatch-api` |
| `operator01.adorray.net` | `38000` | `operator-node01-core-api` |
| `operator01.adorray.net` | `38001` | `operator-node01-base-api` |
| `operator01.adorray.net` | `38003` | `operator-game-api-node01` |
| `operator01.adorray.net` | `38004` | `operator-node01-operator-message-api-1` |
| `operator01.adorray.net` | `38009` | `operator-report-api-node01` |
| `operator01.adorray.net` | `38010` | `operator-node01-admin-api` |

> 对应关系来自 App01 容器端口发布清单与 Web01 `proxy_pass` 目标的交叉核对；此处只确认部署端口归属，不扩展为服务健康或业务调用链检查。

**证书文件与引用**

| 宿主机证书目录 | 证书文件 | 当前配置引用情况 |
|---|---|---|
| `/root/docker-compose/certs/adorray.net` | `fullchain.pem`、`privkey.pem` | `adorray.net`、`platform.adorray.net`、`operator01.adorray.net` 配置引用该域名目录下证书 |
| `/root/docker-compose/certs/ecosyssoft.com` | `fullchain.pem`、`privkey.pem` | S3、MinIO、etcd-ui、Kafbat UI 四个配置引用该域名目录下证书 |
| `/root/docker-compose/certs/ds16699.com` | `fullchain.pem`、`privkey.pem` | 本轮提取的站点配置中未发现对应 `server_name`/证书引用 |
| `/root/docker-compose/certs/terakk.net` | `fullchain.pem`、`privkey.pem` | 本轮提取的站点配置中未发现对应 `server_name`/证书引用 |

另有 `/root/docker-compose/certs/fullchain.pem` 和 `/root/docker-compose/certs/privkey.pem` 根目录文件；本轮未发现站点配置引用它们。

**Registry 认证入口**

- 宿主机认证文件：`/root/docker-compose/auth/htpasswd`，本次权限 `0644`，大小 68 bytes；容器挂载目标 `/auth`。
- 容器环境变量名称（值已脱敏）：`REGISTRY_AUTH`、`REGISTRY_AUTH_HTPASSWD_PATH`、`REGISTRY_AUTH_HTPASSWD_REALM`、`REGISTRY_STORAGE_DELETE_ENABLED`。
- 未读取 htpasswd 内容或认证变量值。

**权限风险，转运维确认，不在本次核查中修改**

- 四个域名目录下的 `privkey.pem` 本次均显示权限 `0644`；根目录的 `privkey.pem` 显示 `0600`。文件自身权限 `0644` 允许所属组和其他用户读取；但宿主机上能否通过完整路径访问，还取决于 `/root` 等上级目录权限，容器内可访问范围则取决于挂载和容器运行用户。本轮未检查这些条件，因此只记录为权限待核实，建议运维确认有效访问范围和安全基线。
- Registry `/root/docker-compose/auth/htpasswd` 本次显示权限 `0644`，属于认证材料；文件自身权限允许组和其他用户读取，但有效访问范围还取决于上级目录权限及容器挂载/运行用户，建议运维核实。
- 本轮仅发现并记录权限，不读取文件内容、不更改权限、不重启容器。不要将私钥或 htpasswd 内容提交到公开仓库。

**Web01 当前结论与剩余事项**

- Web01 的 Nginx Compose 入口、配置目录、证书目录、前端静态目录、域名入口及主要代理目标已确认。
- 平台/分站多个后端端口尚未逐一映射到 App01 的具体服务；需要时对照已盘点的 App01 容器/端口资料即可，不做连通性或服务健康诊断。
- `ds16699.com`、`terakk.net` 证书目录存在，但本轮提取的站点配置中未发现相应域名引用；实际用途待确认。
- Registry 的认证文件路径和环境变量名称已确认；不记录认证账号密码或 htpasswd 内容。

## 13. App01 钱包部署专项复核（2026-12-07）

- Kafka 容器 `p9-kafka-node01` 运行中，Compose 目录和双 Compose 文件路径不变；实际协议映射 CLIENT:SASL_PLAINTEXT、CONTROLLER:SSL、INTERNAL:SSL，SASL 机制为 SCRAM-SHA-512。CLIENT 不启用 TLS，内部 Listener 仍要求客户端证书。
- 钱包容器 `operator-node01-member-wallet-rpc` 当时为 exited，镜像引用 `10.1.122.130:5000/p9/member-wallet-rpc:1.0.0`；Compose 项目 operator-node01，service member-wallet-rpc，文件 `/root/docker-compose/operator/docker-compose.yml`。
- 钱包 YAML 实际挂载：`/root/docker-compose/operator/etc/wallet/rpc/member_wallet.yaml` → `/app/etc/member_wallet.yaml`（只读）；无显式 env_file、Kafka 相关容器环境变量或 CA 挂载。核查时 YAML 仍用旧 Topic 且未配置 KafkaSASL。
- 本轮仅核查配置；没有修改服务器文件、创建 Topic 或启动/重启任何容器。Infra01、App02 的 12 月 7 日容器安全配置未重新读取。
