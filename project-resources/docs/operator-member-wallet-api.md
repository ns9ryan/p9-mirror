# 会员钱包资金流水查询

## 1. 接口基本信息

| 项目 | 说明 |
|---|---|
| 接口名称 | 会员钱包资金流水列表 |
| 请求方式 | GET |
| 请求地址 | `/member/wallet/ledger/list` |
| 所属模块 | 会员钱包 |
| 认证方式 | 分站后台 JWT |
| 权限校验 | 需要通过 Authority 权限校验 |

### 接口说明

查询当前分站下会员钱包的资金流水，支持按会员对外编号、余额类型、业务类型、业务操作、业务单号、钱包操作标识及时间范围筛选。

支持两种主要使用场景：

1. 会员详情页面：查询指定会员的资金流水。
2. 业务订单页面：根据提现订单、任务订单等业务单号查询关联资金流水。

本接口统一提供列表查询，不单独提供资金流水详情接口。

**数据隔离：** 分站身份由服务端 JWT 上下文获取，后端根据可信的 operator 身份限制数据范围。前端不需要也不允许通过提交 operator_code 指定查询范围。

---

## 2. 请求参数

请求参数均通过 GET Query String 传递。

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| member_code | string | 否 | 会员对外编号，精确匹配；不传表示不限制会员 |
| balance_type | int64 | 否 | 余额类型，0或不传表示不限制 |
| business_type | int64 | 否 | 一级业务类型，0或不传表示不限制 |
| business_action | int64 | 否 | 具体资金操作类型，0或不传表示不限制 |
| business_no | string | 否 | 原始业务单号，精确匹配 |
| operation_id | string | 否 | 钱包操作唯一标识，UUID |
| start_at | int64 | 否 | 开始时间，Unix毫秒时间戳，包含 |
| end_at | int64 | 否 | 结束时间，Unix毫秒时间戳，不包含 |
| sort_by | int32 | 否 | 排序字段，默认0 |
| sort_order | int32 | 否 | 排序方向，默认0 |
| page | int64 | 是 | 当前页码，从1开始 |
| page_size | int64 | 是 | 每页数量，1-100 |

### 参数校验规则

1. `balance_type`、`business_type`、`business_action` 不允许为负数；`member_code` 按当前厅会员对外编号精确查询。
2. `business_action` 必须属于指定的 `business_type`，指定操作类型时必须同时指定业务类型。
3. `business_no` 不为空时，必须同时指定 `business_type`。
4. `operation_id` 必须是有效的非空 UUID。
5. `start_at` 和 `end_at` 均为可选参数，同时传入时必须满足 `start_at < end_at`。
6. `page` 必须大于等于1。
7. `page_size` 必须在1-100之间。

---

## 3. 枚举说明

### 3.1 余额类型（balance_type）

| 值 | 名称 | 说明 |
|---|---|---|
| 0 | ALL | 不限制 |
| 1 | AVAILABLE | 可用余额 |
| 2 | FROZEN | 冻结余额 |
| 3 | UNSETTLED | 游戏未结算余额 |

### 3.2 业务类型（business_type）

| 值 | 名称 | 说明 |
|---|---|---|
| 0 | ALL | 不限制 |
| 1 | DEPOSIT | 存款 |
| 2 | WITHDRAW | 提现 |
| 3 | GAME | 游戏 |
| 4 | ACTIVITY | 活动 |
| 5 | TASK | 任务 |
| 6 | COMMISSION | 佣金 |
| 7 | SYSTEM_REWARD | 系统奖励 |

### 3.3 业务操作类型（business_action）

具体操作类型按所属业务类型分段编码。

**存款（business_type = 1）**

| 值 | 名称 | 说明 |
|---|---|---|
| 1001 | DEPOSIT_CREDIT | 存款本金入账 |
| 1002 | DEPOSIT_BONUS | 存款赠送入账 |

**提现（business_type = 2）**

