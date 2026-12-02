# 官方通知接口文档

总站可以发通知、查发送记录；分站管理员可以查通知、看详情、标记已读、全部已读、清空和接收实时提醒。

## 一、请求地址和登录身份

| 使用位置 | 当前线上测试地址 | 登录身份 |
| --- | --- | --- |
| 总站选择接收分站 | `http://192.168.10.220:18002` | 总站管理员 Token |
| 总站发送通知、查发送记录 | `http://192.168.10.220:18004` | 总站管理员 Token |
| node01 分站查通知、已读、清空 | `http://192.168.10.220:38004` | 目标分站管理员 Token |
| node01 分站实时提醒 | `ws://192.168.10.220:38004` | 先调用会话接口取得 Cookie |

下文已写完整地址，换环境时只替换地址。分站示例使用 node01；其他节点使用各自的消息 API 地址。

`<总站管理员Token>` 和 `<目标分站管理员Token>` 要替换成实际登录得到的访问 Token，去掉尖括号，保留前面的 `Bearer `。账号还需要有对应接口权限。

JSON 请求在 Apifox / Postman 选择 **Body → raw / JSON**；写明“不传 Body”的接口选 **none**。GET 参数放 URL 的 `?` 后面。

文中的分站 `63 / OP_617E72 / hao2` 是这次 node01 测试确认的分站，其他环境请用列表查到的实际 ID。通知 ID、响应中的数量和时间是示例，以接口返回为准。

## 二、接口一览

| 做什么 | 方法 | 完整地址 | 请求参数 |
| --- | --- | --- | --- |
| 选择接收分站 | GET | `http://192.168.10.220:18002/admin/operator/list` | Query，见第三节 |
| 创建通知（立即、定时共用） | POST | `http://192.168.10.220:18004/admin/notice/create` | JSON，见第四节 |
| 总站发送记录 | POST | `http://192.168.10.220:18004/admin/notice/list` | JSON，见第五节 |
| 分站收件列表 | POST | `http://192.168.10.220:38004/admin/notice/list` | JSON，见第六节 |
| 分站通知详情 | GET | `http://192.168.10.220:38004/admin/notice/detail` | Query：`id` |
| 单条已读 | POST | `http://192.168.10.220:38004/admin/notice/read` | JSON：`id` |
| 当前管理员未读数 | GET | `http://192.168.10.220:38004/admin/notice/unread` | 无 |
| 全部已读 | POST | `http://192.168.10.220:38004/admin/notice/read-all` | 无 |
| 清空当前账号通知 | POST | `http://192.168.10.220:38004/admin/notice/clear` | 无 |
| 建立 WS 会话 | POST | `http://192.168.10.220:38004/admin/notice/session` | 无，带分站 Token |
| 连接通知 WS | WebSocket | `ws://192.168.10.220:38004/admin/notice/ws` | 带会话 Cookie |

HTTP 成功返回 `code: 0`，业务数据在 `data`，`msg` 为提示信息。失败返回对应错误码和 `msg`，见第十一节。

## 三、查询接收分站（复用原有接口）

**用在发送页面的分站选择框。返回的是分站资料，不是消息记录。**

### 3.1 请求地址、请求头和参数

```http
GET http://192.168.10.220:18002/admin/operator/list?page=1&page_size=100
Authorization: Bearer <总站管理员Token>
```

**Body：不传。** 全部 Query 参数：

| 参数 | 必填 | 填什么 | 用途 |
| --- | --- | --- | --- |
| `page` | 是 | 正整数，例如 `1` | 查询第几页，从 1 开始 |
| `page_size` | 是 | 1～100，例如 `100` | 每页返回多少个分站 |
| `keyword` | 否 | 分站编码或名称，最多 100 字 | 搜索分站；不搜索就省略 |
| `creation_status` | 否 | `1` 草稿；`2` 已完成 | 按分站创建状态筛选 |
| `publish_status` | 否 | `1` 未发布；`2` 发布中；`3` 已发布；`4` 发布失败 | 按分站发布状态筛选 |
| `status` | 否 | `1` 正常；`2` 暂停；`3` 关闭 | 按分站当前状态筛选 |

例如，搜索“hao”，只看已完成、已发布且正常的分站：

```http
GET http://192.168.10.220:18002/admin/operator/list?page=1&page_size=100&keyword=hao&creation_status=2&publish_status=3&status=1
Authorization: Bearer <总站管理员Token>
```

不筛选的字段直接省略，不用填 `0`。多个筛选条件同时传时，返回同时满足条件的分站。

### 3.2 成功返回

以下展示一条完整分站记录；可选字段没有值时可能不返回。

```json
{
  "code": 0,
  "data": {
    "list": [
      {
        "id": 63,
        "code": "OP_617E72",
        "name": "hao2",
        "timezone_code": "Asia/Shanghai",
        "settlement_currency_code": "CNY",
        "creation_status": 2,
        "publish_status": 3,
        "status": 1,
        "remark": "测试分站",
        "published_at": 1795578000000,
        "created_at": 1795577000000,
        "updated_at": 1795578000000
      }
    ],
    "total": 1
  },
  "msg": "ok"
}
```

