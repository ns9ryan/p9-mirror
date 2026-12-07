# P9 外网部署资料

本目录用于集中整理 P9 外网环境的服务器、基础服务及项目服务部署资料。

当前内容根据运维最初提供的服务器文档、后续群聊补充资料及服务器实地只读核查结果整理。未标注为实测的信息仍属于规划或待核实资料。

## 文档索引

| 文档 | 内容 |
|---|---|
| [服务器配置资料](servers.md) | 服务器规格、IP、域名与 DNS、网络访问及端口信息 |
| [部署速查手册](部署速查手册.md) | 按服务器汇总 IP、服务端口、Compose 路径、配置/数据目录、域名入口和凭据位置 |
| [基础服务资料](infrastructure.md) | PostgreSQL、Redis、Kafka、Doris、etcd、MinIO 等基础服务 |
| [项目服务部署资料](project-services.md) | Docker 环境、Temporal 及已知 P9 业务服务部署信息 |

外网部署工作的主交接文档单独维护在 [project-handover/external-network/项目主交接文档.md](../../project-handover/external-network/项目主交接文档.md)，不放在公司 Gitea 业务仓库中。

## 信息状态说明

- **资料已提供**：运维文档或群聊截图中明确列出的信息。
- **群聊确认**：后续沟通中明确反馈已经完成或可以访问。
- **部署要求**：已经提出的部署配置或隔离要求，不能据此认定已部署。
- **待实地核实**：需要登录服务器检查容器、进程、配置文件或数据目录后才能确认。

后续实地核查时，应在对应条目中补充实际版本、安装路径、Compose 文件、配置文件、数据目录和运行状态；不能根据服务名称或端口自行推断。

## 最新专项更新（2026-12-07）

- 外网 Kafka CLIENT 9092 使用 SASL_PLAINTEXT / SCRAM-SHA-512，TLS 关闭；业务客户端不需要 CA/Truststore。CONTROLLER 9093、INTERNAL 9094 仍使用 SSL。Kafbat 当前配置尚待核实。
- 钱包 node01 Topic 为 p9-operator-node01-wallet-events，目标规格及 ACL 前缀见 infrastructure.md 第 17 节。钱包采用固定 Partition + PostgreSQL Checkpoint，不使用 Consumer Group 或 Transactional ID。
- 钱包镜像 1.0.0 已由开发机推送至 Web01 外网 Registry，App01 从 Web01 内网 Registry 拉取成功；镜像 ID/Digest 为 sha256:ce777fc529f926ef27d18fc8cfe272e06dc338d0ee41848a6612e2b3ac016abd。
- App01 钱包 YAML 已切换到 node01 Topic 并启用 SCRAM-SHA-512；启动日志返回 UNKNOWN_TOPIC_OR_PARTITION。Topic 是否存在、分区/副本/配置/Offset 及 PostgreSQL Checkpoint 实际行数尚待只读核实。
- Registry 暂无 UI，运维确认暂不新增。当前不修改 Kafka 服务端配置，不启动其他服务；详细状态见 project-services.md 第 13 节。

## 实地核查进度

截至 2026-12-03，Infra01 已完成基础服务主要部署资料盘点；App01 已完成三轮主机、容器、Compose 和环境文件只读盘点；App02 已完成主机/Docker/容器第一轮盘点及 Kafka 专项核查：

