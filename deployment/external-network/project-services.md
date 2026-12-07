# P9 外网项目服务部署资料

> 本文记录外网环境中已收集到的 P9 项目服务信息。部署要求、群聊反馈和实际运行输出分别标注；尚未登录服务器核实的内容不作为最终运行状态。

## 1. Docker 部署环境

| 主机 | 已提供的信息 | 当前状态 |
|---|---|---|
| ec2-v2-dev-app-01 | 已安装 Docker、Docker Compose | 群聊反馈已安装；版本及目录待核实 |
| ec2-v2-dev-app-02 | 已安装 Docker、Docker Compose | 群聊反馈已安装；版本及目录待核实 |

以下信息尚未提供：Docker/Compose 版本、安装方式、Docker 数据目录、Compose 项目目录、环境变量文件位置及日志目录。

## 2. Temporal

群聊提出按分站运行节点分别部署独立 Temporal Server 和 Web UI，并要求两套实例完全隔离。

### 2.1 operator-node01

| 项目 | 要求 |
|---|---|
| 运行节点 | App01 / operator-node01 |
| Temporal Server | 独立实例 |
| Web UI | 独立实例 |
| Frontend gRPC | 7233 |
| Web UI | 8080 |
| PostgreSQL 数据库 | temporal_operator_node01 |
| 网络访问 | 7233 仅向 App01 开放；Web UI 仅内网访问 |

### 2.2 operator-node02

| 项目 | 要求 |
|---|---|
| 运行节点 | App02 / operator-node02 |
| Temporal Server | 独立实例 |
| Web UI | 独立实例 |
| Frontend gRPC | 7234 |
| Web UI | 8081 |
| PostgreSQL 数据库 | temporal_operator_node02 |
| 网络访问 | 7234 仅向 App02 开放；Web UI 仅内网访问 |

### 2.3 隔离要求

- 两套 Temporal 使用独立 Cluster。
- 数据目录、网络端口、账号和持久化卷相互隔离。
- 不同分站节点之间不共享 Temporal。
- 各节点的活动、任务等工作流只连接本节点 Temporal。

以上是群聊中提出的部署要求及端口、数据库规划。当前资料没有明确证明两套 Temporal Server 和 Web UI 已经实际部署完成；后续需要检查容器、Compose 文件及连接配置。

## 3. 已知业务服务运行记录

在 2026-12-02 的另一段服务器检查记录中，用户提供的 docker compose ps 输出至少包含以下容器：

| 容器名称 | Compose Service | 镜像 | 记录中的状态 |
|---|---|---|---|
| agent-node01-admin-api | agent-admin-api | 192.168.10.220:5000/p9/agent-admin-api:1.0.0 | Up |
| member-h5-api-node01 | member-h5-api | 192.168.10.220:5000/p9/member-h5-api:1.0.0 | Up |
| operator-activity-rpc-node01 | operator-activity-rpc | 192.168.10.220:5000/p9/operator-activity-rpc:1.0.0 | Up |

该次命令输出来自名为 node01 的服务器环境。node01 与 ec2-v2-dev-app-01 的主机名映射、上述容器当前是否仍在运行，以及完整 Compose 项目目录，均需在新会话中实地核实。

## 4. 业务服务端口资料

群聊中提供了 App01 已开放的端口：

- 18000、18001、18002、18003、18004、18005、18006、28001
- 38000、38001、38003、38004、38009、38010、38011、38012

这些端口尚未与具体业务服务逐一对应。后续需要结合 Docker Compose 的 ports 配置、容器监听端口及安全组规则补齐映射。

## 5. 后续核查内容

逐台检查 App01、App02 和 Web01：

- Docker 容器及 Compose 项目清单。
- 容器名称、镜像名称、镜像 Tag 和实际运行状态。
- Compose 文件路径及项目工作目录。
- 环境配置文件路径（不复制真实密钥）。
- 宿主机端口与容器端口映射。
- 服务使用的基础设施及其连接地址。
- 数据卷、挂载目录、日志目录。
- 服务负责人及维护边界（仅记录能够确认的信息）。

不要仅凭容器名称推断服务职责；服务归属和调用关系需要结合 Compose 配置、应用配置或负责人说明确认。

## 6. App01 实地运行服务（第一轮）