| 返回字段 | 是什么，前端怎么用 |
| --- | --- |
| `data.list` | 当前页的分站数组，用于生成选择框选项 |
| `data.total` | 满足条件的分站总数；还没取完就增加 `page` 继续查询 |
| `list[].id` | 数字分站 ID；选中后放进创建通知的 `receivers.operator_ids` |
| `list[].code` | 分站业务编码，例如 `OP_617E72`，用于展示 |
| `list[].name` | 分站名称，选择框显示这个名称 |
| `list[].timezone_code` | 分站时区，例如 `Asia/Shanghai` |
| `list[].settlement_currency_code` | 分站结算币种，例如 `CNY` |
| `list[].creation_status` | 分站创建状态：1 草稿；2 已完成 |
| `list[].publish_status` | 分站发布状态：1 未发布；2 发布中；3 已发布；4 发布失败 |
| `list[].status` | 分站状态：1 正常；2 暂停；3 关闭 |
| `list[].remark` | 可选，内部备注 |
| `list[].published_at` | 可选，首次发布成功时间，毫秒时间戳 |
| `list[].created_at` | 分站创建时间，毫秒时间戳 |
| `list[].updated_at` | 分站资料更新时间，毫秒时间戳 |

例如用户选择“hao2”，发送通知时填 `"operator_ids": [63]`，不填编码，也不填管理员 ID。这个列表不返回节点分组或在线状态。

## 四、创建通知

**立即发送、多语言、多分站和定时发送都调用同一个接口。一次请求创建一条通知。**

以下创建示例统一使用：

```http
POST http://192.168.10.220:18004/admin/notice/create
Authorization: Bearer <总站管理员Token>
Content-Type: application/json
```

**Query：不传。Body：JSON。** 每个例子都是一份完整 Body；响应是格式示例，不代表已经执行发送。

**4.1～4.8 共用下面的请求参数表和成功返回字段表。** 多语言、多分站、定时发送等用法不会增加新的请求或成功返回字段；后面的示例只说明该场景怎么填、返回值代表什么，不重复列字段表。失败时只返回 `code`、`msg`，具体错误见对应示例和第十一节。

### 4.1 发一条中文通知给一个分站

接收分站为 `63`，立即发送，不过期。

```json
{
  "request_no": "notice_demo_001",
  "type": "official",
  "receivers": {
    "is_all": false,
    "operator_ids": [
      63
    ]
  },
  "titles": [
    {
      "language_code": "zh-CN",
      "text": "测试通知"
    }
  ],
  "contents": [
    {
      "language_code": "zh-CN",
      "text": "这是一条总站发送给分站的测试通知。"
    }
  ],
  "scheduled_at": 0,
  "expires_at": 0
}
```

成功返回：

```json
{
  "code": 0,
  "data": {
    "message_id": 101,
    "receiver_count": 1,
    "is_duplicate": false
  },
  "msg": "ok"
}
```

#### 创建接口统一返回字段（4.1～4.8 共用）

| 返回字段 | 类型 | 是什么 |
| --- | --- | --- |
| `code` | int | 成功为 `0`；失败为对应错误码，例如 `400`、`409` |
| `data` | object | 创建成功后的结果对象，包含下面三个字段；失败时不返回 |
| `data.message_id` | int64 | 后端生成的总站通知 ID；本例为 `101` |
| `data.receiver_count` | int64 | 实际接收分站数；本例发给一个分站，所以是 `1` |
| `data.is_duplicate` | bool | `false` 新建成功；`true` 表示这次返回之前同一请求的结果 |
| `msg` | string | 本次结果提示；成功示例为 `ok`，失败时说明原因 |

**这表示总站已保存通知。是否送达要看第五节发送记录，管理员是否已读要看分站接口。**

#### 创建接口统一请求参数（4.1～4.8 共用）

| 参数 | 必填 | 填什么 |
| --- | --- | --- |
| `request_no` | 是 | 本次提交的唯一编号；1～64 位字母、数字、下划线或短横线。新通知用新编号，同一次请求重试用原编号 |
| `type` | 是 | 固定 `"official"`，表示官方通知 |
| `receivers` | 是 | 接收范围对象，包含下面两个字段 |
| `receivers.is_all` | 是 | `false` 指定分站；`true` 全部分站 |
| `receivers.operator_ids` | 指定分站时必填 | 分站列表的数字 ID 数组，1～10000 个，必须是正整数且不能重复；全部发送时填 `[]` 或省略 |
| `titles` | 是 | 标题数组，1～20 种语言，每种语言一项 |
| `titles[].language_code` | 是 | 标题语言，例如 `"zh-CN"`、`"en"` |
| `titles[].text` | 是 | 该语言的标题，不能全是空白，最多 200 字 |
| `contents` | 是 | 正文数组，语言种类必须与 `titles` 一一对应 |
| `contents[].language_code` | 是 | 正文语言，必须有对应语言的标题 |
| `contents[].text` | 是 | 该语言的正文，不能全是空白，最多 20000 字 |
| `scheduled_at` | 是 | `0` 立即发送；定时发送填晚于当前时间的毫秒时间戳 |
| `expires_at` | 是 | `0` 不过期；需要过期则填晚于发送时间的毫秒时间戳 |

语言编码最长 35 字节，第一段为 2～8 个字母，后面可用短横线连接 1～8 个字母或数字。同一数组不能出现重复语言（忽略大小写）；标题与正文的语言编码要一致。返回数组可能重新排序，展示时按 `language_code` 找对应文字，不靠数组下标配对。正文按文字展示，不直接当成 HTML 插入页面。

### 4.2 同一条通知增加英文标题和正文

**在 `titles` 增加一项英文标题，同时在 `contents` 增加一项英文正文。仍然只创建一条通知。**

```json
{
  "request_no": "notice_demo_002",
  "type": "official",
  "receivers": {
    "is_all": false,
    "operator_ids": [
      63
    ]
  },
  "titles": [
    {
      "language_code": "zh-CN",
      "text": "测试通知"
    },
    {
      "language_code": "en",
      "text": "Test notice"
    }
  ],
  "contents": [
    {
      "language_code": "zh-CN",
      "text": "这是一条总站发送给分站的测试通知。"
    },
    {
      "language_code": "en",
      "text": "This is a test notice."
    }
  ],
  "scheduled_at": 0,
  "expires_at": 0
}
```

