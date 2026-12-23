<h1 style="background-color:#FEEAD2" data-bg="orange">Log Center 审计接口清单</h1>

本清单按仓库 HTTP 路由定义和 gRPC 服务定义整理，用于确定 Log Center 接入范围。HTTP 路径采用服务声明的前缀，网关额外前缀以部署配置为准。表中站点表示建议的审计归属，共用 `core` 接口应按实际鉴权域归档。

## 登录日志（LOGIN）

| 站点 | 模块 | 接口 | 记录范围 |
| --- | --- | --- | --- |
| 总站 | 总站后台 | `POST /core/login` | 记录认证成功和失败 |
| 分站 | 分站后台 | `POST /core/login` | 记录认证成功和失败，站点使用服务端确认的 operator code |
| 分站 | 代理后台 | CRM Auth `login` RPC | 记录认证成功和失败，并识别主体为代理 |
| 总站、分站 | 后台会话 | `POST /core/logout`、`POST /core/logout/all` | 记录主动退出及全端退出，动作与登录区分 |
| 分站 | 代理会话 | CRM Auth `logout`、`logoutAll` RPC | 同上 |

`POST /core/refresh` 和 CRM Auth `refresh` 属于会话续期。常规成功续期可留在认证监控，异常续期按需纳入安全事件。当前会员 H5 路由只有注册，未发现会员登录接口。Core 登录当前沿用原有登录日志。

## 操作日志（OPERATION）

建议记录业务状态变更、权限和凭证管理、敏感导出与资源上传。除下文注明的示例外，表中接口为接入清单。

### 总站

