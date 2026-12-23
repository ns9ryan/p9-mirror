# Agent Admin API

> 代理后台 HTTP 接口文档，基于 `agent-admin-api/desc/main.api` 自动生成。
> 服务监听端口：**38011**
> 响应信封：`{"code":0,"msg":"ok","data":{...}}`，失败时 HTTP status = body code，无 `data` 字段。

---

## 目录

- [公开接口（无鉴权）](#公开接口无鉴权)
  - [POST /login](#post-login)
  - [POST /refresh](#post-refresh)
- [国际化（可选鉴权）](#国际化可选鉴权)
  - [GET /i18n/lang/enabled](#get-i18nlangenabled)
  - [GET /i18n/dict](#get-i18ndict)
- [认证](#认证)
  - [POST /logout](#post-logout)
  - [POST /logout/all](#post-logoutall)
- [菜单](#菜单)
  - [GET /menu/role](#get-menurole)
- [代理管理](#代理管理)
  - [POST /agent/list](#post-agentlist)
  - [GET /agent/detail](#get-agentdetail)
  - [POST /agent/create](#post-agentcreate)
  - [POST /agent/delete](#post-agentdelete)
  - [POST /agent/update/status](#post-agentupdatestatus)
  - [POST /agent/update/share-rate](#post-agentupdateshare-rate)
  - [POST /agent/update/payout-restricted](#post-agentupdatepayout-restricted)
  - [POST /agent/update/remark](#post-agentupdateremark)
  - [POST /agent/update/profile](#post-agentupdateprofile)
  - [POST /agent/update/reset-password](#post-agentupdatereset-password)
  - [GET /agent/check-account](#get-agentcheck-account)
  - [POST /agent/op-log/list](#post-agentop-loglist)
- [个人中心](#个人中心)
  - [GET /agent/profile](#get-agentprofile)
  - [POST /agent/profile/update](#post-agentprofileupdate)
  - [POST /agent/profile/password](#post-agentprofilepassword)
  - [POST /agent/profile/withdraw-password](#post-agentprofilewithdraw-password)
- [登录日志](#登录日志)
  - [POST /agent/login-log/list](#post-agentlogin-loglist)
- [审计日志](#审计日志)
  - [POST /agent/audit/login/list](#post-agentauditloginlist)
  - [POST /agent/audit/op/list](#post-agentauditoplist)
  - [GET /agent/audit/op/action-keys](#post-agentauditopaction-keys)
- [会员管理](#会员管理)
  - [POST /member/create](#post-membercreate)
  - [POST /member/list](#post-memberlist)
  - [GET /member/detail](#get-memberdetail)
  - [POST /member/update/status](#post-memberupdatestatus)
  - [POST /member/update/remark](#post-memberupdateremark)
  - [POST /member/update/contact](#post-memberupdatecontact)
  - [POST /member/update/switch](#post-memberupdateswitch)
  - [POST /member/contact/binding-codes/send](#post-membercontactbinding-codessend)
  - [POST /member/deposit-record/list](#post-memberdeposit-recordlist)
- [基础](#基础)
  - [GET /ping](#get-ping)

---

## 公开接口（无鉴权）

### POST /login

登录，返回访问令牌和用户信息。

**请求**

| 字段 | 位置 | 必填 | 类型 | 说明 |
| --- | --- | --- | --- | --- |
| `account` | json | 是 | string | 代理账号 |
| `password` | json | 是 | string | 密码 |
| `operator_code` | json | 否 | string | 分站编码 |
| `login_type` | json | 否 | int32 | 登录类型，1=账号密码 |
| `device_type` | json | 否 | int32 | 登录设备 |

**响应**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `token.access_token` | string | 访问令牌 |
| `token.refresh_token` | string | 刷新令牌 |
| `token.expire` | int64 | 访问令牌过期时间，Unix 秒 |
| `token.refresh_expire` | int64 | 刷新令牌过期时间，Unix 秒 |
| `user.id` | int64 | 用户 ID |
| `user.realname` | string | 用户编码 |
| `user.display_name` | string | 显示名 |
| `user.status` | int32 | 状态 |
| `user.home_path` | string | 首页路径 |
| `user.created_at` | int64 | 创建时间，Unix 秒 |
| `user.last_login_at` | int64 | 最近登录时间，Unix 秒 |
| `user.mobile` | string | 手机号 |
| `user.email` | string | 邮箱 |

```json
{
  "code": 0,
  "msg": "ok",
  "data": {
    "token": {
      "access_token": "eyJ...",
      "refresh_token": "eyJ...",
      "expire": 1734100000,
      "refresh_expire": 1734200000
    },
    "user": {
      "id": 1,
      "realname": "agent001",
      "display_name": "代理001",
      "status": 1,
      "home_path": "/dashboard",
      "created_at": 1700000000,
      "last_login_at": 1734090000,
      "mobile": "13800138000",
      "email": "agent@example.com"
    }
  }
}
```

---

### POST /refresh

用刷新令牌换取新的访问令牌，响应结构与 `/login` 相同。

**请求**

| 字段 | 位置 | 必填 | 类型 | 说明 |
| --- | --- | --- | --- | --- |
| `refresh_token` | json | 是 | string | 刷新令牌 |

**响应**

同 [POST /login](#post-login) 响应结构。

```json
{
  "code": 0,
  "msg": "ok",
  "data": {
    "token": {
      "access_token": "eyJ...",
      "refresh_token": "eyJ...",
      "expire": 1734100000,
      "refresh_expire": 1734200000
    },
    "user": { "id": 1, "realname": "agent001", "display_name": "代理001", "status": 1, "created_at": 1700000000 }
  }
}
```

---

## 国际化（可选鉴权）

> 以下两个接口使用宽松鉴权（`JwtWithoutError`），token 无效时仍放行，claims 为空。

### GET /i18n/lang/enabled

获取当前站点已开启的语言列表。

**请求**

| 字段 | 位置 | 必填 | 类型 | 说明 |
| --- | --- | --- | --- | --- |
| `operator_code` | query | 否 | string | 分站编码，无 token claims 时必填 |

**响应**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `list[].id` | int64 | 语言 ID |
| `list[].lang` | string | 语言码，如 `zh-CN` |
| `list[].name` | string | 显示名 |
| `total` | int64 | 总数 |

```json
{
  "code": 0,
  "msg": "ok",
  "data": {
    "list": [
      { "id": 1, "lang": "zh-CN", "name": "简体中文" }
    ],
    "total": 1
  }
}
```

---

### GET /i18n/dict

下发 i18n 词条字典。

**请求**

| 字段 | 位置 | 必填 | 类型 | 说明 |
| --- | --- | --- | --- | --- |
| `i18n_code` | query | 是 | string | 站点编码 |
| `i18n_group` | query | 否 | string | 分组，空则返回全部分组 |
| `lang` | query | 否 | string | 语言码，空则从 ctx 取 |

**响应**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `items` | map[string]string | trans_key → 翻译值 |

```json
{
  "code": 0,
  "msg": "ok",
  "data": {
    "items": {
      "common.confirm": "确认",
      "common.cancel": "取消"
    }
  }
}
```

---

## 认证

> 以下接口需携带有效 JWT（`Authorization: Bearer <access_token>`）。

### POST /logout

退出当前设备登录，使指定 refresh_token 失效。

**请求**

| 字段 | 位置 | 必填 | 类型 | 说明 |
| --- | --- | --- | --- | --- |
| `refresh_token` | json | 是 | string | 刷新令牌 |

**响应**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `result` | string | 操作结果信息 |

```json
{ "code": 0, "msg": "ok", "data": { "result": "ok" } }
```

---

### POST /logout/all

退出当前账号的全部登录会话。

**请求**

无请求体。

**响应**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `result` | string | 操作结果信息 |

```json
{ "code": 0, "msg": "ok", "data": { "result": "ok" } }
```

---

## 菜单

### GET /menu/role

获取当前登录代理的菜单树（按角色权限过滤）。

**请求**

无请求参数。

**响应**

返回 `[]MenuNode` 数组（data 直接为数组）。

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `[].id` | int64 | 菜单 ID |
| `[].parent_id` | int64 | 父级 ID |
| `[].menu_type` | int32 | 菜单类型 |
| `[].path` | string | 路由路径 |
| `[].name` | string | 路由名 |
| `[].component` | string | 前端组件 |
| `[].redirect` | string | 重定向 |
| `[].title` | string | 标题 |
| `[].icon` | string | 图标 |
| `[].permission` | string | 权限码 |
| `[].hide_menu` | int32 | 是否隐藏，0=显示 |
| `[].sort` | int32 | 排序 |
| `[].children` | []MenuNode | 子菜单（递归同结构） |

```json
{
  "code": 0,
  "msg": "ok",
  "data": [
    {
      "id": 1,
      "parent_id": 0,
      "menu_type": 1,
      "path": "/dashboard",
      "name": "Dashboard",
      "component": "LAYOUT",
      "redirect": "",
      "title": "首页",
      "icon": "home",
      "permission": "",
      "hide_menu": 0,
      "sort": 1,
      "children": []
    }
  ]
}
```

---

## 代理管理

### POST /agent/list

分页查询当前代理名下的代理列表，支持多条件筛选。

**请求**

| 字段 | 位置 | 必填 | 类型 | 说明 |
| --- | --- | --- | --- | --- |
| `page` | json | 否 | int32 | 页码，从 1 起，默认 1 |
| `page_size` | json | 否 | int32 | 每页条数，默认 20，最大 100 |
| `register_source` | json | 否 | int32 | 注册来源：0不限 1PC 2App 3管理员 4代理 |
| `level` | json | 否 | int32 | 代理层级，0不限 |
| `status` | json | 否 | int32 | 账号状态：0不限 1正常 2冻结 3禁用 |
| `payout_restricted` | json | 否 | int32 | 出款限制：0不限 1不限制 2限制本人 3限制全线 |
| `time_filter_type` | json | 否 | int32 | 时间类型：0不筛 1注册时间 2最后登录 |
| `time_start` | json | 否 | int64 | 时间起始，Unix 秒 |
| `time_end` | json | 否 | int64 | 时间结束，Unix 秒 |
| `number_filter_type` | json | 否 | int32 | 数值类型：0不筛 1直属会员 2直属代理 3所有下级代理 4所有会员 5占成 |
| `number_min` | json | 否 | int64 | 数值最小值 |
| `number_max` | json | 否 | int64 | 数值最大值 |
| `agent_filter_type` | json | 否 | int32 | 代理筛选类型：0不筛 1本人 2上级；传 2 时配合 `agent_keyword` 查询指定代理的直属下级代理 |
| `agent_keyword` | json | 否 | string | 代理关键字：纯数字按ID，否则账号模糊 |

**响应**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `list[].id` | int64 | 代理 ID |
| `list[].account` | string | 账号 |
| `list[].level` | int32 | 层级 |
| `list[].level_alias` | string | 层级别名 |
| `list[].parent_id` | int64 | 直接上级 ID |
| `list[].parent_account` | string | 直接上级账号 |
| `list[].top_id` | int64 | 顶层代理 ID |
| `list[].top_account` | string | 顶层代理账号 |
| `list[].register_source` | int32 | 注册来源 |
| `list[].direct_member_count` | int64 | 直属会员数 |
| `list[].direct_agent_count` | int64 | 直属代理数 |
| `list[].total_member_count` | int64 | 所有会员数 |
| `list[].total_agent_count` | int64 | 所有代理数 |
| `list[].share_rate` | int32 | 占成比例，百分比 |
| `list[].wallet_balance` | int64 | 钱包余额，最小货币单位 |
| `list[].total_commission` | int64 | 累计佣金，最小货币单位 |
| `list[].unpaid_commission` | int64 | 未发放佣金，最小货币单位 |
| `list[].status` | int32 | 账号状态 |
| `list[].payout_restricted` | int32 | 出款限制 |
| `list[].remark` | string | 备注 |
| `list[].promo_link` | string | 推广链接 |
| `list[].register_at` | int64 | 注册时间，Unix 秒 |
| `list[].last_login_at` | int64 | 最后登录时间，Unix 秒 |
| `total` | int64 | 总条数 |

```json
{
  "code": 0,
  "msg": "ok",
  "data": {
    "list": [
      {
        "id": 10,
        "account": "sub001",
        "level": 2,
        "level_alias": "二级代理",
        "parent_id": 1,
        "parent_account": "agent001",
        "top_id": 1,
        "top_account": "agent001",
        "register_source": 4,
        "direct_member_count": 20,
        "direct_agent_count": 2,
        "total_member_count": 50,
        "total_agent_count": 5,
        "share_rate": 50,
        "wallet_balance": 100000,
        "total_commission": 500000,
        "unpaid_commission": 10000,
        "status": 1,
        "payout_restricted": 1,
        "remark": "",
        "promo_link": "https://example.com/r/sub001",
        "register_at": 1700000000,
        "last_login_at": 1734090000
      }
    ],
    "total": 1
  }
}
```

---

### GET /agent/detail

获取指定代理的详细资料。

**请求**

| 字段 | 位置 | 必填 | 类型 | 说明 |
| --- | --- | --- | --- | --- |
| `id` | query | 是 | int64 | 代理 ID |

**响应**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `agent_id` | int64 | 代理 ID |
| `status` | int32 | 账号状态：1正常 2冻结 3禁用 |
| `register_source` | int32 | 注册来源 |
| `promo_code` | string | 推广码 |
| `parent_account` | string | 上级账号 |
| `register_at` | int64 | 注册时间，Unix 秒 |
| `last_login_at` | int64 | 最后登录时间，Unix 秒 |
| `last_login_ip` | string | 最后登录 IP |
| `last_login_udid` | string | 最后登录设备码 |
| `share_rate` | int32 | 当前占成，百分比 0~100 |
| `login_count` | int64 | 登录次数 |
| `invite_member_count` | int64 | 邀请会员数，等于该代理的直属会员数 |
| `payout_restricted` | int32 | 出款限制：1不限制 2限制本人 3限制全线 |
| `agent_type` | int32 | 代理类型：1现金 2信用 |
| `avatar_url` | string | 头像 |
| `realname` | string | 真实姓名 |
| `telegram` | string | Telegram |
| `facebook` | string | Facebook |
| `whatsapp` | string | WhatsApp |
| `mobile` | string | 手机号 |
| `nickname` | string | 昵称 |
| `id_document_no` | string | 证件号 |
| `zalo` | string | Zalo |
| `twitter` | string | Twitter |
| `line` | string | Line |
| `email` | string | 邮箱 |
| `remark` | string | 备注 |

```json
{
  "code": 0,
  "msg": "ok",
  "data": {
    "agent_id": 10,
    "status": 1,
    "register_source": 4,
    "promo_code": "SUB001",
    "parent_account": "agent001",
    "register_at": 1700000000,
    "last_login_at": 1734090000,
    "last_login_ip": "1.2.3.4",
    "last_login_udid": "abc-123",
    "share_rate": 50,
    "login_count": 100,
    "invite_member_count": 20,
    "payout_restricted": 1,
    "agent_type": 1,
    "avatar_url": "",
    "realname": "张三",
    "telegram": "",
    "facebook": "",
    "whatsapp": "",
    "mobile": "13800138000",
    "nickname": "sub001",
    "id_document_no": "",
    "zalo": "",
    "twitter": "",
    "line": "",
    "email": "",
    "remark": ""
  }
}
```

---

### POST /agent/create

当前登录代理创建直属下级代理。

**请求**

| 字段 | 位置 | 必填 | 类型 | 说明 |
| --- | --- | --- | --- | --- |
| `account` | json | 是 | string | 账号，4-20位 |
| `password` | json | 是 | string | 密码，8-32位 |
| `withdraw_password` | json | 否 | string | 提现密码，6位纯数字 |
| `agent_type` | json | 是 | int32 | 代理类型：1现金 2信用 |
| `share_rate` | json | 是 | int32 | 占成比例，百分比 0~10000，不能超过本人占成 |
| `register_ip` | json | 否 | string | 注册 IP |
| `remark` | json | 否 | string | 备注 |

**响应**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | int64 | 新建代理 ID |
| `account` | string | 账号 |
| `code` | string | 代理编码 |
| `parent_id` | int64 | 直属上级 ID |
| `top_id` | int64 | 顶级代理 ID |
| `level` | int32 | 层级 |
| `share_rate` | int32 | 分成比例 |

```json
{
  "code": 0,
  "msg": "ok",
  "data": {
    "id": 100,
    "account": "sub001",
    "code": "AGT100",
    "parent_id": 10,
    "top_id": 1,
    "level": 2,
    "share_rate": 50
  }
}
```

---

### POST /agent/delete

软删除指定代理。

**请求**

| 字段 | 位置 | 必填 | 类型 | 说明 |
| --- | --- | --- | --- | --- |
| `agent_id` | json | 是 | int64 | 目标代理 ID |

**响应**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `result` | string | 操作结果信息 |

```json
{ "code": 0, "msg": "ok", "data": { "result": "ok" } }
```

---

### POST /agent/update/status

修改指定代理的账号状态。

**请求**

| 字段 | 位置 | 必填 | 类型 | 说明 |
| --- | --- | --- | --- | --- |
| `agent_id` | json | 是 | int64 | 目标代理 ID |
| `status` | json | 是 | int32 | 新状态：1正常 2冻结 3禁用 |

**响应**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `result` | string | 操作结果信息 |

```json
{ "code": 0, "msg": "ok", "data": { "result": "ok" } }
```

---

### POST /agent/update/share-rate

修改指定代理的占成比例。

**请求**

| 字段 | 位置 | 必填 | 类型 | 说明 |
| --- | --- | --- | --- | --- |
| `agent_id` | json | 是 | int64 | 目标代理 ID |
| `share_rate` | json | 是 | int32 | 新占成比例，百分比 0~10000 |

**响应**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `result` | string | 操作结果信息 |

```json
{ "code": 0, "msg": "ok", "data": { "result": "ok" } }
```

---

### POST /agent/update/payout-restricted

修改指定代理的出款限制。

**请求**

| 字段 | 位置 | 必填 | 类型 | 说明 |
| --- | --- | --- | --- | --- |
| `agent_id` | json | 是 | int64 | 目标代理 ID |
| `payout_restricted` | json | 是 | int32 | 出款限制：1不限制 2限制本人 3限制全线 |

**响应**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `result` | string | 操作结果信息 |

```json
{ "code": 0, "msg": "ok", "data": { "result": "ok" } }
```

---

### POST /agent/update/remark

修改指定代理的备注，空字符串表示清空。

**请求**

| 字段 | 位置 | 必填 | 类型 | 说明 |
| --- | --- | --- | --- | --- |
| `agent_id` | json | 是 | int64 | 目标代理 ID |
| `remark` | json | 是 | string | 备注内容，空字符串表示清空 |

**响应**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `result` | string | 操作结果信息 |

```json
{ "code": 0, "msg": "ok", "data": { "result": "ok" } }
```

---

### POST /agent/update/profile

修改指定代理的联系资料，通过 `field_type` 控制更新哪个字段。

**请求**

| 字段 | 位置 | 必填 | 类型 | 说明 |
| --- | --- | --- | --- | --- |
| `agent_id` | json | 是 | int64 | 目标代理 ID |
| `field_type` | json | 是 | int32 | 字段类型：0全部 1头像 2真实姓名 3Telegram 4Facebook 5WhatsApp 6手机 7昵称 8证件号 9Zalo 10Twitter 11Line 12邮箱 |
| `avatar_url` | json | 否 | string | 头像 URL |
| `realname` | json | 否 | string | 真实姓名 |
| `telegram` | json | 否 | string | Telegram |
| `facebook` | json | 否 | string | Facebook |
| `whatsapp` | json | 否 | string | WhatsApp |
| `mobile` | json | 否 | string | 手机号 |
| `nickname` | json | 否 | string | 昵称 |
| `id_document_no` | json | 否 | string | 证件号 |
| `zalo` | json | 否 | string | Zalo |
| `twitter` | json | 否 | string | Twitter |
| `line` | json | 否 | string | Line |
| `email` | json | 否 | string | 邮箱 |

**响应**

返回更新后的完整代理资料，结构同 [GET /agent/detail](#get-agentdetail)。

```json
{ "code": 0, "msg": "ok", "data": { "agent_id": 10, "nickname": "新昵称", "..." : "..." } }
```

---

### POST /agent/update/reset-password

重置指定代理的登录密码，由系统随机生成新密码并返回，无需传旧密码。

**请求**

| 字段 | 位置 | 必填 | 类型 | 说明 |
| --- | --- | --- | --- | --- |
| `agent_id` | json | 是 | int64 | 目标代理 ID |

**响应**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `password` | string | 重置后的新登录密码，需将此密码告知代理 |

```json
{
  "code": 0,
  "msg": "ok",
  "data": {
    "password": "xK3m9pQr"
  }
}
```

---

### GET /agent/check-account

检查代理账号是否已被占用，用于创建代理前的实时验重。

**请求**

| 字段 | 位置 | 必填 | 类型 | 说明 |
| --- | --- | --- | --- | --- |
| `account` | query | 是 | string | 待检查的登录账号，4-20位 |

**响应**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `exists` | bool | `true`=账号已被占用，`false`=账号可用 |

```json
{
  "code": 0,
  "msg": "ok",
  "data": {
    "exists": false
  }
}
```

---

### POST /agent/op-log/list

查询代理/会员操作日志列表。

**请求**

| 字段 | 位置 | 必填 | 类型 | 说明 |
| --- | --- | --- | --- | --- |
| `op_target_id` | json | 是 | int64 | 操作目标 ID |
| `op_target_type` | json | 是 | int32 | 操作目标类型：1代理 2会员 |
| `page` | json | 否 | int32 | 页码，从 1 起 |
| `page_size` | json | 否 | int32 | 每页条数，默认 20，最大 100 |
| `time_start` | json | 否 | int64 | 操作时间起始，Unix 秒 |
| `time_end` | json | 否 | int64 | 操作时间结束，Unix 秒 |
| `result` | json | 否 | int32 | 结果：0不限 1成功 2失败 |

**响应**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `list[].id` | int64 | 日志 ID |
| `list[].op_target_id` | int64 | 操作目标 ID |
| `list[].op_target_type` | int32 | 操作目标类型：1代理 2会员 |
| `list[].op_target_account` | string | 操作目标账号 |
| `list[].admin_id` | int64 | 操作人 ID |
| `list[].admin_type` | int32 | 操作人类型：1管理员 2代理 |
| `list[].admin_account` | string | 操作人账号 |
| `list[].action` | string | 操作动作 code |
| `list[].before_value` | string | 变更前 |
| `list[].after_value` | string | 变更后 |
| `list[].client_ip` | string | 客户端 IP |
| `list[].login_device` | string | 设备 User-Agent |
| `list[].udid` | string | 设备码 |
| `list[].operated_at` | int64 | 操作时间，Unix 秒 |
| `list[].result` | int32 | 结果：1成功 2失败 |
| `list[].fail_reason` | string | 失败原因 |
| `total` | int64 | 总条数 |

```json
{
  "code": 0,
  "msg": "ok",
  "data": {
    "list": [
      {
        "id": 1,
        "op_target_id": 10,
        "op_target_type": 1,
        "op_target_account": "sub001",
        "admin_id": 1,
        "admin_type": 2,
        "admin_account": "agent001",
        "action": "update_status",
        "before_value": "1",
        "after_value": "2",
        "client_ip": "1.2.3.4",
        "login_device": "Chrome/120",
        "udid": "abc-123",
        "operated_at": 1734090000,
        "result": 1,
        "fail_reason": ""
      }
    ],
    "total": 1
  }
}
```

---

## 个人中心

### GET /agent/profile

获取当前登录代理的本人资料。

**请求**

无请求参数。

**响应**

结构同 [GET /agent/detail](#get-agentdetail)。

```json
{
  "code": 0,
  "msg": "ok",
  "data": {
    "agent_id": 1,
    "status": 1,
    "share_rate": 80,
    "login_count": 200,
    "invite_member_count": 50,
    "..."  : "..."
  }
}
```

---

### POST /agent/profile/update

修改本人联系资料，通过 `field_type` 控制更新哪个字段。

**请求**

| 字段 | 位置 | 必填 | 类型 | 说明 |
| --- | --- | --- | --- | --- |
| `field_type` | json | 是 | int32 | 字段类型：0全部 1头像 2真实姓名 3Telegram 4Facebook 5WhatsApp 6手机 7昵称 8证件号 9Zalo 10Twitter 11Line 12邮箱 |
| `avatar_url` | json | 否 | string | 头像 URL |
| `realname` | json | 否 | string | 真实姓名 |
| `telegram` | json | 否 | string | Telegram |
| `facebook` | json | 否 | string | Facebook |
| `whatsapp` | json | 否 | string | WhatsApp |
| `mobile` | json | 否 | string | 手机号 |
| `nickname` | json | 否 | string | 昵称 |
| `id_document_no` | json | 否 | string | 证件号 |
| `zalo` | json | 否 | string | Zalo |
| `twitter` | json | 否 | string | Twitter |
| `line` | json | 否 | string | Line |
| `email` | json | 否 | string | 邮箱 |

**响应**

返回更新后的完整代理资料，结构同 [GET /agent/detail](#get-agentdetail)。

```json
{ "code": 0, "msg": "ok", "data": { "agent_id": 1, "nickname": "新昵称", "..." : "..." } }
```

---

### POST /agent/profile/password

修改本人登录密码。

**请求**

| 字段 | 位置 | 必填 | 类型 | 说明 |
| --- | --- | --- | --- | --- |
| `old_password` | json | 是 | string | 原密码 |
| `password` | json | 是 | string | 新密码 |

**响应**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `result` | string | 操作结果信息 |

```json
{ "code": 0, "msg": "ok", "data": { "result": "ok" } }
```

---

### POST /agent/profile/withdraw-password

修改本人提现密码。

**请求**

| 字段 | 位置 | 必填 | 类型 | 说明 |
| --- | --- | --- | --- | --- |
| `password` | json | 是 | string | 新提现密码，6位纯数字 |

**响应**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `result` | string | 操作结果信息 |

```json
{ "code": 0, "msg": "ok", "data": { "result": "ok" } }
```

---

## 登录日志

### POST /agent/login-log/list

查询代理登录日志列表，支持分页和多条件筛选。

**请求**

| 字段 | 位置 | 必填 | 类型 | 说明 |
| --- | --- | --- | --- | --- |
| `page` | json | 否 | int32 | 页码，从 1 起，默认 1 |
| `page_size` | json | 否 | int32 | 每页条数，默认 20，最大 100 |
| `time_start` | json | 否 | int64 | 开始时间，Unix 秒 |
| `time_end` | json | 否 | int64 | 结束时间，Unix 秒 |
| `login_type` | json | 否 | int32 | 登录类型 |
| `device_type` | json | 否 | int32 | 设备类型 |
| `keyword_type` | json | 否 | int32 | 关键字类型 |
| `keyword` | json | 否 | string | 关键字 |

**响应**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `list[].id` | int64 | 日志 ID |
| `list[].agent_id` | int64 | 代理 ID |
| `list[].account` | string | 账号 |
| `list[].login_type` | int32 | 登录类型 |
| `list[].login_type_label` | string | 登录类型名称 |
| `list[].login_ip` | string | 登录 IP |
| `list[].login_location` | string | 登录地点 |
| `list[].udid` | string | 设备唯一标识 |
| `list[].login_device` | string | 设备信息 |
| `list[].device_type` | int32 | 设备类型 |
| `list[].device_type_label` | string | 设备类型名称 |
| `list[].login_at` | int64 | 登录时间，Unix 秒 |
| `list[].result` | int32 | 登录结果 |
| `list[].result_label` | string | 登录结果名称 |
| `total` | int64 | 总条数 |

```json
{
  "code": 0,
  "msg": "ok",
  "data": {
    "list": [
      {
        "id": 1,
        "agent_id": 10,
        "account": "agent001",
        "login_type": 1,
        "login_type_label": "账号密码",
        "login_ip": "1.2.3.4",
        "login_location": "广东省广州市",
        "udid": "abc-123",
        "login_device": "Chrome/120 Mac",
        "device_type": 1,
        "device_type_label": "PC",
        "login_at": 1734090000,
        "result": 1,
        "result_label": "成功"
      }
    ],
    "total": 1
  }
}
```

---

## 审计日志

> 以下接口数据来自 Log Center，分页方式为游标式：响应包含 `has_more` 而非 `total`。

### POST /agent/audit/login/list

查询登录审计日志列表（来自 Log Center）。

**请求**

| 字段 | 位置 | 必填 | 类型 | 说明 |
| --- | --- | --- | --- | --- |
| `page` | json | 否 | int32 | 页码，从 1 起，默认 1 |
| `page_size` | json | 否 | int32 | 每页条数，默认 20，最大 100 |
| `time_start` | json | 否 | int64 | 开始时间，Unix 秒 |
| `time_end` | json | 否 | int64 | 结束时间，Unix 秒 |
| `status` | json | 否 | string | 结果过滤：`SUCCESS` / `FAILED` / `UNKNOWN`，空为不限 |
| `actor_account` | json | 否 | string | 操作账号搜索，空则默认当前登录账号 |

**响应**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `list[].event_id` | int64 | 事件 ID |
| `list[].actor_id` | string | 操作人 ID |
| `list[].actor_account` | string | 操作人账号 |
| `list[].event_time_ms` | int64 | 事件时间，Unix 毫秒 |
| `list[].status` | string | 结果：`SUCCESS` / `FAILED` / `UNKNOWN` |
| `list[].status_label` | string | 结果显示文本 |
| `list[].ip` | string | 客户端 IP |
| `list[].udid` | string | 设备码 |
| `list[].device_type` | string | 设备类型 |
| `list[].action_key` | string | 动作键 |
| `list[].fail_reason` | string | 失败原因 |
| `page` | int32 | 当前页码 |
| `page_size` | int32 | 每页条数 |
| `has_more` | bool | 是否还有更多 |

```json
{
  "code": 0,
  "msg": "ok",
  "data": {
    "list": [
      {
        "event_id": 10001,
        "actor_id": "10",
        "actor_account": "agent001",
        "event_time_ms": 1734090000000,
        "status": "SUCCESS",
        "status_label": "成功",
        "ip": "1.2.3.4",
        "udid": "abc-123",
        "device_type": "PC",
        "action_key": "agent.login",
        "fail_reason": ""
      }
    ],
    "page": 1,
    "page_size": 20,
    "has_more": false
  }
}
```

---

### POST /agent/audit/op/list

查询操作审计日志列表（来自 Log Center）。

**请求**

| 字段 | 位置 | 必填 | 类型 | 说明 |
| --- | --- | --- | --- | --- |
| `page` | json | 否 | int32 | 页码，从 1 起，默认 1 |
| `page_size` | json | 否 | int32 | 每页条数，默认 20，最大 100 |
| `time_start` | json | 否 | int64 | 开始时间，Unix 秒 |
| `time_end` | json | 否 | int64 | 结束时间，Unix 秒 |
| `status` | json | 否 | string | 结果过滤：`SUCCESS` / `FAILED` / `UNKNOWN`，空为不限 |
| `action_key` | json | 否 | string | 动作键过滤，空为不限 |
| `actor_account` | json | 否 | string | 操作账号搜索，空则默认当前登录账号 |
| `target_id` | json | 否 | string | 操作目标 ID 搜索，空为不限 |

**响应**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `list[].event_id` | int64 | 事件 ID |
| `list[].actor_id` | string | 操作人 ID |
| `list[].actor_account` | string | 操作人账号 |
| `list[].event_time_ms` | int64 | 事件时间，Unix 毫秒 |
| `list[].status` | string | 结果：`SUCCESS` / `FAILED` / `UNKNOWN` |
| `list[].status_label` | string | 结果显示文本 |
| `list[].ip` | string | 客户端 IP |
| `list[].action_key` | string | 动作键 |
| `list[].target_type` | string | 操作目标类型 |
| `list[].target_id` | string | 操作目标 ID |
| `list[].before_snapshot` | string | 变更前快照（JSON 字符串） |
| `list[].after_snapshot` | string | 变更后快照（JSON 字符串） |
| `list[].change_description` | string | 变更描述 |
| `list[].fail_reason` | string | 失败原因 |
| `list[].duration_ms` | int64 | 耗时，毫秒 |
| `page` | int32 | 当前页码 |
| `page_size` | int32 | 每页条数 |
| `has_more` | bool | 是否还有更多 |

```json
{
  "code": 0,
  "msg": "ok",
  "data": {
    "list": [
      {
        "event_id": 20001,
        "actor_id": "10",
        "actor_account": "agent001",
        "event_time_ms": 1734090000000,
        "status": "SUCCESS",
        "status_label": "成功",
        "ip": "1.2.3.4",
        "action_key": "agent.update_status",
        "target_type": "agent",
        "target_id": "11",
        "before_snapshot": "{\"status\":1}",
        "after_snapshot": "{\"status\":2}",
        "change_description": "状态从正常改为冻结",
        "fail_reason": "",
        "duration_ms": 12
      }
    ],
    "page": 1,
    "page_size": 20,
    "has_more": false
  }
}
```

---

### GET /agent/audit/op/action-keys

获取操作日志可用的动作键选项列表，用于前端过滤下拉。

**请求**

无请求参数。

**响应**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `list[].key` | string | 动作键，用于过滤查询的 `action_key` 字段 |
| `list[].value` | string | 显示名称 |

```json
{
  "code": 0,
  "msg": "ok",
  "data": {
    "list": [
      { "key": "agent.login", "value": "登录" },
      { "key": "agent.update_status", "value": "修改状态" }
    ]
  }
}
```

---

## 会员管理

### POST /member/create

在当前代理名下创建新会员。

**请求**

| 字段 | 位置 | 必填 | 类型 | 说明 |
| --- | --- | --- | --- | --- |
| `account` | json | 是 | string | 会员登录账号，4-20位 |
| `password` | json | 是 | string | 初始密码，8-32位 |
| `nickname` | json | 否 | string | 昵称，不填时使用账号 |
| `remark` | json | 否 | string | 运营备注，最多200个字符 |

**响应**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | int64 | 会员 ID |
| `code` | string | 12 位会员对外编号 |
| `member_global_id` | string | 会员全局唯一标识 |

```json
{
  "code": 0,
  "msg": "ok",
  "data": {
    "id": 1001,
    "code": "100000000001",
    "member_global_id": "uuid-xxx"
  }
}
```

---

### POST /member/list

分页查询当前代理名下的会员列表。

**请求**

| 字段 | 位置 | 必填 | 类型 | 说明 |
| --- | --- | --- | --- | --- |
| `page` | json | 否 | int32 | 页码，从 1 起，默认 1 |
| `page_size` | json | 否 | int32 | 每页条数，默认 20，最大 100 |
| `keyword` | json | 否 | string | 搜索关键字：匹配账号/编号/昵称 |
| `status` | json | 否 | int64 | 账号状态：0不限 1正常 2冻结 3禁用 |
| `agent_id` | json | 否 | int64 | 所属代理 ID，不填则查当前代理下所有 |
| `time_type` | json | 否 | int32 | 时间类型：0不筛 1注册时间 2最后登录 |
| `time_start` | json | 否 | int64 | 时间起始，Unix 毫秒 |
| `time_end` | json | 否 | int64 | 时间结束，Unix 毫秒 |
| `betting_disabled` | json | 否 | bool | 仅查禁止投注 |
| `no_phone` | json | 否 | bool | 仅查未绑定手机 |
| `no_email` | json | 否 | bool | 仅查未绑定邮箱 |
| `deposited` | json | 否 | bool | 仅查有成功充值 |
| `not_deposited` | json | 否 | bool | 仅查无成功充值 |

**响应**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `list[].id` | int64 | 会员 ID |
| `list[].code` | string | 12 位会员编号 |
| `list[].account` | string | 登录账号 |
| `list[].nickname` | string | 昵称 |
| `list[].agent_id` | int64 | 所属代理 ID |
| `list[].agent_account` | string | 所属代理账号 |
| `list[].status` | int64 | 会员状态：1正常 2冻结 3禁用 |
| `list[].chat_disabled` | bool | 是否禁止发言 |
| `list[].betting_disabled` | bool | 是否禁止投注 |
| `list[].withdrawal_disabled` | bool | 是否禁止提款 |
| `list[].register_method` | string | 注册方式 |
| `list[].register_channel` | string | 注册渠道 |
| `list[].created_at` | int64 | 注册时间，Unix 毫秒 |
| `list[].last_login_at` | int64 | 最后登录时间，Unix 毫秒 |
| `list[].last_login_ip` | string | 最后登录 IP |
| `list[].phone` | string | 已脱敏手机号 |
| `list[].email` | string | 已脱敏邮箱 |
| `list[].remark` | string | 运营备注 |
| `total` | int64 | 总条数 |

```json
{
  "code": 0,
  "msg": "ok",
  "data": {
    "list": [
      {
        "id": 1001,
        "code": "100000000001",
        "account": "mem001",
        "nickname": "小明",
        "agent_id": 10,
        "agent_account": "sub001",
        "status": 1,
        "chat_disabled": false,
        "betting_disabled": false,
        "withdrawal_disabled": false,
        "register_method": "account",
        "register_channel": "web",
        "created_at": 1700000000000,
        "last_login_at": 1734090000000,
        "last_login_ip": "1.2.3.4",
        "phone": "138****8000",
        "email": "",
        "remark": ""
      }
    ],
    "total": 1
  }
}
```

---

### GET /member/detail

获取指定会员的详细信息。

**请求**

| 字段 | 位置 | 必填 | 类型 | 说明 |
| --- | --- | --- | --- | --- |
| `id` | query | 是 | int64 | 会员 ID |

**响应**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | int64 | 会员 ID |
| `code` | string | 12 位会员编号 |
| `account` | string | 登录账号 |
| `nickname` | string | 昵称 |
| `agent_id` | int64 | 所属代理 ID |
| `agent_account` | string | 所属代理账号 |
| `agent_line_code` | string | 所属代理线路编码 |
| `status` | int64 | 会员状态：1正常 2冻结 3禁用 |
| `chat_disabled` | bool | 是否禁止发言 |
| `betting_disabled` | bool | 是否禁止投注 |
| `withdrawal_disabled` | bool | 是否禁止提款 |
| `register_method` | string | 注册方式 |
| `register_channel` | string | 注册渠道 |
| `created_at` | int64 | 注册时间，Unix 毫秒 |
| `register_ip` | string | 注册 IP |
| `register_device_code` | string | 注册设备码 |
| `register_domain` | string | 注册域名 |
| `last_login_at` | int64 | 最后登录时间，Unix 毫秒 |
| `last_login_ip` | string | 最后登录 IP |
| `inviter_member_id` | int64 | 邀请人会员 ID |
| `remark` | string | 运营备注 |
| `gender` | int64 | 性别：0未设置 1男 2女 3保密 |
| `birthday` | string | 生日 YYYY-MM-DD |
| `region_code` | string | 国家/地区编码 |

```json
{
  "code": 0,
  "msg": "ok",
  "data": {
    "id": 1001,
    "code": "100000000001",
    "account": "mem001",
    "nickname": "小明",
    "agent_id": 10,
    "agent_account": "sub001",
    "agent_line_code": "A001",
    "status": 1,
    "chat_disabled": false,
    "betting_disabled": false,
    "withdrawal_disabled": false,
    "register_method": "account",
    "register_channel": "web",
    "created_at": 1700000000000,
    "register_ip": "1.2.3.4",
    "register_device_code": "",
    "register_domain": "example.com",
    "last_login_at": 1734090000000,
    "last_login_ip": "1.2.3.4",
    "inviter_member_id": 0,
    "remark": "",
    "gender": 0,
    "birthday": "",
    "region_code": ""
  }
}
```

---

### POST /member/update/status

修改指定会员的账号状态。

**请求**

| 字段 | 位置 | 必填 | 类型 | 说明 |
| --- | --- | --- | --- | --- |
| `member_id` | json | 是 | int64 | 目标会员 ID |
| `status` | json | 是 | int64 | 新状态：1正常 2冻结 3禁用 |

**响应**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `result` | string | 操作结果信息 |

```json
{ "code": 0, "msg": "ok", "data": { "result": "ok" } }
```

---

### POST /member/update/remark

修改指定会员的运营备注。

**请求**

| 字段 | 位置 | 必填 | 类型 | 说明 |
| --- | --- | --- | --- | --- |
| `member_id` | json | 是 | int64 | 目标会员 ID |
| `remark` | json | 是 | string | 备注内容 |

**响应**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `result` | string | 操作结果信息 |

```json
{ "code": 0, "msg": "ok", "data": { "result": "ok" } }
```

---

### POST /member/update/contact

修改指定会员的联系资料（昵称/手机/邮箱等），修改手机或邮箱时需传验证码凭证。

**请求**

| 字段 | 位置 | 必填 | 类型 | 说明 |
| --- | --- | --- | --- | --- |
| `member_id` | json | 是 | int64 | 目标会员 ID |
| `avatar_id` | json | 否 | int64 | 头像 ID |
| `avatar_frame_id` | json | 否 | int64 | 头像框 ID |
| `nickname` | json | 否 | string | 昵称 |
| `real_name` | json | 否 | string | 真实姓名 |
| `phone` | json | 否 | string | 手机号 |
| `email` | json | 否 | string | 邮箱 |
| `phone_verification.record_id` | json | 否 | int64 | 手机号验证码记录 ID，修改手机号时必填 |
| `phone_verification.verification_code` | json | 否 | string | 六位数字验证码，修改手机号时必填 |
| `email_verification.record_id` | json | 否 | int64 | 邮箱验证码记录 ID，修改邮箱时必填 |
| `email_verification.verification_code` | json | 否 | string | 六位数字验证码，修改邮箱时必填 |

**响应**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `result` | string | 操作结果信息 |

```json
{ "code": 0, "msg": "ok", "data": { "result": "ok" } }
```

---

### POST /member/update/switch

修改指定会员的功能开关（发言/投注/提款）。

**请求**

| 字段 | 位置 | 必填 | 类型 | 说明 |
| --- | --- | --- | --- | --- |
| `member_id` | json | 是 | int64 | 目标会员 ID |
| `switch_type` | json | 是 | int32 | 开关类型：1发言 2投注 3提款 |
| `disabled` | json | 是 | bool | true=禁用 false=启用 |

**响应**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `result` | string | 操作结果信息 |

```json
{ "code": 0, "msg": "ok", "data": { "result": "ok" } }
```

---

### POST /member/contact/binding-codes/send

向会员发送联系方式绑定验证码（短信或邮件）。

**请求**

| 字段 | 位置 | 必填 | 类型 | 说明 |
| --- | --- | --- | --- | --- |
| `member_id` | json | 是 | int64 | 目标会员 ID |
| `channel` | json | 是 | int32 | 发送渠道：1手机短信 2邮件 |
| `target` | json | 是 | string | 新手机号或新邮箱，手机号需含国际区号 |

**响应**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `record_id` | int64 | 验证码记录 ID，提交修改联系方式时作为 `phone_verification.record_id` 或 `email_verification.record_id` |
| `expires_at` | int64 | 过期时间，Unix 毫秒 |

```json
{
  "code": 0,
  "msg": "ok",
  "data": {
    "record_id": 9001,
    "expires_at": 1734090300000
  }
}
```

---

### POST /member/deposit-record/list

查询当前代理名下会员的存款记录，仅返回终态订单。

**请求**

| 字段 | 位置 | 必填 | 类型 | 说明 |
| --- | --- | --- | --- | --- |
| `page` | json | 否 | int32 | 页码，从 1 起，默认 1 |
| `page_size` | json | 否 | int32 | 每页条数，默认 20，最大 100 |
| `member_id` | json | 否 | int64 | 指定会员 ID，0 不限 |
| `member_account` | json | 否 | string | 会员账号精确匹配，空不限 |
| `deposit_type` | json | 否 | int32 | 存款方式：0不限 1加密货币 2人工入账 3第三方代收 |
| `time_start` | json | 否 | int64 | 存款时间起始，Unix 秒 |
| `time_end` | json | 否 | int64 | 存款时间结束，Unix 秒 |
| `order_no` | json | 否 | string | 订单号精确匹配，空不限 |
| `third_party_order_no` | json | 否 | string | 三方订单号精确匹配，空不限 |
| `agent_id` | json | 否 | int64 | 代理 ID，0 不限 |
| `statuses` | json | 否 | []int32 | 订单状态列表，只接受终态值：4通过 5拒绝 6支付成功 7支付失败 8支付拒绝；空则返回全部终态 |

**响应**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `list[].id` | int64 | 订单 ID |
| `list[].order_no` | string | 订单号 |
| `list[].member_id` | int64 | 会员 ID |
| `list[].member_account` | string | 会员账号 |
| `list[].member_code` | string | 会员编号 |
| `list[].deposit_type` | int32 | 存款方式：1加密货币 2人工入账 3第三方代收 |
| `list[].deposit_currency` | string | 存款货币 |
| `list[].deposit_amount` | int64 | 存款金额，最小货币单位 |
| `list[].fee_amount` | int64 | 手续费，最小货币单位 |
| `list[].received_amount` | int64 | 到账金额，最小货币单位 |
| `list[].actual_received_amount` | int64 | 实际到账金额（到账金额-手续费），最小货币单位 |
| `list[].bonus_amount` | int64 | 奖励金额，最小货币单位 |
| `list[].status` | int32 | 订单状态：4通过 5拒绝 6支付成功 7支付失败 8支付拒绝 |
| `list[].create_at` | int64 | 存款时间，Unix 秒 |
| `list[].audited_at` | int64 | 最终审核时间，Unix 秒，0 表示无 |
| `list[].third_party_order_no` | string | 三方订单号，无则空串 |
| `total` | int64 | 总条数 |

```json
{
  "code": 0,
  "msg": "ok",
  "data": {
    "list": [
      {
        "id": 5001,
        "order_no": "DEP202412160001",
        "member_id": 1001,
        "member_account": "mem001",
        "member_code": "100000000001",
        "deposit_type": 2,
        "deposit_currency": "USDT",
        "deposit_amount": 10000000,
        "fee_amount": 0,
        "received_amount": 10000000,
        "actual_received_amount": 10000000,
        "bonus_amount": 0,
        "status": 4,
        "create_at": 1734090000,
        "audited_at": 1734090300,
        "third_party_order_no": ""
      }
    ],
    "total": 1
  }
}
```

---

## 基础

### GET /ping

健康检查，无需鉴权。

**请求**

无请求参数。

**响应**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `message` | string | 固定返回 `pong` |

```json
{ "code": 0, "msg": "ok", "data": { "message": "pong" } }
```