成功返回：

```json
{
  "code": 0,
  "data": {
    "message_id": 102,
    "receiver_count": 1,
    "is_duplicate": false
  },
  "msg": "ok"
}
```

`receiver_count: 1` 表示仍只发给一个分站，不会因为两种语言变成两条通知。接口只保存你传来的文字，不会自动翻译。

展示时：
- 中文页面选 `language_code: "zh-CN"` 的标题“测试通知”和正文。
- 英文页面选 `language_code: "en"` 的标题“Test notice”和正文。
- 增加其他语言也按相同方式，标题和正文各增加一项。

### 4.3 同一条通知发给多个分站

下面的 `64` 仅为第二个分站的示例 ID，实际先查分站列表再填写。当前线上先用已部署接收服务的节点下的分站测试。

```json
{
  "request_no": "notice_demo_003",
  "type": "official",
  "receivers": {
    "is_all": false,
    "operator_ids": [
      63,
      64
    ]
  },
  "titles": [
    {
      "language_code": "zh-CN",
      "text": "测试通知"
    }
  ],
  "contents": [
    {
      "language_code": "zh-CN",
      "text": "这是一条总站发送给分站的测试通知。"
    }
  ],
  "scheduled_at": 0,
  "expires_at": 0
}
```

成功返回：

```json
{
  "code": 0,
  "data": {
    "message_id": 103,
    "receiver_count": 2,
    "is_duplicate": false
  },
  "msg": "ok"
}
```

`message_id: 103` 是同一条总站通知，`receiver_count: 2` 表示发给两个分站。每个分站只看到发给自己的这条通知。

### 4.4 发给全部分站

把 `is_all` 改为 `true`，`operator_ids` 填空数组：

```json
{
  "request_no": "notice_demo_004",
  "type": "official",
  "receivers": {
    "is_all": true,
    "operator_ids": []
  },
  "titles": [
    {
      "language_code": "zh-CN",
      "text": "测试通知"
    }
  ],
  "contents": [
    {
      "language_code": "zh-CN",
      "text": "这是一条总站发送给分站的测试通知。"
    }
  ],
  "scheduled_at": 0,
  "expires_at": 0
}
```

假设当前平台有 100 个分站，成功返回：

```json
{
  "code": 0,
  "data": {
    "message_id": 104,
    "receiver_count": 100,
    "is_duplicate": false
  },
  "msg": "ok"
}
```

`receiver_count` 以创建时实际查到的分站数为准，最多 10000。发送范围在创建时确定，之后新建的分站不自动补收这条通知。“全部”不沿用分站选择框里的筛选条件。

### 4.5 发送两条独立通知

**分两次 POST，不能在一个 `titles` 数组里放两条中文标题来代表两条消息。**

第一次：使用本节开头的地址和请求头，Body：

```json
{
  "request_no": "notice_demo_005",
  "type": "official",
  "receivers": {
    "is_all": false,
    "operator_ids": [
      63
    ]
  },
  "titles": [
    {
      "language_code": "zh-CN",
      "text": "第一条通知"
    }
  ],
  "contents": [
    {
      "language_code": "zh-CN",
      "text": "这是第一条独立通知的正文。"
    }
  ],
  "scheduled_at": 0,
  "expires_at": 0
}
```

第一次成功返回：

```json
{
  "code": 0,
  "data": {
    "message_id": 105,
    "receiver_count": 1,
    "is_duplicate": false
  },
  "msg": "ok"
}
```

第二次：仍用相同地址和请求头，换一个 `request_no`，Body：

```json
{
  "request_no": "notice_demo_006",
  "type": "official",
  "receivers": {
    "is_all": false,
    "operator_ids": [
      63
    ]
  },
  "titles": [
    {
      "language_code": "zh-CN",
      "text": "第二条通知"
    }
  ],
  "contents": [
    {
      "language_code": "zh-CN",
      "text": "这是第二条独立通知的正文。"
    }
  ],
  "scheduled_at": 0,
  "expires_at": 0
}
```

第二次成功返回：

```json
{
  "code": 0,
  "data": {
    "message_id": 106,
    "receiver_count": 1,
    "is_duplicate": false
  },
  "msg": "ok"
}
```

这时创建了 `105`、`106` 两个不同的总站通知 ID。送达后，分站列表会有两项，每项各有自己的本地 `id`。要发第三条就再调用一次，当前没有一次提交多条通知的数组参数。

### 4.6 请求超时或重复点击怎么传

例如 4.1 请求超时，**按 4.1 原来的 Body 整份重发**，保持同一登录管理员、`request_no: "notice_demo_001"` 和原内容。

如果第一次已成功保存，重试返回：

```json
{
  "code": 0,
  "data": {
    "message_id": 101,
    "receiver_count": 1,
    "is_duplicate": true
  },
  "msg": "ok"
}
```

`message_id` 还是 `101`，`is_duplicate: true`，不会新增一条消息。若第一次没保存，重试会正常创建，返回 `false`。

如果仍用 `notice_demo_001` 却把标题或其他内容改了，返回 HTTP 409：

```json
{
  "code": 409,
  "msg": "请求编号已使用，请勿更改原请求内容"
}
```

新内容作为新通知提交时，才换新编号。前端可以在开始一次新提交时生成 `crypto.randomUUID()`，并保存这次 Body 供重试；不要每次重试都重新生成编号。

### 4.7 定时发送：明确到日期、时区和毫秒