| 值 | 名称 | 说明 |
|---|---|---|
| 2001 | WITHDRAWAL_FREEZE | 提现冻结 |
| 2002 | WITHDRAWAL_PAYOUT | 提现出款 |
| 2003 | WITHDRAWAL_UNFREEZE | 提现解冻退回 |

**游戏（business_type = 3）**

| 值 | 名称 | 说明 |
|---|---|---|
| 3001 | GAME_BET | 游戏下注 |
| 3002 | GAME_SETTLEMENT | 游戏结算 |
| 3003 | GAME_BET_CANCEL | 下注取消 |
| 3004 | GAME_TIP | 游戏消费打赏 |
| 3005 | GAME_REBATE | 游戏返水/返利 |
| 3006 | GAME_SETTLEMENT_ROLLBACK | 结算后回滚 |

**活动（business_type = 4）**

| 值 | 名称 | 说明 |
|---|---|---|
| 4001 | ACTIVITY_REWARD | 活动奖励入账 |

**任务（business_type = 5）**

| 值 | 名称 | 说明 |
|---|---|---|
| 5001 | TASK_REWARD | 任务奖励入账 |

**佣金（business_type = 6）**

| 值 | 名称 | 说明 |
|---|---|---|
| 6001 | COMMISSION_CREDIT | 全民代理佣金入账 |

**系统奖励（business_type = 7）**

| 值 | 名称 | 说明 |
|---|---|---|
| 7001 | FEEDBACK_REWARD | 有奖反馈奖励入账 |
| 7002 | VIP_REWARD | VIP奖励入账 |

以上为当前 Wallet RPC 已定义的枚举，新增业务操作类型时需要同步维护枚举定义及接口文档。

### 3.4 排序字段（sort_by）

| 值 | 名称 | 说明 |
|---|---|---|
| 0 | CREATED_AT | 按流水创建时间排序 |
| 1 | CHANGE_AMOUNT | 按资金变动金额排序 |

### 3.5 排序方向（sort_order）

| 值 | 名称 | 说明 |
|---|---|---|
| 0 | DEFAULT | 默认降序 |
| 1 | ASC | 升序 |
| 2 | DESC | 降序 |

默认排序为 `created_at DESC`。

排序规则：

- 按创建时间排序：主排序字段为 `created_at`，相同时间按流水数据库ID降序。
- 按变动金额排序：主排序字段为 `change_amount`，相同金额按 `created_at DESC`，再按流水数据库ID降序。

次级排序用于保证分页结果稳定。

---

## 4. 响应参数

成功时返回：

| 参数 | 类型 | 说明 |
|---|---|---|
| total | int64 | 符合筛选条件的流水总数 |
| list | array | 当前页资金流水列表 |

### 4.1 资金流水记录（list）

| 参数 | 类型 | 说明 |
|---|---|---|
| global_id | string | 流水全局唯一标识，UUID |
| operator_code | string | 所属厅业务编码 |
| wallet_id | int64 | 所属钱包数据库ID |
| member_id | int64 | CRM会员数据库主键，保留内部会员标识 |
| member_code | string | 会员对外编号，由 CRM 查询补充 |
| balance_type | int64 | 余额类型 |
| change_amount | int64 | 变动金额，正数增加，负数减少 |
| balance_before | int64 | 变动前余额 |
| balance_after | int64 | 变动后余额 |
| operation_id | string | 钱包操作唯一标识，UUID |
| business_type | int64 | 一级业务类型 |
| business_action | int64 | 具体资金操作类型 |
| business_no | string | 原始业务单号 |
| created_at | int64 | 流水创建时间，Unix毫秒时间戳 |

### 金额说明

`change_amount`、`balance_before`、`balance_after` 使用钱包余额的存储单位，即对应币种的最小单位。

当前接口不返回 `currency_code`，展示金额时需要结合会员或钱包已有的币种信息进行格式化。

---

## 5. 查询规则

### 5.1 查询指定会员流水

传入 `member_code`，Admin API 先调用 CRM `GetBasicInfo`，按当前厅的会员对外编号查询对应 `member_id`，再调用 Wallet `ListLedgers` 查询该会员钱包的资金流水。`member_code` 使用精确匹配。

