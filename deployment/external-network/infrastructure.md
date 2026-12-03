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
| 部署主机 | 待核实 |

后续群聊交付清单已提供管理页面地址和账号。UI 实际部署位置、反向代理配置及连接的 Kafka 集群信息需要核实。

## 5. Doris

| 项目 | 信息 |
|---|---|
| 部署主机 | ec2-v2-dev-infra-01（来自最初服务器资源清单） |
| 内网地址 | 10.1.122.92 |
| MySQL 协议端口 | 9030 |
| 账号 | root |
| 部署组件 | FE / BE |
| 数据库 | ns9_statistics |

群聊已反馈 ns9_statistics 数据库创建成功。Doris 版本、FE/BE 实例数量、HTTP 端口、数据目录及实际运行状态待核实。

## 6. MinIO

| 项目 | 信息 |
|---|---|
| 控制台 | https://minio-v2.ecosysoft.com/ |
| S3 API | https://s3-v2.ecosysoft.com |
| 管理账号 | p9_minio_admin |
| 用途 | 对象存储控制台及 S3 兼容 API |
| 部署主机 | 待核实 |

群聊反馈 MinIO UI 和 S3 API 地址已提供，可以验收。MinIO 服务端实际部署位置、版本、Bucket、数据目录及内部访问地址尚未确认。

## 7. etcd

| 项目 | 信息 |
|---|---|
| 管理界面 | https://etcd-ui-v2.ecosysoft.com/login |
| 管理账号 | p9_etcd_admin |
| 用途 | etcd 管理界面 |
| 服务端部署位置 | 待核实 |

群聊反馈 etcd UI 已部署并可以验收。etcd 服务端节点数量、部署位置、客户端访问地址、端口、TLS/认证及数据目录尚未确认。

## 8. 版本信息汇总

| 服务 | 运维沟通中提及的版本 | 实际运行版本 |
|---|---|---|
| PostgreSQL | 16 | 待核实 |
| Redis | 7 | 待核实 |
| Kafka | 3.8.0 | 待核实 |
| Doris | 未提供 | 待核实 |
| Kafbat UI | 未提供 | 待核实 |
| MinIO | 未提供 | 待核实 |
| etcd | 未提供 | 待核实 |

## 9. 后续核查清单

- PostgreSQL：实际版本、实例状态、数据库列表、角色权限、配置文件、数据目录、备份策略。
- Redis：实际版本、配置文件、ACL、持久化方式、数据目录。
- Kafka：三个 Broker 的运行状态、集群元数据、Topic、分区、副本、ISR、保留策略、认证和 ACL。
- Kafbat UI：容器位置、版本、连接集群、登录认证和反向代理。
- Doris：FE/BE 运行状态、版本、数据目录、数据库和用户权限。
- MinIO：服务端位置、版本、Bucket、数据目录及访问策略。
- etcd：成员列表、集群状态、客户端地址、认证及数据目录。

实地核查时以服务器实际输出和配置文件为准，补齐本资料，不根据管理 UI 地址推测后端服务部署位置。