例如用户选择 **北京时间 2026-12-01 14:05:00 发送**，`scheduled_at` 填 **`1796105100000`**。本例设 **15:05:00 过期**，`expires_at` 填 **`1796108700000`**。

```json
{
  "request_no": "notice_schedule_001",
  "type": "official",
  "receivers": {
    "is_all": false,
    "operator_ids": [
      63
    ]
  },
  "titles": [
    {
      "language_code": "zh-CN",
      "text": "定时通知测试"
    }
  ],
  "contents": [
    {
      "language_code": "zh-CN",
      "text": "这条通知计划在北京时间2026年12月1日14点05分发送。"
    }
  ],
  "scheduled_at": 1796105100000,
  "expires_at": 1796108700000
}
```

使用本节开头的 POST 地址和请求头。成功返回：

```json
{
  "code": 0,
  "data": {
    "message_id": 107,
    "receiver_count": 1,
    "is_duplicate": false
  },
  "msg": "ok"
}
```

**这个响应立即返回，不会等到 14:05 才返回，也不表示已经送达。**

| 时间点 | 应看到什么 |
| --- | --- |
| 创建成功后、14:05 前 | 总站发送记录有 `id: 107`，`status: 1`，表示待发送；分站还看不到这条通知 |
| 14:05 到达后 | 后台开始投递；分站确认保存后，总站的 `sent_count` 增加，全部送达后 `status: 2` |
| 分站保存成功时 | 分站列表能查到通知；已连接的 WS 收到 `notice_created` |
| 15:05 起 | 该通知过期，分站列表、详情、未读数不再包含它；若过期前没送达，总站计为失败 |

`expires_at` 控制有效期，不是第二个发送时间；不需要过期就填 `0`。到点后仍要经过后台扫描和网络投递，可能稍有延迟。

前端生成这个时间戳：

```javascript
// 用户在时间选择器选了北京时间 2026-12-01 14:05:00。
const scheduledAt = new Date('2026-12-01T14:05:00+08:00').getTime();
// scheduledAt = 1796105100000，放到请求的 scheduled_at。

const expiresAt = new Date('2026-12-01T15:05:00+08:00').getTime();
// expiresAt = 1796108700000，放到请求的 expires_at。
```

`+08:00` 表示北京时间，`getTime()` 返回毫秒，不能再除以 1000。其他时区要使用用户选择的实际时区。

示例日期过去后，必须换成未来时间。要快速测试五分钟后发送：

```javascript
const body = {
  request_no: crypto.randomUUID(),
  type: 'official',
  receivers: { is_all: false, operator_ids: [63] },
  titles: [{ language_code: 'zh-CN', text: '五分钟后发送' }],
  contents: [{ language_code: 'zh-CN', text: '验证定时投递。' }],
  scheduled_at: Date.now() + 5 * 60 * 1000,
  expires_at: 0
};
// 将 body 作为创建通知接口的 JSON 请求体；重试继续使用这份 body。
```

创建后的检查方法：调用第五节发送记录接口，在 `list` 中找响应给出的 `message_id`（本例 `107`）。返回中的 `scheduled_at` 应是 `1796105100000`。接口没有按 ID 筛选参数，可按“定时通知测试”搜索。

若首次创建时计划时间已过去，会返回 HTTP 400，例如：

```json
{
  "code": 400,
  "msg": "计划发送时间须晚于当前时间"
}
```

### 4.8 立即发送，但一天后过期

继续用同一个创建接口。下面是完整前端请求体，立即发送，24 小时后不再显示：

```javascript
const body = {
  request_no: crypto.randomUUID(),
  type: 'official',
  receivers: { is_all: false, operator_ids: [63] },
  titles: [{ language_code: 'zh-CN', text: '当天有效通知' }],
  contents: [{ language_code: 'zh-CN', text: '这条通知将在24小时后过期。' }],
  scheduled_at: 0,
  expires_at: Date.now() + 24 * 60 * 60 * 1000
};
```

成功返回示例：

```json
{
  "code": 0,
  "data": {
    "message_id": 108,
    "receiver_count": 1,
    "is_duplicate": false
  },
  "msg": "ok"
}
```

表示总站已创建 ID 为 `108` 的通知，接收分站为一个，本次不是重复提交。到期后分站不再展示，不需要前端再调用删除接口。

## 五、总站查询发送记录

**用在总站“发送记录”页面。查标题、正文、接收分站和送达情况。**

### 5.1 请求地址、请求头和完整参数

```http
POST http://192.168.10.220:18004/admin/notice/list
Authorization: Bearer <总站管理员Token>
Content-Type: application/json
```

**Query：不传。Body：JSON。** 不筛选、查询全部记录：

```json
{
  "page": 1,
  "page_size": 20,
  "search_field": "title",
  "keyword": "",
  "type": "official",
  "status": 0
}
```

| 参数 | 必填 | 填什么 |
| --- | --- | --- |
| `page` | 否 | 页码，从 1 开始；省略或非正数用 1 |
| `page_size` | 否 | 每页数量；省略或非正数用 20，最大 100 |
| `search_field` | 否 | `"title"` 搜标题；`"content"` 搜正文；省略或空串用标题 |
| `keyword` | 否 | 要搜索的文字，最多 200 字；`""` 不筛选；忽略两端空白和大小写，匹配任一种语言 |
| `type` | 否 | `"official"`；省略或空串也查询官方通知 |
| `status` | 否 | `0` 全部；`1` 待发送；`2` 已发送；`3` 发送失败 |

例如按标题搜“测试通知”，同一地址、同一请求头，Body：

```json
{
  "page": 1,
  "page_size": 20,
  "search_field": "title",
  "keyword": "测试通知",
  "type": "official",
  "status": 0
}
```