> 核查时间：2026-12-03；来源为 App01（`10.1.122.84`）执行的 `docker ps -a` 和 `docker images`。下表记录本次容器快照，不代表端口从公网可达。Compose 文件路径和配置文件位置尚未全部取得。

### 6.1 总网及公共服务

| 容器名称 | 镜像 Tag | 本次状态 | 宿主机端口映射 |
|---|---|---|---|
| `platform-core-api` | `core-api:1.0.0` | Up | `0.0.0.0:18000 → 18000`；另显示容器端口 `9100/tcp` |
| `platform-core-rpc` | `core-rpc:1.0.0` | Up | `0.0.0.0:19000 → 19000`；另显示容器端口 `9101/tcp` |
| `platform-base-api` | `platform-base-api:1.0.0` | Up | `0.0.0.0:18001 → 18001` |
| `platform-base-rpc` | `platform-base-rpc:1.0.0` | Up | `0.0.0.0:19001 → 19001` |
| `platform-operator-api` | `platform-operator-api:1.0.0` | Up | `0.0.0.0:18002 → 18002` |
| `platform-operator-rpc` | `platform-operator-rpc:1.0.0` | Up | `0.0.0.0:19002 → 19002` |
| `platform-game-api` | `platform-game-api:1.0.0` | Up | `0.0.0.0:18003 → 18003` |
| `platform-game-rpc` | `platform-game-rpc:1.0.0` | Up | `0.0.0.0:19003 → 19003` |
| `p9-platform-platform-message-api-1` | `platform-message-api:1.0.0` | Up | `0.0.0.0:18004 → 18004` |
| `p9-platform-platform-message-rpc-1` | `platform-message-rpc:1.0.0` | Up | 未发布宿主机端口；容器端口 `19004/tcp` |
| `integration-api` | `integration-api:1.0.0` | Up | `0.0.0.0:18005 → 18005` |
| `integration-rpc` | `integration-rpc:1.0.0` | Up | `0.0.0.0:19005 → 19005` |
| `oss-api` | `oss-api:1.0.0` | Up | `0.0.0.0:18006 → 18006`；另显示容器端口 `8020/tcp` |
| `oss-rpc` | `oss-rpc:1.0.0` | Up | 未发布宿主机端口；容器端口 `8021/tcp` |
| `node-dispatch-api` | `node-dispatch-api:1.0.0` | Up | `0.0.0.0:28001 → 28001` |
| `node-dispatch-rpc` | `node-dispatch-rpc:1.0.0` | Up | `0.0.0.0:28002 → 28002`；`0.0.0.0:29001 → 29001` |

### 6.2 分站 operator-node01 服务

| 容器名称 | 镜像 Tag | 本次状态 | 宿主机端口映射 |
|---|---|---|---|
| `operator-node01-core-api` | `core-api:1.0.0` | Up | `0.0.0.0:38000 → 38000`；另显示容器端口 `9100/tcp` |
| `operator-node01-core-rpc` | `core-rpc:1.0.0` | Up | `0.0.0.0:39000 → 39000`；另显示容器端口 `9101/tcp` |
| `operator-node01-base-api` | `operator-base-api:1.0.0` | Up | `0.0.0.0:38001 → 38001` |
| `operator-node01-base-rpc` | `operator-base-rpc:1.0.0` | Up | `0.0.0.0:39001 → 39001` |
| `operator-node01-admin-api` | `operator-admin-api:1.0.0` | Up | `0.0.0.0:38010 → 38010` |
| `operator-node01-crm-rpc` | `operator-crm-rpc:1.0.0` | Up | `0.0.0.0:39002 → 39002` |
| `operator-game-api-node01` | `operator-game-api:1.0.0` | Up | `0.0.0.0:38003 → 38003`；另显示容器端口 `18013/tcp` |
| `operator-game-rpc-node01` | `operator-game-rpc:1.0.0` | Up | `0.0.0.0:39003 → 39003`；另显示容器端口 `19013/tcp` |
| `operator-node01-operator-message-api-1` | `operator-message-api:1.0.0` | Up | `0.0.0.0:38004 → 8888` |
| `operator-node01-operator-message-rpc-1` | `operator-message-rpc:1.0.0` | Up | 未发布宿主机端口；容器端口 `39004/tcp` |
| `operator-report-api-node01` | `operator-report-api:1.0.0` | Up | `0.0.0.0:38009 → 38009`；另显示容器端口 `18003/tcp` |
| `operator-report-rpc-node01` | `operator-report-rpc:1.0.0` | Up | `0.0.0.0:39009 → 39009`；另显示容器端口 `19003/tcp` |
| `operator-activity-rpc-node01` | `operator-activity-rpc:1.0.0` | Up | `0.0.0.0:39006 → 39006` |
| `operator-node01-member-wallet-rpc` | `member-wallet-rpc:1.0.0` | Restarting (1) | 本次输出未显示宿主机端口映射 |
| `operator-node01-agent` | `node-agent:1.0.0` | Up | 本次输出未显示宿主机端口映射 |