如果当前厅不存在该会员编号，CRM 查询失败，接口返回错误；如果会员存在但尚未创建钱包，Wallet 返回空列表，不返回 NotFound 错误。

响应仍保留 CRM 内部 `member_id`，同时返回会员对外编号 `member_code`。

未传入 `member_code` 时，不限制会员，查询当前分站范围内符合其他条件的流水。Admin API 会先查询 Wallet 当前页流水，再收集当前页去重后的 `member_id`，调用 CRM `BatchGetMemberCodes` 批量补充会员编号，并按 `member_id` 映射，不依赖 CRM 返回顺序。若 CRM 未返回某个会员编号映射，仍保留对应流水，`member_code` 为空。

### 5.2 根据业务订单查询流水

通过 `business_type` 和 `business_no` 组合查询。

例如：

- 提现订单：`business_type = 2`
- 任务订单：`business_type = 5`

`business_no` 使用精确匹配。

同一个业务订单可能产生多条资金流水，因此查询结果为列表，不保证只有一条记录。

### 5.3 时间范围

时间范围采用左闭右开：

`created_at >= start_at AND created_at < end_at`

- 开始时间包含。
- 结束时间不包含。

可以只传开始时间或只传结束时间，也可以同时传入。

### 5.4 排序与分页

- 页码从1开始。
- 每页数量为1-100。
- 总数不受当前分页影响，表示符合全部筛选条件的记录数量。
- 未指定排序时，默认按创建时间倒序。

---

## 6. 请求示例

### 6.1 查询当前分站全部会员流水

```http
GET /member/wallet/ledger/list?page=1&page_size=20
```

### 6.2 查询指定会员流水

```http
GET /member/wallet/ledger/list?member_code=100000010001&page=1&page_size=20
```

### 6.3 查询提现订单流水

```http
GET /member/wallet/ledger/list?business_type=2&business_no=WD202612020001&page=1&page_size=20
```

### 6.4 查询任务订单流水

```http
GET /member/wallet/ledger/list?business_type=5&business_no=TASK202612020001&page=1&page_size=20
```

### 6.5 查询指定提现订单的冻结流水

```http
GET /member/wallet/ledger/list?business_type=2&business_action=2001&business_no=WD202612020001&page=1&page_size=20
```

### 6.6 按时间范围查询

```http
GET /member/wallet/ledger/list?start_at=1796169600000&end_at=1796256000000&page=1&page_size=20
```

### 6.7 按变动金额升序查询

```http
GET /member/wallet/ledger/list?sort_by=1&sort_order=1&page=1&page_size=20
```

---

## 7. 响应示例

```json
{
  "total": 1,
  "list": [
    {
      "global_id": "11111111-1111-4111-8111-111111111111",
      "operator_code": "OP_DEMO",
      "wallet_id": 10001,
      "member_id": 20001,
      "member_code": "100000010001",
      "balance_type": 1,
      "change_amount": 5000,
      "balance_before": 10000,
      "balance_after": 15000,
      "operation_id": "22222222-2222-4222-8222-222222222222",
      "business_type": 1,
      "business_action": 1001,
      "business_no": "DP202612020001",
      "created_at": 1796169600000
    }
  ]
}
```

无符合条件的记录时：

```json
{
  "total": 0,
  "list": []
}
```

---

## 8. 注意事项

1. 请求使用 `member_code` 筛选会员，响应中的 `member_id` 是 CRM 内部会员 ID，`member_code` 是会员对外编号。
2. 不要从前端传入 `operator_code`，数据范围由服务端认证上下文确定。
3. `wallet_id` 是数据库内部钱包ID，`global_id` 是流水全局唯一标识，两者用途不同。
4. `operation_id` 标识一次钱包资金操作；同一次操作可能产生多条流水。
5. 业务订单查询必须同时指定 `business_type` 和 `business_no`。
6. 资金流水为只追加的数据记录，不提供修改和删除接口。
7. 本接口只提供列表查询，不提供单条流水详情查询。