例如按正文搜“测试”，并只查已发送记录，Body：

```json
{
  "page": 1,
  "page_size": 20,
  "search_field": "content",
  "keyword": "测试",
  "type": "official",
  "status": 2
}
```

标题和正文搜索二选一。正文搜索查完整原文，即使返回摘要被截断也能搜到。

### 5.2 成功返回

```json
{
  "code": 0,
  "data": {
    "list": [
      {
        "id": 101,
        "type": "official",
        "titles": [
          {
            "language_code": "en",
            "text": "Test notice"
          },
          {
            "language_code": "zh-CN",
            "text": "测试通知"
          }
        ],
        "contents": [
          {
            "language_code": "en",
            "text": "This is a test notice."
          },
          {
            "language_code": "zh-CN",
            "text": "这是一条总站发送给分站的测试通知。"
          }
        ],
        "contents_truncated": false,
        "receivers": {
          "is_all": false,
          "count": 1,
          "list": [
            {
              "operator_id": 63,
              "operator_code": "OP_617E72",
              "operator_name": "hao2"
            }
          ],
          "has_more": false
        },
        "delivery": {
          "pending_count": 0,
          "sent_count": 1,
          "failed_count": 0,
          "expired_count": 0
        },
        "status": 2,
        "sender": {
          "id": 1,
          "username": "admin",
          "display_name": "总网超管"
        },
        "created_at": 1795578455709,
        "updated_at": 1795578467282,
        "scheduled_at": 0,
        "expires_at": 0
      }
    ],
    "total": 1
  },
  "msg": "ok"
}
```

| 返回字段 | 是什么，页面怎么用 |
| --- | --- |
| `data.list` | 当前页发送记录，按创建时间、ID 从新到旧排列 |
| `data.total` | 满足当前筛选条件的记录总数，不是当前页条数 |
| `list[].id` | 总站通知 ID，对应创建响应的 `message_id` |
| `list[].type` | `official`，显示“官方通知” |
| `list[].titles` | 各语言完整标题 |
| `titles[].language_code` / `text` | 语言编码 / 该语言的标题文字 |
| `list[].contents` | 各语言正文摘要，每种最多前 200 字 |
| `contents[].language_code` / `text` | 语言编码 / 该语言的正文摘要 |
| `list[].contents_truncated` | `true` 有正文被截断，页面可显示省略号；`false` 未截断 |
| `receivers.is_all` | `true` 创建时选了全部分站；`false` 指定分站 |
| `receivers.count` | 实际接收分站总数 |
| `receivers.list` | 按分站 ID 排列的前 5 个接收分站，用于列表预览 |
| `receivers.list[].operator_id` | 接收分站数字 ID |
| `receivers.list[].operator_code` | 接收分站业务编码 |
| `receivers.list[].operator_name` | 当前分站名称；为空时可显示编码 |
| `receivers.has_more` | `true` 表示接收分站超过预览范围，完整数量看 `count`；当前没有完整名单展开接口 |
| `delivery.pending_count` | 还在等待定时发送、等待回执或重试的分站数 |
| `delivery.sent_count` | 已确认保存通知的分站数，不是管理员已读人数 |
| `delivery.failed_count` | 已失败的分站数，包含过期未送达 |
| `delivery.expired_count` | 失败中因过期未送达的数量，已算在 `failed_count` 里，不要再加一次 |
| `list[].status` | `1` 待发送；`2` 已发送；`3` 发送失败，具体判断见下面 |
| `sender.id` | 创建通知的总站管理员 ID |
| `sender.username` | 当前管理员账号名，可能为空 |
| `sender.display_name` | 当前显示名；为空时依次用账号名、ID 展示 |
| `list[].created_at` | 创建时间，毫秒时间戳 |
| `list[].updated_at` | 通知或投递记录的最近更新时间，毫秒时间戳 |
| `list[].scheduled_at` | 计划发送时间，毫秒；`0` 立即发送 |
| `list[].expires_at` | 有效期截止时间，毫秒；`0` 不过期 |

本例页面可以显示：**“测试通知｜hao2｜已发送 1 / 1”**。

| 记录情况 | 整体 `status` |
| --- | --- |
| 还有接收分站等待处理，包括未来定时、等待回执和重试 | `1` 待发送 |
| 全部接收分站都确认保存成功 | `2` 已发送 |
| 已没有待处理分站，至少有一个失败；异常零接收记录也算失败 | `3` 发送失败 |

部分失败但其他分站仍等待处理时，整体仍为 `1`，同时看四个投递数量。总站列表不返回个人已读状态，也没有完整正文详情接口；正文这里只用于摘要预览。发送进度变化后重新调用本接口刷新。

### 5.3 空列表返回

没有记录或筛选没匹配到记录时：

```json
{
  "code": 0,
  "data": {
    "list": [],
    "total": 0
  },
  "msg": "ok"
}
```

表示查询成功但没有符合条件的数据，不是接口故障。

## 六、分站通知列表

**用在分站管理员的消息列表，只显示该账号尚未清空、没有过期的通知。**

### 6.1 请求地址、请求头和全部参数

```http
POST http://192.168.10.220:38004/admin/notice/list
Authorization: Bearer <目标分站管理员Token>
Content-Type: application/json
```

**Query：不传。Body：JSON。**

```json
{
  "page": 1,
  "page_size": 20
}
```

| 参数 | 必填 | 填什么 |
| --- | --- | --- |
| `page` | 否 | 页码，从 1 开始；省略或非正数用 1 |
| `page_size` | 否 | 每页数量；省略或非正数用 20，最大 100 |