### 6.3 Kafka 与 Temporal

| 容器名称 | 镜像 | 本次状态 | 宿主机端口映射 |
|---|---|---|---|
| `p9-kafka-node01` | `apache/kafka:3.8.0` | Up | `10.1.122.84:9092-9094 → 9092-9094` |
| `p9-temporal-node01` | `temporalio/server:1.32.2` | Up | `10.1.122.84:7233 → 7233` |

本次 `docker ps -a` 未列出 Temporal Web UI 或 PostgreSQL 容器。`docker images` 中存在 `temporalio/ui:2.54.1`、`temporalio/admin-tools:1.32.2` 和 `postgres:16-alpine` 镜像，但仅凭本地镜像不能认定对应服务正在运行或由本机提供。

### 6.4 端口说明与核查边界

- `0.0.0.0` 表示 Docker 将该宿主机端口绑定到所有 IPv4 网卡；不代表该端口一定能从公网访问，实际访问还取决于网络和安全组配置。本轮不核查这些规则。
- 输出中只出现 `19004/tcp`、`8021/tcp`、`39004/tcp` 等容器端口声明、但没有 `宿主机IP:端口 → 容器端口` 映射的服务，不应当作宿主机已发布端口。
- P9 业务镜像引用 `10.1.122.130:5000/p9/`，本次列出的 Tag 为 `1.0.0`。该地址记录为镜像引用中的 Registry 地址，不据此推断 Registry 的部署配置或凭据。
- `operator-node01-member-wallet-rpc` 本次处于 Restarting (1)，仅保留状态记录；不在部署资料盘点中分析原因或操作容器。
- 本轮尚未取得上述业务容器的 Compose project、工作目录、Compose 文件、`.env`、配置文件、数据挂载及密码/证书存放位置。下一步通过 Docker Compose labels 确认各项目的工作目录和配置文件，再按项目整理必要资料。

## 7. App01 Compose 项目归属与配置挂载

本轮通过 Docker Compose Labels 确认，App01 的 33 个容器归属四个 Compose 项目：

| 项目 | 容器数 | 工作目录 | Compose 文件 |
|---|---:|---|---|
| `p9-platform` | 16 | `/root/docker-compose/platform` | `docker-compose.yml` |
| `operator-node01` | 15 | `/root/docker-compose/operator` | `docker-compose.yml` |
| `kafka` | 1 | `/docker/p9/kafka` | `docker-compose.yml`、`docker-compose.security.yml` |
| `temporal-node01` | 1 | `/docker/p9/temporal-node01` | `docker-compose.yml` |

### 7.1 配置目录入口

- 总网配置集中在 `/root/docker-compose/platform/etc/`，包括 base、core、game、integration、node-dispatch、operator、oss、platform-message 等子目录。
- 分站配置集中在 `/root/docker-compose/operator/etc/`，包括 node-agent、activity、base、core、crm、game、operator-message、report、wallet 等子目录。
- Kafka 认证材料和安全启动脚本位于 `/docker/p9/kafka/` 下；数据目录为 `/data/kafka-v2`。
- Temporal 动态配置目录为 `/docker/p9/temporal-node01/config/dynamicconfig`。

具体宿主机挂载文件及容器目标路径见 `servers.md` 第 9 节。本轮没有读取配置内容或凭据值。

### 7.2 需要补充的环境文件信息

