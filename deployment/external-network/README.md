# P9 外网部署资料

本目录用于集中整理 P9 外网环境的服务器、基础服务及项目服务部署资料。

当前内容根据运维最初提供的服务器文档、后续群聊补充资料及服务器实地只读核查结果整理。未标注为实测的信息仍属于规划或待核实资料。

## 文档索引

| 文档 | 内容 |
|---|---|
| [服务器配置资料](servers.md) | 服务器规格、IP、域名与 DNS、网络访问及端口信息 |
| [基础服务资料](infrastructure.md) | PostgreSQL、Redis、Kafka、Doris、etcd、MinIO 等基础服务 |
| [项目服务部署资料](project-services.md) | Docker 环境、Temporal 及已知 P9 业务服务部署信息 |

外网部署工作的主交接文档单独维护在 [project-handover/external-network/项目主交接文档.md](../../project-handover/external-network/项目主交接文档.md)，不放在公司 Gitea 业务仓库中。

## 信息状态说明

- **资料已提供**：运维文档或群聊截图中明确列出的信息。
- **群聊确认**：后续沟通中明确反馈已经完成或可以访问。
- **部署要求**：已经提出的部署配置或隔离要求，不能据此认定已部署。
- **待实地核实**：需要登录服务器检查容器、进程、配置文件或数据目录后才能确认。

后续实地核查时，应在对应条目中补充实际版本、安装路径、Compose 文件、配置文件、数据目录和运行状态；不能根据服务名称或端口自行推断。

## 实地核查进度

截至 2026-12-03，Infra01 已完成五轮只读核查；App01、App02 已完成 Kafka 节点专项首轮核查：

- Infra01 第一至第四轮：确认主机、资源、Docker、9 个运行容器、容器运行参数、精确版本、数据文件系统、Compose 配置、服务归属及 Broker/Kafbat 配置。
- Infra01 第五轮：从 Infra01 测试三个 Broker 的 9092/9093/9094 TCP 连通性；9092 三节点成功，App01/App02 的 9093、9094 曾超时。
- App01、App02 Kafka 专项核查：确认两台 Kafka 容器、Compose 标签、Node ID（2/3）、KRaft 角色、Listener、安全协议、Quorum Voters 和宿主机端口发布。
- App01、App02 分别发起到三个节点的 9092/9093/9094 测试，全部成功；与 Infra01 首次测试存在方向性差异，Infra01 尚待复测，暂不归因于具体网络策略。
- 已确认 Infra01 上 PostgreSQL、Redis、Kafka、Doris、etcd、MinIO 等数据目录均位于系统盘根文件系统；App01、App02 的 Kafka 数据目录尚未核查。
- 尚未核实三节点 Kafka 整体健康状态、认证握手、数据库与权限、etcd/Doris 集群状态、AWS 安全组和主机防火墙；App01、App02 其他业务服务尚未盘点。

详细记录见 [servers.md](servers.md) 和 [infrastructure.md](infrastructure.md)。

## 安全说明

本资料存放于公开的 p9-mirror 仓库。可以记录经确认的服务器基础信息、域名、地址和端口，但不得提交密码、Token、API Key、私钥、证书私钥或个人账号凭据。账号密码等敏感信息由授权渠道单独保管。