只有这两个参数。分站、管理员身份从 Token 获取，不传 `operator_id`、`operator_code` 或 `user_id`，当前没有关键词或已读筛选参数。

### 6.2 成功返回

```json
{
  "code": 0,
  "data": {
    "list": [
      {
        "id": 11,
        "message_id": 101,
        "type": "official",
        "titles": [
          {
            "language_code": "en",
            "text": "Test notice"
          },
          {
            "language_code": "zh-CN",
            "text": "测试通知"
          }
        ],
        "contents": [],
        "received_at": 1795578460000,
        "expires_at": 0,
        "is_read": false,
        "read_at": 0
      }
    ],
    "total": 1
  },
  "msg": "ok"
}
```

| 返回字段 | 是什么，页面怎么用 |
| --- | --- |
| `data.list` | 当前页消息，按接收时间、ID 从新到旧排列 |
| `data.total` | 当前账号可见消息总数，包含已读和未读 |
| `list[].id` | 分站本地通知 ID，点击详情、单条已读使用它；本例为 `11` |
| `list[].message_id` | 对应总站通知 ID，本例为 `101`；不要用它代替本地 `id` |
| `list[].type` | `official`，官方通知 |
| `list[].titles` | 各语言标题 |
| `titles[].language_code` / `text` | 语言编码 / 标题文字；中文页面选 `zh-CN` 的标题 |
| `list[].contents` | 列表固定是 `[]`，正文到详情接口查 |
| `list[].received_at` | 分站首次保存时间，毫秒 |
| `list[].expires_at` | 过期时间，毫秒；`0` 不过期 |
| `list[].is_read` | 当前账号是否已读，`false` 未读、`true` 已读 |
| `list[].read_at` | 当前账号首次阅读时间，毫秒；`0` 尚未读 |

本例显示“测试通知”，用 `is_read: false` 展示未读样式，点击时把 `id: 11` 传给详情接口。查看列表不会自动已读。

没有可见消息时返回：

```json
{
  "code": 0,
  "data": {
    "list": [],
    "total": 0
  },
  "msg": "ok"
}
```

## 七、分站详情和单条已读

### 7.1 查看一条消息的完整正文

**点击消息标题后调用。查详情不会自动标记已读。**

```http
GET http://192.168.10.220:38004/admin/notice/detail?id=11
Authorization: Bearer <目标分站管理员Token>
```

**Body：不传。Query 参数只有一项：**

| 参数 | 必填 | 填什么 |
| --- | --- | --- |
| `id` | 是 | 正整数，使用分站列表的 `id`，本例为 `11` |

成功返回：

```json
{
  "code": 0,
  "data": {
    "notice": {
      "id": 11,
      "message_id": 101,
      "type": "official",
      "titles": [
        {
          "language_code": "en",
          "text": "Test notice"
        },
        {
          "language_code": "zh-CN",
          "text": "测试通知"
        }
      ],
      "contents": [
        {
          "language_code": "en",
          "text": "This is a test notice."
        },
        {
          "language_code": "zh-CN",
          "text": "这是一条总站发送给分站的测试通知。"
        }
      ],
      "received_at": 1795578460000,
      "expires_at": 0,
      "is_read": false,
      "read_at": 0
    }
  },
  "msg": "ok"
}
```

| 返回字段 | 是什么 |
| --- | --- |
| `data.notice` | 这一条通知的完整信息 |
| `notice.id` | 分站本地通知 ID |
| `notice.message_id` | 对应总站通知 ID |
| `notice.type` | `official`，官方通知 |
| `notice.titles` | 各语言完整标题 |
| `notice.contents` | 各语言完整正文，不是列表摘要 |
| `titles[].language_code` / `text` | 标题语言 / 标题文字 |
| `contents[].language_code` / `text` | 正文语言 / 正文文字 |
| `notice.received_at` | 分站首次保存时间，毫秒 |
| `notice.expires_at` | 过期时间，毫秒；`0` 不过期 |
| `notice.is_read` | 当前账号是否已读 |
| `notice.read_at` | 首次阅读时间，毫秒；`0` 未读 |

中文页面展示“测试通知”和“这是一条总站发送给分站的测试通知。”；英文页面取 `en` 对应的标题和正文。

通知不存在、不属于当前分站、已过期或被当前账号清空时返回 HTTP 404，详见第十一节。

### 7.2 把这一条标记已读

**用户看完详情后调用，只修改当前管理员的状态。**

```http
POST http://192.168.10.220:38004/admin/notice/read
Authorization: Bearer <目标分站管理员Token>
Content-Type: application/json
```

**Query：不传。Body：JSON。**

```json
{
  "id": 11
}
```

| 参数 | 必填 | 填什么 |
| --- | --- | --- |
| `id` | 是 | 分站本地通知 ID，正整数；与详情接口用同一个 ID |

成功返回：

```json
{
  "code": 0,
  "data": {
    "read_at": 1795578520000
  },
  "msg": "ok"
}
```

`data.read_at` 是当前账号首次阅读这条通知的时间，单位毫秒。重复调用仍返回首次时间，不会改成每次点击时间。

前端把这条消息改为 `is_read: true` 并保存返回的 `read_at`，然后调用下一节的未读数接口更新红点。重新查详情时，这两个字段会变为：

```json
{
  "is_read": true,
  "read_at": 1795578520000
}
```

这是详情中的两个字段示意，不是单条已读接口的完整响应。其他管理员的阅读状态不受影响。

## 八、未读数和全部已读

### 8.1 查询当前管理员未读数

**用于消息角标或红点。**

```http
GET http://192.168.10.220:38004/admin/notice/unread
Authorization: Bearer <目标分站管理员Token>
```