目前已确认 Compose 工作目录和 Compose 文件，但尚未检查这些目录中是否存在 `.env`、其他环境文件，以及 Compose 是否声明 `env_file`。下一轮只盘点文件路径和 `env_file` 引用，不输出环境变量真实值。

### 7.3 输出关联限制

本轮 `docker inspect` 的多行结果整体执行了 `sort`，因此项目与 Compose 文件标签可以按字段归类，挂载来源也可确认存在，但个别挂载与具体容器的对应关系未完整保留。`/home/bbs/docker-compose/nginx/conf.d/node01` 到 `/app/node01` 的挂载暂不归属到具体服务。

## 8. App01 环境文件位置与引用关系

> 核查时间：2026-12-03；仅检查指定项目目录中的 `.env` 文件路径/权限及 Compose 文件中的 `env_file` 声明，未读取变量值。

| Compose 项目 | `.env` 文件 | 权限 | Compose `env_file` |
|---|---|---:|---|
| `p9-platform` | `/root/docker-compose/platform/.env` | `0644` | 未发现 |
| `operator-node01` | `/root/docker-compose/operator/.env` | `0644` | 未发现 |
| `kafka` | `/docker/p9/kafka/.env` | `0600` | 未发现 |
| `temporal-node01` | `/docker/p9/temporal-node01/.env` | `0600` | `docker-compose.yml` 第 7–8 行声明 `env_file: .env` |

本轮 `find -maxdepth 5` 在四个指定目录中各找到一个 `.env`，没有发现其他 `.env.*` 文件；结论仅覆盖本轮指定目录和搜索深度。

### 8.1 部署配置时如何理解

- `.env` 可用于 Compose 文件变量插值，不代表变量会自动进入容器。
- `env_file` 才是将文件变量注入容器环境的显式配置。本轮只有 Temporal 项目明确声明 `env_file: .env`。
- 没有声明 `env_file` 的项目，仍可能通过 `environment` 中的 `${VARIABLE}` 引用 `.env`；需要查看 Compose 正文才能确认具体映射。

### 8.2 凭据安全

本轮没有读取 `.env` 内容，尚未确认变量名称和各凭据的具体来源。后续如需整理，只提取变量名称和配置引用，不输出变量值。公开资料只保留文件路径、权限及引用关系。

## 9. App02 实际运行容器与本地镜像（第一轮）

> 核查时间：2026-12-03；主机 `ec2-v2-dev-app-02`，内网 IP `10.1.122.198`。来源为本次 `docker ps -a`、`docker images` 和 `docker network ls` 输出。

### 9.1 当前容器清单

| 容器名称 | 镜像 | 本次状态 | 宿主机端口映射 |
|---|---|---|---|
| `p9-kafka-node02` | `apache/kafka:3.8.0` | Up 11 minutes | `10.1.122.198:9092-9094 → 9092-9094` |

Kafka 容器的 Compose project、工作目录、Compose 文件、Node ID 3、KRaft 角色、Listener、安全协议和 Quorum Voters 已在此前 Kafka 专项核查中记录。

### 9.2 本地镜像（不代表服务已部署）

| 镜像 | Tag | 本次是否观察到对应容器 |
|---|---|---|
| `postgres` | `16-alpine` | 否 |
| `temporalio/admin-tools` | `1.32.2` | 否 |
| `temporalio/server` | `1.32.2` | 否 |
| `temporalio/ui` | `2.54.1` | 否 |
| `hello-world` | `latest` | 否 |

本次 `docker ps -a` 只列出 Kafka 容器。上述 PostgreSQL 和 Temporal 镜像仅能证明镜像已存在于本机，不能证明对应服务已创建、配置或运行；其用途和部署计划暂不推断。

### 9.3 Docker 网络

- `bridge`（默认 bridge）
- `host`
- `none`
- `p9-kafka-net`（bridge）

### 9.4 后续需要确认

- App02 Kafka Compose 文件路径和项目配置入口（如需与此前标签记录再次核对，以当前容器标签为准）。
- 是否存在 Kafka 以外的 Compose 项目、容器或业务服务。
- PostgreSQL/Temporal 本地镜像是否只是预拉取镜像，还是有尚未启动的部署配置；仅在检查实际 Compose 文件后再确认。
- 其他业务服务的配置文件、`.env`、数据目录、端口和基础服务连接信息。