| 模块 | 服务 | 接口 | 路由定义 |
| --- | --- | --- | --- |
| 接口目录 | `core` | `POST /core/api/create` | [api.api:106](../../core/api/desc/core/api.api#L106) |
| 接口目录 | `core` | `POST /core/api/update` | [api.api:110](../../core/api/desc/core/api.api#L110) |
| 接口目录 | `core` | `POST /core/api/delete` | [api.api:114](../../core/api/desc/core/api.api#L114) |
| 国际化 | `core` | `POST /core/i18n/create` | [i18n.api:281](../../core/api/desc/core/i18n.api#L281) |
| 国际化 | `core` | `POST /core/i18n/update` | [i18n.api:285](../../core/api/desc/core/i18n.api#L285) |
| 国际化 | `core` | `POST /core/i18n/updateByKey` | [i18n.api:289](../../core/api/desc/core/i18n.api#L289) |
| 国际化 | `core` | `POST /core/i18n/delete` | [i18n.api:293](../../core/api/desc/core/i18n.api#L293) |
| 国际化 | `core` | `POST /core/i18n/deleteByKey` | [i18n.api:297](../../core/api/desc/core/i18n.api#L297) |
| 国际化 | `core` | `POST /core/i18n/export` | [i18n.api:305](../../core/api/desc/core/i18n.api#L305) |
| 国际化 | `core` | `POST /core/i18n/import` | [i18n.api:309](../../core/api/desc/core/i18n.api#L309) |
| 国际化 | `core` | `POST /core/i18n/lang/create` | [i18n.api:313](../../core/api/desc/core/i18n.api#L313) |
| 国际化 | `core` | `POST /core/i18n/lang/update` | [i18n.api:317](../../core/api/desc/core/i18n.api#L317) |
| 国际化 | `core` | `POST /core/i18n/lang/reorder` | [i18n.api:321](../../core/api/desc/core/i18n.api#L321) |
| 国际化 | `core` | `POST /core/i18n/lang/delete` | [i18n.api:325](../../core/api/desc/core/i18n.api#L325) |
| 后台开户与会话 | `core` | `POST /core/bootstrap/admin` | [public.api:45](../../core/api/desc/core/public.api#L45) |
| 后台开户与会话 | `core` | `POST /core/bootstrap/operator` | [public.api:49](../../core/api/desc/core/public.api#L49) |
| IP 地理策略与本地库 | `integration` | `POST /p9/integration/ipgeo/policy/save` | [ipgeo.api:174](../../integration/api/desc/ipgeo.api#L174) |
| IP 地理策略与本地库 | `integration` | `POST /p9/integration/ipgeo/policy/default/save` | [ipgeo.api:178](../../integration/api/desc/ipgeo.api#L178) |
| IP 地理策略与本地库 | `integration` | `POST /p9/integration/ipgeo/local/create` | [ipgeo.api:186](../../integration/api/desc/ipgeo.api#L186) |
| IP 地理策略与本地库 | `integration` | `POST /p9/integration/ipgeo/local/update` | [ipgeo.api:190](../../integration/api/desc/ipgeo.api#L190) |
| IP 地理策略与本地库 | `integration` | `POST /p9/integration/ipgeo/local/delete` | [ipgeo.api:194](../../integration/api/desc/ipgeo.api#L194) |
| OSS 文件 | `oss` | `POST /p9/oss/file/delete` | [file.api:51](../../oss/api/desc/oss/file.api#L51) |
| OSS 存储配置 | `oss` | `POST /p9/oss/provider/create` | [provider.api:42](../../oss/api/desc/oss/provider.api#L42) |
| OSS 存储配置 | `oss` | `POST /p9/oss/provider/update` | [provider.api:51](../../oss/api/desc/oss/provider.api#L51) |
| OSS 存储配置 | `oss` | `POST /p9/oss/provider/delete` | [provider.api:54](../../oss/api/desc/oss/provider.api#L54) |
| OSS 存储配置 | `oss` | `POST /p9/oss/provider/enable` | [provider.api:57](../../oss/api/desc/oss/provider.api#L57) |
| OSS 上传 | `oss` | `POST /p9/oss/file/upload` | [upload.api:60](../../oss/api/desc/oss/upload.api#L60) |
| OSS 上传 | `oss` | `POST /p9/oss/upload/presign` | [upload.api:63](../../oss/api/desc/oss/upload.api#L63) |
| OSS 上传 | `oss` | `POST /p9/oss/upload/complete` | [upload.api:66](../../oss/api/desc/oss/upload.api#L66) |
| 币种 | `platform-base` | `POST /admin/currency/update` | [currency.api:91](../../platform-base/api/desc/currency.api#L91) |
| 币种 | `platform-base` | `POST /admin/currency/reorder` | [currency.api:107](../../platform-base/api/desc/currency.api#L107) |
| 默认头像框 | `platform-base` | `POST /admin/default-avatar-frame/update` | [default_avatar_frame.api:38](../../platform-base/api/desc/default_avatar_frame.api#L38) |
| 默认头像 | `platform-base` | `POST /admin/default-avatar/update` | [default_avatar.api:38](../../platform-base/api/desc/default_avatar.api#L38) |
| 昵称库 | `platform-base` | `POST /admin/nickname/create` | [nickname.api:27](../../platform-base/api/desc/nickname.api#L27) |
| 昵称库 | `platform-base` | `POST /admin/nickname/update` | [nickname.api:29](../../platform-base/api/desc/nickname.api#L29) |
| 昵称库 | `platform-base` | `POST /admin/nickname/delete` | [nickname.api:31](../../platform-base/api/desc/nickname.api#L31) |
| 地区 | `platform-base` | `POST /admin/region/update` | [region.api:87](../../platform-base/api/desc/region.api#L87) |
| 地区 | `platform-base` | `POST /admin/region/reorder` | [region.api:103](../../platform-base/api/desc/region.api#L103) |
| 资源上传 | `platform-base` | `POST /resource/upload` | [resource.api:28](../../platform-base/api/desc/resource.api#L28) |
| 时区 | `platform-base` | `POST /admin/timezone/update` | [timezone.api:83](../../platform-base/api/desc/timezone.api#L83) |
| 时区 | `platform-base` | `POST /admin/timezone/reorder` | [timezone.api:99](../../platform-base/api/desc/timezone.api#L99) |
| 默认 VIP 图标 | `platform-base` | `POST /admin/vip-default-icon/save` | [vip_default_icon.api:38](../../platform-base/api/desc/vip_default_icon.api#L38) |

### 总站与分站共用

| 模块 | 服务 | 接口 | 路由定义 |
| --- | --- | --- | --- |
| 权限 | `core` | `POST /core/authority/menu/update` | [authority.api:58](../../core/api/desc/core/authority.api#L58) |
| 权限 | `core` | `POST /core/authority/api/update` | [authority.api:66](../../core/api/desc/core/authority.api#L66) |
| 菜单 | `core` | `POST /core/menu/create` | [menu.api:155](../../core/api/desc/core/menu.api#L155) |
| 菜单 | `core` | `POST /core/menu/update` | [menu.api:159](../../core/api/desc/core/menu.api#L159) |
| 菜单 | `core` | `POST /core/menu/delete` | [menu.api:163](../../core/api/desc/core/menu.api#L163) |
| 后台开户与会话 | `core` | `POST /core/previewToken` | [public.api:53](../../core/api/desc/core/public.api#L53) |
| 角色 | `core` | `POST /core/role/create` | [role.api:92](../../core/api/desc/core/role.api#L92) |
| 角色 | `core` | `POST /core/role/update` | [role.api:96](../../core/api/desc/core/role.api#L96) |
| 角色 | `core` | `POST /core/role/delete` | [role.api:100](../../core/api/desc/core/role.api#L100) |
| 后台用户 | `core` | `POST /core/user/password/self` | [user.api:120](../../core/api/desc/core/user.api#L120) |
| 后台用户 | `core` | `POST /core/user/create` | [user.api:131](../../core/api/desc/core/user.api#L131) |
| 后台用户 | `core` | `POST /core/user/update` | [user.api:135](../../core/api/desc/core/user.api#L135) |
| 后台用户 | `core` | `POST /core/user/delete` | [user.api:139](../../core/api/desc/core/user.api#L139) |
| 后台用户 | `core` | `POST /core/user/password` | [user.api:151](../../core/api/desc/core/user.api#L151) |
| 后台用户 | `core` | `POST /core/user/roles` | [user.api:155](../../core/api/desc/core/user.api#L155) |
| 后台用户 | `core` | `POST /core/user/ipWhitelist` | [user.api:159](../../core/api/desc/core/user.api#L159) |

### 分站

| 模块 | 服务 | 接口 | 路由定义 |
| --- | --- | --- | --- |
| 会员注册 | `member-h5-api` | `POST /member/register` | [register.api:86](../../member-h5-api/desc/member/register.api#L86) |
| 活动管理 | `operator-admin-api` | `POST /activity/create` | [manage.api:390](../../operator-admin-api/desc/activity/manage.api#L390) |
| 活动管理 | `operator-admin-api` | `POST /activity/update` | [manage.api:394](../../operator-admin-api/desc/activity/manage.api#L394) |
| 活动管理 | `operator-admin-api` | `POST /activity/close` | [manage.api:414](../../operator-admin-api/desc/activity/manage.api#L414) |
| 活动管理 | `operator-admin-api` | `POST /activity/publish` | [manage.api:418](../../operator-admin-api/desc/activity/manage.api#L418) |
| 活动订单 | `operator-admin-api` | `POST /activity/order/audit` | [order.api:151](../../operator-admin-api/desc/activity/order.api#L151) |
| 代理申请 | `operator-admin-api` | `POST /agent/apply/review` | [apply.api:75](../../operator-admin-api/desc/agent/apply.api#L75) |
| 代理配置 | `operator-admin-api` | `POST /agent/config/update` | [config.api:46](../../operator-admin-api/desc/agent/config.api#L46) |
| 代理充值订单 | `operator-admin-api` | `POST /finance/deposit-order/add` | [deposit_order.api:134](../../operator-admin-api/desc/finance/deposit_order.api#L134) |
| 代理充值订单 | `operator-admin-api` | `POST /finance/deposit-order/claim` | [deposit_order.api:142](../../operator-admin-api/desc/finance/deposit_order.api#L142) |
| 代理充值订单 | `operator-admin-api` | `POST /finance/deposit-order/release` | [deposit_order.api:146](../../operator-admin-api/desc/finance/deposit_order.api#L146) |
| 代理充值订单 | `operator-admin-api` | `POST /finance/deposit-order/approve` | [deposit_order.api:150](../../operator-admin-api/desc/finance/deposit_order.api#L150) |
| 代理充值订单 | `operator-admin-api` | `POST /finance/deposit-order/reject` | [deposit_order.api:154](../../operator-admin-api/desc/finance/deposit_order.api#L154) |
| 代理充值订单 | `operator-admin-api` | `POST /finance/deposit-order/freeze` | [deposit_order.api:158](../../operator-admin-api/desc/finance/deposit_order.api#L158) |
| 代理充值订单 | `operator-admin-api` | `POST /finance/deposit-order/unfreeze` | [deposit_order.api:162](../../operator-admin-api/desc/finance/deposit_order.api#L162) |
| 代理等级 | `operator-admin-api` | `POST /agent/level/update` | [level.api:35](../../operator-admin-api/desc/agent/level.api#L35) |
| 代理管理 | `operator-admin-api` | `POST /agent/create` | [manage.api:75](../../operator-admin-api/desc/agent/manage.api#L75) |
| 代理资料与权限 | `operator-admin-api` | `POST /agent/password/reset` | [profile.api:154](../../operator-admin-api/desc/agent/profile.api#L154) |
| 代理资料与权限 | `operator-admin-api` | `POST /agent/withdraw-password/reset` | [profile.api:158](../../operator-admin-api/desc/agent/profile.api#L158) |
| 代理资料与权限 | `operator-admin-api` | `POST /agent/share-rate/update` | [profile.api:162](../../operator-admin-api/desc/agent/profile.api#L162) |
| 代理资料与权限 | `operator-admin-api` | `POST /agent/payout-restricted/update` | [profile.api:166](../../operator-admin-api/desc/agent/profile.api#L166) |
| 代理资料与权限 | `operator-admin-api` | `POST /agent/status/update` | [profile.api:170](../../operator-admin-api/desc/agent/profile.api#L170) |
| 代理资料与权限 | `operator-admin-api` | `POST /agent/remark/update` | [profile.api:174](../../operator-admin-api/desc/agent/profile.api#L174) |
| 代理资料与权限 | `operator-admin-api` | `POST /agent/profile/update` | [profile.api:178](../../operator-admin-api/desc/agent/profile.api#L178) |
| 代理流水 | `operator-admin-api` | `POST /finance/turnover/add` | [turnover.api:70](../../operator-admin-api/desc/finance/turnover.api#L70) |
| 会员自动层级 | `operator-admin-api` | `POST /member/auto-level/create` | [auto_level.api:65](../../operator-admin-api/desc/member/auto_level.api#L65) |
| 会员固定层级 | `operator-admin-api` | `POST /member/fixed-level/create` | [fixed_level.api:81](../../operator-admin-api/desc/member/fixed_level.api#L81) |
| 会员固定层级 | `operator-admin-api` | `POST /member/fixed-level/update` | [fixed_level.api:85](../../operator-admin-api/desc/member/fixed_level.api#L85) |
| 会员固定层级 | `operator-admin-api` | `POST /member/fixed-level/delete` | [fixed_level.api:89](../../operator-admin-api/desc/member/fixed_level.api#L89) |
| 会员管理 | `operator-admin-api` | `POST /member/contact/update` | [manage.api:342](../../operator-admin-api/desc/member/manage.api#L342) |
| 会员管理 | `operator-admin-api` | `POST /member/status/update` | [manage.api:370](../../operator-admin-api/desc/member/manage.api#L370) |
| 会员管理 | `operator-admin-api` | `POST /member/auth/errors/reset` | [manage.api:373](../../operator-admin-api/desc/member/manage.api#L373) |
| 会员管理 | `operator-admin-api` | `POST /member/remark/update` | [manage.api:358](../../operator-admin-api/desc/member/manage.api#L358) |
| 会员管理 | `operator-admin-api` | `POST /member/chat/update` | [manage.api:361](../../operator-admin-api/desc/member/manage.api#L361) |
| 会员管理 | `operator-admin-api` | `POST /member/betting/update` | [manage.api:364](../../operator-admin-api/desc/member/manage.api#L364) |
| 会员管理 | `operator-admin-api` | `POST /member/withdrawal/update` | [manage.api:367](../../operator-admin-api/desc/member/manage.api#L367) |
| 会员管理 | `operator-admin-api` | `POST /member/level/auto/update` | [manage.api:370](../../operator-admin-api/desc/member/manage.api#L370) |
| 会员管理 | `operator-admin-api` | `POST /member/level/fixed/update` | [manage.api:373](../../operator-admin-api/desc/member/manage.api#L373) |
| 会员管理 | `operator-admin-api` | `POST /member/create` | [manage.api:377](../../operator-admin-api/desc/member/manage.api#L377) |
| 会员管理 | `operator-admin-api` | `POST /member/batch/create` | [manage.api:432](../../operator-admin-api/desc/member/manage.api#L432) |
| 会员管理 | `operator-admin-api` | `POST /member/contact/binding-codes/send` | [manage.api:497](../../operator-admin-api/desc/member/manage.api#L497) |
| 会员管理 | `operator-admin-api` | `POST /member/export/v2` | [manage.api:546](../../operator-admin-api/desc/member/manage.api#L546) |
| 会员 VIP | `operator-admin-api` | `POST /member/vip/config/update` | [vip.api:174](../../operator-admin-api/desc/member/vip.api#L174) |
| 会员 VIP | `operator-admin-api` | `POST /member/vip/level/create` | [vip.api:186](../../operator-admin-api/desc/member/vip.api#L186) |
| 会员 VIP | `operator-admin-api` | `POST /member/vip/level/update` | [vip.api:190](../../operator-admin-api/desc/member/vip.api#L190) |
| 会员 VIP | `operator-admin-api` | `POST /member/vip/level/delete` | [vip.api:194](../../operator-admin-api/desc/member/vip.api#L194) |
| 会员 VIP | `operator-admin-api` | `POST /member/vip/icon/update` | [vip.api:202](../../operator-admin-api/desc/member/vip.api#L202) |
| 会员 VIP | `operator-admin-api` | `POST /member/vip/icon/reset` | [vip.api:206](../../operator-admin-api/desc/member/vip.api#L206) |
| 资源上传 | `operator-admin-api` | `POST /resource/upload` | [resource.api:28](../../operator-admin-api/desc/resource.api#L28) |
| 任务管理 | `operator-admin-api` | `POST /task/config/update` | [manage.api:187](../../operator-admin-api/desc/task/manage.api#L187) |
| 任务管理 | `operator-admin-api` | `POST /task/reward/update-status` | [manage.api:195](../../operator-admin-api/desc/task/manage.api#L195) |
| 任务管理 | `operator-admin-api` | `POST /task/global-config/update` | [manage.api:203](../../operator-admin-api/desc/task/manage.api#L203) |
| 站点配置 | `operator-admin-api` | `PUT /operator/regions` | [site_config.api:208](../../operator-admin-api/desc/site/site_config.api#L208) |
| 站点配置 | `operator-admin-api` | `PUT /operator/languages` | [site_config.api:212](../../operator-admin-api/desc/site/site_config.api#L212) |
| 站点配置 | `operator-admin-api` | `PUT /operator/settings` | [site_config.api:216](../../operator-admin-api/desc/site/site_config.api#L216) |

### 需要单独核对调用入口的 RPC

| 站点 | 模块 | 接口 | 记录范围 |
| --- | --- | --- | --- |
| 总站发起、分站执行 | 开厅 | `OperatorService.Initialize`、`InitializeBasicResources`、`InitializeDomains`、`DeleteOperatorBasicResources`、`DeleteOperatorDomains` | 记录开厅、独立执行的资源或域名变更及补偿结果，带操作人和目标站点 |
| 分站 | CRM 初始化 | `Init` | 记录独立触发的 CRM 初始化及结果 |
| 分站 | 代理自助管理 | `addSubAgent`、`addAgentApply`、`updateLoginPassword`、`updateWithdrawPassword`、`deleteAgent` | 记录代理主动操作或独立后台调用 |
| 分站 | 会员自动层级 | 自动层级 RPC `Update`、`Delete` | 独立开放或调用时记录层级变更 |
| 分站 | 会员导出 | `MemberExport.Export` | 与 `/member/export/v2` 属于同一用户操作时共用一条审计 |
| 分站 | 会员钱包 | `CreateWallet`、`DepositCredit`、`DepositBonus`、`WithdrawalFreeze`、`WithdrawalPayout`、`WithdrawalUnfreeze`、`GameBet`、`GameBetCancel`、`GameSettlement`、`GameTip`、`GameRebate`、`GameSettlementRollback`、`ActivityReward`、`TaskReward`、`CommissionCredit`、`FeedbackReward`、`VipReward` | 人工发起或人工补偿时审计业务指令。自动交易保留钱包流水和业务事件，按业务关联 ID 追溯 |

RPC 定义见 [CRM](../../operator-crm/service/crm/rpc/proto/crm.proto)、[分站基础服务](../../operator-base/rpc/proto/operator_base.proto) 和 [会员钱包](../../operator-wallet/service/member_wallet/rpc/proto/member_wallet.proto)。同一业务从 HTTP 穿过多个 RPC 时，在能判断业务结果的边界记录一次。

## 字段与当前接入

- OSS 上传链路支持分站服务认证。表中的 OSS 配置与文件管理按总站入口归类，上传、预签名和完成确认按实际发起站点归档。分站资源上传委托 OSS 时，关联同一业务请求。

- 站点、操作人和客户端 IP 优先从可信鉴权及请求上下文取得。分站会员创建已从 `OperatorClaims.OperatorCode` 取 `site_code`，从 `UserID` 取操作人。总站跨站操作需同时保留操作人所属域和被操作站点。
- 业务层提供动作、模块、菜单、目标、结果及必要的变更摘要。记录成功、失败及已提交后发生的部分失败。密码、令牌、验证码和完整联系方式不得进入快照。
- 后台会员和代理操作当前没有接入 Log Center 上报。表中接口保留为接入清单。
- 会员导出和国际化导出列入操作审计。H5 注册属于分站会员账号生命周期。

参考 [Log Center 全链路](log-center-flow.md)。