**Query、Body：都不传。**

成功返回：

```json
{
  "code": 0,
  "data": {
    "count": 3
  },
  "msg": "ok"
}
```

`data.count: 3` 表示当前账号还有三条有效、未清空的未读通知。大于 0 显示红点或数字；等于 0 隐藏。统计全部页，不是当前页的未读条数。

例如只收到一条通知，已经调用单条已读后，再查询会返回：

```json
{
  "code": 0,
  "data": {
    "count": 0
  },
  "msg": "ok"
}
```

### 8.2 当前管理员全部已读

**用于“全部已读”按钮，一次处理全部页，不用循环调用单条已读。**

```http
POST http://192.168.10.220:38004/admin/notice/read-all
Authorization: Bearer <目标分站管理员Token>
```

**Query、Body：都不传，Body 选 none。** 不传 ID 数组或用户 ID。

假设操作前有三条未读，成功返回：

```json
{
  "code": 0,
  "data": {
    "count": 3
  },
  "msg": "ok"
}
```

这里的 `count` 是**本次新标记已读的数量**，不是剩余未读数。已经全部读过，再调用返回：

```json
{
  "code": 0,
  "data": {
    "count": 0
  },
  "msg": "ok"
}
```

成功后重新调用分站列表和 `GET /admin/notice/unread`，刷新每条消息样式及角标。没有同时收到新消息时，列表中的有效消息为已读，未读数为 `0`。操作后新收到的消息仍是未读。

不会影响其他管理员，不会恢复已经清空的消息，也不会覆盖首次阅读时间。

## 九、清空当前管理员的消息

**用于“清空”按钮。只让当前账号看不到已有通知，其他管理员仍能查看。**

```http
POST http://192.168.10.220:38004/admin/notice/clear
Authorization: Bearer <目标分站管理员Token>
```

**Query、Body：都不传，Body 选 none。**

假设当前账号有八条可见通知，成功返回：

```json
{
  "code": 0,
  "data": {
    "count": 8
  },
  "msg": "ok"
}
```

| 字段 | 是什么 |
| --- | --- |
| `data.count` | 本次新清空的通知数量，包含已读和未读，覆盖全部页 |

再次清空且没有新消息时，`count` 返回 `0`。这是个人软删除，正文保留，当前没有恢复接口；点击前可提示“只清空当前账号的消息，清空后不能恢复”。

清空成功后重新查分站列表，没有同时收到新消息时返回：

```json
{
  "code": 0,
  "data": {
    "list": [],
    "total": 0
  },
  "msg": "ok"
}
```

再查未读数返回：

```json
{
  "code": 0,
  "data": {
    "count": 0
  },
  "msg": "ok"
}
```

未读消息直接清空，也不会再算进红点。该操作不会清空其他管理员的列表，不改变总站发送记录；之后新收到的通知仍会正常显示。

## 十、实时提醒：先建会话，再连接 WS

**用在分站页面顶部的消息提醒。连接成功后保持连接，收到提醒再查列表和未读数。**

### 10.1 第一步：用分站 Token 建立会话

```http
POST http://192.168.10.220:38004/admin/notice/session
Authorization: Bearer <目标分站管理员Token>
```

**Query、Body：都不传，Body 选 none。** 当前账号需要有会话接口和 WS 接口的权限。

成功返回 JSON：

```json
{
  "code": 0,
  "data": {
    "expires_at": 1795664800
  },
  "msg": "ok"
}
```

| 返回内容 | 是什么，怎么用 |
| --- | --- |
| `data.expires_at` | 通知会话到期时间，**秒**时间戳；不能拿这个数字当 WS 凭据 |
| 响应头 `Set-Cookie` | 服务端写入 `operator_notice_session`，后续 WS 用这个 Cookie 认证 |

响应头的格式示意如下，`<会话Cookie值>` 使用工具实际收到的值，不是固定密码：

```http
Set-Cookie: operator_notice_session=<会话Cookie值>; Path=/admin/notice; Expires=<到期日期>; HttpOnly; Secure; SameSite=Strict
```

会话沿用原登录 Token 的到期时间，不延长登录。**只有这个接口的 `expires_at` 是秒，通知的创建、接收、阅读、计划发送、有效期时间都是毫秒。**

### 10.2 第二步：在 Postman / Apifox 连接 WS

新建 WebSocket 请求，填：

```text
ws://192.168.10.220:38004/admin/notice/ws
```

在 Headers 填：

```http
Cookie: operator_notice_session=<会话Cookie值>
```

从上一步响应的 `Set-Cookie` 复制 `operator_notice_session=` 后、首个分号前的内容，替换 `<会话Cookie值>`。这里不加 `Bearer`，也不复制 `Path`、`Expires`、`Secure` 等属性。

**不传 Query、不传 Body，不用 Authorization 代替 Cookie。** 点击 Connect，成功握手为 HTTP 101，之后收到 WS 事件，不再是普通 HTTP JSON 响应。

### 10.3 三种事件返回什么，收到后做什么

**连接建立成功：**

```json
{
  "type": "ready",
  "data": {
    "notice_id": 0
  }
}
```

**分站新收到一条通知：**

```json
{
  "type": "notice_created",
  "data": {
    "notice_id": 12
  }
}
```

**提醒前端重新同步列表和数量：**

```json
{
  "type": "sync_required",
  "data": {
    "notice_id": 0
  }
}
```

| 字段或事件 | 是什么，前端怎么做 |
| --- | --- |
| `type` | 事件类型，按下面三种处理 |
| `data.notice_id` | 分站本地通知 ID；`0` 表示没有指定某条消息，不能用 0 查详情 |
| `ready` | 连接成功；立即重新查分站列表、未读数，补齐连接前收到的通知 |
| `notice_created` | 新通知保存成功；查分站列表、未读数，想显示弹窗正文时再用 `notice_id` 查详情 |
| `sync_required` | 重新查分站列表、未读数，更新当前页面 |