### 9.5 App02 Kafka Compose、环境文件与挂载

| 项目 | 实测结果 |
|---|---|
| Compose project | `kafka` |
| 工作目录 | `/docker/p9/kafka` |
| Compose 文件 | `docker-compose.yml`、`docker-compose.security.yml` |
| 环境文件 | `/docker/p9/kafka/.env`，权限 `0600` |

容器挂载：

| 宿主机来源 | 容器目标 |
|---|---|
| `/docker/p9/kafka/secrets` | `/etc/kafka/secrets` |
| `/docker/p9/kafka/security-entrypoint.sh` | `/opt/p9/security-entrypoint.sh` |
| `/data/kafka-v2` | `/var/lib/kafka/data` |
| Docker Volume ID `64b8578f5791d9ed33bbcaf688e59d7dce2b1cbd53385dbc628eb1e7d240c8d8` | `/mnt/shared/config` |

在 `/docker/p9`、`/root/docker-compose`、`/opt` 三个指定目录的 `maxdepth 5` 范围内，只发现 Kafka 的上述两个 Compose 文件和 `/docker/p9/kafka/.env`。此发现范围不代表对整台服务器所有路径的完整扫描。

未读取 `.env`、Compose 文件正文或 secrets 内容；如需补充认证材料文件名，只列路径和权限，不读取凭据值。

### 9.6 App02 后续核查范围

- Kafka 的 Compose 项目、文件路径、`.env`、数据目录、认证材料目录和启动脚本挂载已确认。
- 本轮指定目录中未发现 Kafka 以外的 Compose 文件；本地 PostgreSQL/Temporal 镜像不作为已部署服务记录。
- 如无新的业务服务部署线索，App02 可结束本轮基础部署入口盘点，转向 Web01；不为穷尽服务器文件而进行全盘扫描。

## 10. Web01 当前 Web 容器（第一轮）

> 核查时间：2026-12-03；来源为 Web01 实际 `docker ps -a`、`ss -lntp` 和宿主机 Nginx 命令/服务检查。

| 容器 | 镜像 | 状态 | 宿主机端口 |
|---|---|---|---|
| `docker-compose-nginx-1` | `nginx:1.27-alpine` | Up 27 hours | `80`、`443`（绑定 `0.0.0.0` 和 IPv6） |
| `docker-compose-registry-1` | `registry:2` | Up 8 days | `5000`（绑定 `0.0.0.0` 和 IPv6） |

宿主机未发现 `nginx` 命令，`systemctl is-active nginx` 返回 `failed`；Nginx 由 Docker 容器运行。Registry 是当前容器清单中的 Docker Registry 服务。端口 5000 的 Docker 发布绑定不等同于已确认公网可访问，安全组和防火墙未核查。

### 10.1 待补充的部署入口

- 两个容器的 Compose project、工作目录和 Compose 文件。
- Nginx 配置目录、证书目录、数据目录和容器挂载。
- 域名 server block、TLS 引用及反向代理目标。
- Registry 数据目录、认证配置和访问方式。

本轮不读取配置中的密码、Token、证书私钥或 `.env` 值。

### 10.2 Web01 Compose 项目与挂载

两个容器均属于 Compose project `docker-compose`，工作目录为 `/root/docker-compose`，使用同一个文件 `/root/docker-compose/docker-compose.yml`；服务名分别为 `nginx` 和 `registry`。

本轮在 `/root/docker-compose` 的 `maxdepth 5` 范围内只发现该 Compose 文件，未发现 `.env` 或 `.env.*` 文件。

**Nginx 挂载**

| 宿主机路径 | 容器路径 |
|---|---|
| `/root/docker-compose/certs` | `/etc/nginx/certs` |
| `/root/docker-compose/nginx/conf.d` | `/etc/nginx/conf.d` |
| `/root/docker-compose/nginx/nginx.conf` | `/etc/nginx/nginx.conf` |
| `/root/docker-compose/frontend/dist` | `/usr/share/nginx/html` |

证书目录下观察到 `adorray.net`、`ds16699.com`、`ecosyssoft.com`、`terakk.net` 四个子目录；各站点实际引用关系尚未确认。 前端静态文件目录 `/root/docker-compose/frontend/dist` 下观察到 `headquarter`、`hello`、`outstation` 三个子目录，其与具体域名/业务站点的对应关系尚未确认。