- Infra01 第一至第四轮：确认主机、资源、Docker、9 个运行容器、容器运行参数、精确版本、数据文件系统、Compose 配置、服务归属及 Broker/Kafbat 配置。
- Infra01 第五轮：从 Infra01 测试三个 Broker 的 9092/9093/9094 TCP 连通性；9092 三节点成功，App01/App02 的 9093、9094 曾超时。该历史结果保留，不再追查。
- Infra01 第六轮：补齐 Compose 服务环境变量名称、指定 `.env` 文件变量名称、Kafka/etcd/Redis/Kafbat 认证材料路径及 Doris 配置文件路径；未读取任何凭据内容。
- App01、App02 Kafka 专项核查：确认两台 Kafka 容器、Compose 标签、Node ID（2/3）、KRaft 角色、Listener、安全协议、Quorum Voters 和宿主机端口发布。
- App01 第一轮：确认主机规格、Ubuntu 26.04.1、Docker 29.10.1、Compose 5.8.0、33 个容器、镜像和 Docker 网络；32 个容器为 Up，`operator-node01-member-wallet-rpc` 当时为 Restarting (1)。
- App01 已记录总网、分站、集成、OSS、节点调度、Kafka 和 Temporal 容器及宿主机端口映射；其他业务容器的 Compose 工作目录、配置文件、挂载和认证材料位置仍待核实。
- App01 第二轮：通过 Docker Compose Labels 确认 33 个容器归属 `p9-platform`、`operator-node01`、`kafka`、`temporal-node01` 四个 Compose 项目及其工作目录/Compose 文件；已记录总网、分站配置挂载来源，以及 Kafka 数据、认证材料、启动脚本和 Temporal 动态配置挂载。`.env` 与 `env_file` 位置仍待核实。
- App01 第三轮：确认四个项目的 `.env` 路径及权限；仅 Temporal Compose 显式声明 `env_file: .env`，其余三个项目未发现 `env_file`。未读取环境变量值。
- App02 第一轮：确认主机 `ec2-v2-dev-app-02`（`10.1.122.198`）、c6a.xlarge、4 vCPU、7.5 GiB、48G 根文件系统、Ubuntu 26.04.1、Docker 29.10.1、Compose 5.8.0；本次 `docker ps -a` 仅列出 Kafka 容器，另有 PostgreSQL/Temporal 本地镜像但未发现对应容器。
- App02 第二轮：确认 Kafka Compose project `kafka`、工作目录 `/docker/p9/kafka`、两个 Compose 文件、`.env`（权限 0600），以及 secrets、启动脚本、Kafka 数据目录和 Docker Volume 的宿主机挂载路径；在 `/docker/p9`、`/root/docker-compose`、`/opt` 的 maxdepth 5 范围内未发现 Kafka 以外的 Compose 文件。
- Web01 第一轮：确认主机 `ec2-v2-dev-web-01`（`10.1.122.130`）、2 vCPU、3.8 GiB、48G 根文件系统、Ubuntu 26.04.1、Docker 29.10.1、Compose 5.8.0；发现 `nginx:1.27-alpine` 容器发布 80/443，以及 `registry:2` 容器发布 5000。宿主机未发现 Nginx 命令或 systemd 服务。
- Web01 第二轮：确认 Nginx 与 Registry 同属 Compose project `docker-compose`，工作目录 `/root/docker-compose`，共用 `/root/docker-compose/docker-compose.yml`；本轮范围内未发现 `.env`。已确认 Nginx 的证书、站点配置、主配置、前端静态文件挂载，以及 Registry 的 auth 目录和 `docker-compose_registry-data` 命名卷挂载。
- Web01 第三轮：确认 7 个 Nginx 站点配置的域名、前端目录/代理目标及证书引用；确认 Registry 的 htpasswd 文件路径和认证环境变量名称（值脱敏）。发现四个域名目录下 `privkey.pem` 和 Registry `auth/htpasswd` 权限为 0644，已记录为运维核查事项；文件自身模式不等于已确认宿主机其他用户可通过完整路径访问，需结合上级目录权限和容器访问范围评估，不自行修改。
- Web01 补充交叉核对：将总网代理端口 `18000`–`18005`、分站代理端口 `38000`、`38001`、`38003`、`38004`、`38009`、`38010` 及调度 API `28001/admin/` 与 App01 容器服务名称对应；仅核对部署端口归属，不做健康检查。
- 已整理《P9 外网部署速查手册》：集中汇总四台服务器资源、基础服务连接地址、App01 业务端口、各 Compose 项目入口、Nginx 域名代理、数据/配置目录和凭据文件位置；未记录敏感值，并保留待确认项。
- App01、App02 分别发起到三个节点的 9092/9093/9094 测试，全部成功；与 Infra01 首次测试结果存在差异。按当前工作边界保留历史记录，不继续复测或分析网络原因。
- 已确认 Infra01 上 PostgreSQL、Redis、Kafka、Doris、etcd、MinIO 等数据目录均位于系统盘根文件系统；App01、App02 的 Kafka 数据目录尚未核查。
- 按当前工作边界，不开展 Kafka 集群健康、认证握手、数据库权限、etcd/Doris 集群状态、AWS 安全组和主机防火墙等深入运维诊断；App01 的 Compose 项目、主要配置挂载和 `.env` 路径已基本盘点，App02 Kafka 的 Compose 文件、环境文件及主要挂载已确认；本轮指定目录中未发现其他 Compose 文件。Web01 已确认 Compose、挂载、域名、证书引用、前端目录、基础服务代理目标及 Registry 认证入口；平台/分站后端代理端口已与 App01 容器服务完成交叉对应。私钥和 htpasswd 权限问题已记录，交由运维确认。

详细记录见 [servers.md](servers.md) 和 [infrastructure.md](infrastructure.md)。

## 实地核查范围

本项目以建立可供后续 P9 业务部署使用的服务器部署档案为目标，重点记录部署主机、IP、容器与版本、Compose 文件、配置文件、数据目录、端口、Docker 网络、连接方式及认证材料存放位置。

只做必要的只读盘点，不接管运维工作，不为资料整理深入排查 Kafka 集群内部状态、数据库权限、ACL、ISR、网络策略等问题。发现明显异常时记录现象并反馈用户，由运维负责进一步诊断和处理。公开资料只记录凭据文件路径、变量名称和授权获取方式，不记录真实密码或密钥。
## 安全说明

本资料存放于公开的 p9-mirror 仓库。可以记录经确认的服务器基础信息、域名、地址和端口，但不得提交密码、Token、API Key、私钥、证书私钥或个人账号凭据。账号密码等敏感信息由授权渠道单独保管。