例如收到 `notice_created`，其中 `notice_id: 12`：

1. 使用当前分站 Token 调用第六节列表接口，刷新消息列表。
2. 调用 `GET http://192.168.10.220:38004/admin/notice/unread`，按返回 `count` 更新红点。
3. 如果需要弹窗展示正文，调用 `GET http://192.168.10.220:38004/admin/notice/detail?id=12`。

事件本身不带标题、正文，也不会自动已读。不要每收到一次事件就把红点数字加一，以未读接口返回的数量为准。

### 10.4 浏览器页面怎么接

浏览器不能像 Postman 一样手动给 `new WebSocket()` 添加 Cookie 请求头。先调会话接口，由浏览器保存 HttpOnly Cookie；再连接同源 WS，浏览器自动携带 Cookie。

**当前 node01 使用 Secure Cookie。上面的 HTTP/WS 地址供工具手动带 Cookie 测试；浏览器页面需要已配置的 HTTPS/WSS 同源入口。** 普通 HTTP 浏览器联调需要后端另行开启 `NoticeSocket.InsecureCookie`。本文不提供尚未配置的 HTTPS 域名。

下面假设前端页面所在域名已经把 `/admin/notice` 转发到 node01 消息 API：

```javascript
async function connectNoticeSocket(accessToken, refreshNotices) {
  // accessToken 是当前分站管理员的登录Token。
  const response = await fetch('/admin/notice/session', {
    method: 'POST',
    credentials: 'same-origin',
    headers: { Authorization: `Bearer ${accessToken}` }
  });
  const result = await response.json();
  if (!response.ok || result.code !== 0) {
    throw new Error(result.msg || '建立通知会话失败');
  }

  // Cookie由浏览器保存和携带，不读取、不拼接expires_at。
  const url = new URL('/admin/notice/ws', window.location.origin);
  url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:';
  const socket = new WebSocket(url.toString());

  socket.onmessage = async ({ data }) => {
    try {
      const event = JSON.parse(data);
      if (['ready', 'notice_created', 'sync_required'].includes(event.type)) {
        // refreshNotices 内调用分站/list和/unread，刷新列表及红点。
        await refreshNotices();
      }
    } catch (error) {
      console.error('刷新通知失败', error);
    }
  };
  return socket;
}
```

调用这个函数并保存返回的连接；`refreshNotices` 由页面实现，使用第六节和第八节的接口。退出登录或销毁通知模块时调用 `socket.close()`。这个示例只展示会话、连接和事件接收；页面还要处理断线重连与错误提示。

Cookie 使用 `SameSite=Strict`，前端优先与消息接口同源。跨源需要后端配置完整 `AllowedOrigins` 及网关凭据支持；只改请求 URL 不能保证 Cookie 可用。浏览器脚本无需读取 HttpOnly Cookie。

### 10.5 连上后怎么测试提醒

1. 保持 WS 连接，确认已经收到 `ready`。
2. 用总站 Token 按 4.1 创建一条通知，目标选择当前登录分站，每次新测试换新 `request_no`。
3. 分站保存后，WS 收到 `notice_created`。
4. 用分站 Token 查列表和详情，应看到刚创建的标题、正文；查未读数应包含这条新通知。

Token 更新后重新调用会话接口并重建 WS。断开后按间隔重连，重新收到 `ready` 再补查；不要无间隔循环重连。Token 到期、权限取消、Core 不可用或心跳失败都可能断开。

已读、全部已读、清空不会给其他标签页广播状态变化；操作成功或页面重新切回来时主动查列表和未读数。WS 只负责提醒，连接中断时仍可通过 HTTP 查询通知。

## 十一、返回错误时怎么处理

| HTTP / `code` | 是什么问题 | 怎么处理 |
| --- | --- | --- |
| `400` | 参数格式、编号、语言、文字、时间、筛选值或通知 ID 不符合要求 | 按对应接口的参数表检查 |
| `401` | 没有有效登录身份或 Token 已失效 | 重新登录或按原流程刷新 Token |
| `403` | 用错总站/分站身份、没有接口权限，或 WS 的来源、Cookie、Query 不符合要求 | 核对登录账号、接口地址、权限及 WS 请求头 |
| `404` | 接收分站不存在；或通知不存在、已过期、不属于当前分站、被当前账号清空 | 重新查询分站或通知列表，使用真实 ID |
| `409`（总站） | 同一编号提交了不同内容；或“全部分站”查询期间分站列表变化 | 内容变更用新编号；列表变化可按原请求重试 |
| `503` | 认证或消息等下游服务暂不可用；WS 也可能未启用提醒配置 | 提示稍后重试，查询失败不要当成空列表 |
| `500` | 内部处理失败 | 保留操作内容并反馈后端 |

例如查详情返回 HTTP 404：

```json
{
  "code": 404,
  "msg": "通知不存在或已过期"
}
```

`code` 是错误码，`msg` 是本次错误提示，失败时不读取成功响应里的 `data`。提示文字可能随服务或语言变化，以实际返回为准。

创建成功后分站列表为空，先在总站发送记录看是否确认送达，再检查分站 Token、通知有效期和个人清空状态。全部已读、清空失败时不会返回部分成功数量；请求超时则先查询确认结果，再决定重试。

当前提供的是上面列出的接口，不支持总站通知编辑、撤回、删除、手动重发、完整正文详情，也不支持分站单条删除或恢复清空。