**Registry 挂载**

| 宿主机路径/卷 | 容器路径 |
|---|---|
| `/root/docker-compose/auth` | `/auth` |
| Docker 命名卷 `docker-compose_registry-data` | `/var/lib/registry` |

下一步只核对 Nginx 站点配置中的域名、证书引用和反向代理目标，并确认 Registry auth 目录中的文件名及认证环境变量名称。不得读取证书私钥、认证文件内容或凭据值。

### 10.3 Web01 域名与后端入口映射

| 域名 | 配置文件 | 前端目录 / 后端代理目标 |
|---|---|---|
| `adorray.net` | `hello.conf` | `/usr/share/nginx/html/hello` |
| `platform.adorray.net` | `platform.conf` | `/usr/share/nginx/html/headquarter`；`10.1.122.84` 的 `18000`、`18001`、`18002`、`18003`、`18004`、`18005`、`28001/admin/` |
| `operator01.adorray.net` | `operato01.conf` | `/usr/share/nginx/html/outstation`；`10.1.122.84` 的 `38000`、`38001`、`38003`、`38010`、`38004`、`38009`、`28001/admin/` |
| `s3-v2.ecosyssoft.com` | `s3-v2.ecosyssoft.com.conf` | `10.1.122.92:9000` |
| `minio-v2.ecosyssoft.com` | `minio-v2.ecosyssoft.com.conf` | `10.1.122.92:9001` |
| `etcd-ui-v2.ecosyssoft.com` | `etcd-ui-v2.ecosyssoft.com.conf` | `10.1.122.92:8081` |
| `kafbat-ui-v2.ecosyssoft.com` | `kafbat-ui-v2.ecosyssoft.com.conf` | `10.1.122.92:8085` |

主配置为 `/root/docker-compose/nginx/nginx.conf`，通过 `/etc/nginx/conf.d/*.conf` 引入站点配置。证书引用：adorray 系列使用 `/etc/nginx/certs/adorray.net/{fullchain.pem,privkey.pem}`；ecosyssoft 系列使用 `/etc/nginx/certs/ecosyssoft.com/{fullchain.pem,privkey.pem}`。

平台/分站的 Nginx `proxy_pass` 端口已与 App01 容器端口发布记录交叉核对：总网 `18000`=`platform-core-api`、`18001`=`platform-base-api`、`18002`=`platform-operator-api`、`18003`=`platform-game-api`、`18004`=`platform-message-api`、`18005`=`integration-api`；分站 `38000`=`operator-node01-core-api`、`38001`=`operator-node01-base-api`、`38003`=`operator-game-api-node01`、`38004`=`operator-node01-operator-message-api-1`、`38009`=`operator-report-api-node01`、`38010`=`operator-node01-admin-api`；两者的 `28001/admin/` 均指向 `node-dispatch-api`。以上为端口发布与代理目标的对应关系，不代表已进行服务健康检查。证书目录 `ds16699.com`、`terakk.net` 在本轮提取的站点配置中未发现引用，不推断其用途。

### 10.4 Web01 Registry 认证入口与权限提示

- 认证文件宿主机路径：`/root/docker-compose/auth/htpasswd`；容器路径：`/auth`。
- 已确认的认证环境变量名称：`REGISTRY_AUTH`、`REGISTRY_AUTH_HTPASSWD_PATH`、`REGISTRY_AUTH_HTPASSWD_REALM`；另有 `REGISTRY_STORAGE_DELETE_ENABLED`。实际值未读取。
- 本次文件清单显示四个域名目录下 `privkey.pem` 均为 `0644`，Registry `auth/htpasswd` 也为 `0644`；根目录 `certs/privkey.pem` 为 `0600`。该权限差异已记录。`0644` 表示文件自身允许组和其他用户读取，但宿主机有效访问还受 `/root` 等上级目录权限影响，容器内有效访问还受挂载和运行用户影响；本轮未检查这些条件，建议运维确认实际读取范围。
- 不读取或提交私钥、htpasswd 内容，不自行修改权限；由运维评估处理。

## 11. App01 会员钱包 RPC 部署专项复核（2026-12-07）

