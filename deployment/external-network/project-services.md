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