> 本节为钱包首次专项核查快照；镜像推送、App01 拉取、配置调整及最新启动错误以第 13 节为准。

| 项目 | 实测结果 |
|---|---|
| Compose 项目 / service | operator-node01 / member-wallet-rpc |
| Compose 文件 | /root/docker-compose/operator/docker-compose.yml |
| 容器 | operator-node01-member-wallet-rpc（核查时 exited） |
| 当前镜像引用 | 10.1.122.130:5000/p9/member-wallet-rpc:1.0.0 |
| YAML 挂载 | /root/docker-compose/operator/etc/wallet/rpc/member_wallet.yaml → /app/etc/member_wallet.yaml（只读） |
| Kafka 环境变量 / env_file | 未配置 |
| Kafka Broker | 10.1.122.84:9092、10.1.122.92:9092、10.1.122.198:9092 |
| 核查时 Topic | p9-wallet-events |
| Shard / Worker / Mailbox | 32 / 4 / 1000 |
| PublishTimeout | 10s |

外网业务 CLIENT 已改为 SASL_PLAINTEXT / SCRAM-SHA-512；钱包不需要增加 TLS/CA 挂载。待部署 YAML 中启用 WalletRuntimeConf.KafkaSASL（Enabled、Mechanism、Username、Password），使用 node01 业务凭据，Topic 切换为 p9-operator-node01-wallet-events。用户确认外网无业务数据，可切换；新 Topic 是否存在及其配置仍需验证。钱包代码 SASL 配置适配已在镜像 commit `5dacba1879c44af5fe83bceb94fbee499ef75d66` 静态复核，尚未实际编译、测试、发布或部署。

构建发布使用 operator-wallet/Makefile 的 docker-test、publish-docker-test 目标。App01 已确认的 Registry 拉取地址为 10.1.122.130:5000/p9；开发机可访问的推送入口、凭据及发布 Tag 待核实，不把 Web01 公网 IP 自动认定为可用 Registry 推送地址。部署时仅更新 member-wallet-rpc，避免修改共享 VERSION 影响其他服务。

## 12. Web01 Registry 与钱包发布复核（2026-12-07）

> 本节记录推送前的阶段性状态；后续实际推送及 App01 拉取结果见第 13 节。

2026-12-07 复核：Web01 当前 docker ps -a 和 Compose services 仍只有 nginx、registry；运维确认未部署 Registry UI，暂不新增。Web01 访问 http://10.1.122.130:5000/v2/ 返回 HTTP 401、Docker-Distribution-Api-Version: registry/2.0、Basic realm=Registry，说明本机内网 API 响应正常且要求认证；未验证凭据。Windows 开发机配置的外网推送入口为 52.221.223.194:5000，但先前 Test-NetConnection TCP 5000 失败，公网可达性及安全传输方式待核实；不擅自开放端口或关闭 TLS 校验。

- Nginx 站点配置文件当前共九份，新增 temporal-node01.ecosyssoft.com.conf、temporal-node02.ecosyssoft.com.conf；本轮仅核实 server_name，未核实代理目标。未发现 Registry 专用域名。
- 用户确认内外网测试环境继续统一使用 VERSION=1.0.0，允许覆盖同名钱包镜像 Tag；部署时须显式 pull 并仅重建钱包容器，检查镜像 ID。Windows 已设置 DOCKER_DEV_REGISTRY_HOST、DOCKER_TEST_REGISTRY_HOST、DOCKER_TEST_USERNAME、DOCKER_TEST_PASSWORD 系统变量；不记录凭据，终端实际加载待验证。
- 用户本地 go test ./service/member_wallet/rpc/... 返回成功，wallet 与 consumer 测试使用缓存；尚未验证真实外网 SASL 或镜像发布。


## 13. App01 会员钱包 RPC 镜像更新与 Consumer 启动检查（2026-12-07）

> 本节为 2026-12-07 后续实测，更新第 11、12 节的早期状态快照。所有凭据值均由用户脱敏，公开资料不保存真实账号密码。

### 13.1 镜像推送与 App01 拉取

| 项目 | 实测结果 |
|---|---|
| 开发机推送入口 | 52.221.223.194:5000/p9/member-wallet-rpc:1.0.0 |
| App01 拉取镜像 | 10.1.122.130:5000/p9/member-wallet-rpc:1.0.0 |
| Compose 项目 / service | operator-node01 / member-wallet-rpc |
| Compose 文件 | /root/docker-compose/operator/docker-compose.yml |
| 配置文件 | /root/docker-compose/operator/etc/wallet/rpc/member_wallet.yaml |
| 容器内配置路径 | /app/etc/member_wallet.yaml（只读挂载） |
| App01 拉取结果 | docker compose pull member-wallet-rpc 成功 |
| 镜像 ID | sha256:ce777fc529f926ef27d18fc8cfe272e06dc338d0ee41848a6612e2b3ac016abd |
| RepoDigest | 10.1.122.130:5000/p9/member-wallet-rpc@sha256:ce777fc529f926ef27d18fc8cfe272e06dc338d0ee41848a6612e2b3ac016abd |
| 镜像创建时间 | 2026-12-07T02:39:31.392217296Z |

开发机执行 make docker-test 和 make publish-docker-test 成功；App01 从 Web01 内网 Registry 拉取成功，镜像 ID 与本次推送 Digest 完全一致。测试环境统一使用 Tag 1.0.0。运维确认 Web01 暂无 Registry UI，本轮不新增。

### 13.2 App01 钱包配置现状

- Broker：10.1.122.84:9092、10.1.122.92:9092、10.1.122.198:9092。
- CLIENT 9092：SASL_PLAINTEXT / SCRAM-SHA-512，TLS 关闭，不需要 CA、Truststore 或客户端证书。
- YAML 已切换到 Topic：p9-operator-node01-wallet-events。
- YAML 已启用 WalletRuntimeConf.KafkaSASL，Mechanism 为 SCRAM-SHA-512；真实 Username/Password 仅保存在服务器。用户在聊天中将数据库和 Kafka 账号密码替换为 aa 作为脱敏占位值，不能把它当作实际凭据。
- 钱包采用固定 Partition + PostgreSQL Checkpoint，不使用 Consumer Group 或 Transactional ID。

### 13.3 最近一次启动日志

日志时间：2026-12-07T14:33:11+08:00。

- Ent 执行了 member_wallet、member_wallet_checkpoint、member_wallet_ledger 等表结构查询。
- PostgreSQL 执行了按 Topic 查询 member_wallet_checkpoint 的 SQL；日志没有返回行数或结果集，Checkpoint 是否为空仍待 SQL 核实。
- Consumer 创建失败，错误为：describe Kafka topic p9-operator-node01-wallet-events: UNKNOWN_TOPIC_OR_PARTITION: This server does not host this topic-partition.
- 该错误已不同于最初的 SASL 连接错误，表示当前请求收到了 Kafka Topic/Partition 元数据错误。可能原因包括 Topic 不存在、元数据尚未可见或 Broker 未托管对应分区；根因尚未确认。
- 日志经 logx.Must 触发 fatal，服务启动未成功。日志之后容器的当前状态尚未重新核实。

### 13.4 待核查事项

1. 确认 App01 Kafka 容器内 CLI 工具是否存在及实际路径。
2. 使用 node01 业务凭据，以 SASL_PLAINTEXT / SCRAM-SHA-512 验证客户端连接；不得输出凭据。
3. 查询目标 Topic 是否存在，并核对 32 Partition、Replication Factor 3、min.insync.replicas=2、cleanup.policy=delete、retention.ms=-1、retention.bytes=-1。
4. 查询每个 Partition 的 Earliest/Latest Offset；首次初始化必须全部为 0。
5. 只读查询 PostgreSQL 中该 Topic 的 Checkpoint 行数、Partition 覆盖和 next_offset。
6. 根据实测结果决定是否需要创建 Topic；创建前确认业务账号权限和用户授权。
7. 符合初始化条件后，仅启动/重建 member-wallet-rpc，验证 Consumer 正常启动及实际收发。

当前尚未确认 Topic 是否存在、Topic 配置/Offset、Checkpoint 实际内容及业务账号 ACL；尚未创建 Topic，也未修改 Kafka 服务端配置或其他同事服务。不得删除或重置 Checkpoint、清理 Topic 消息或通过关闭幂等生产规避问题。

