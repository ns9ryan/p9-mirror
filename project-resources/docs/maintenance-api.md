# 分站后台维护接口文档

总站设置分站后台维护、修改维护时间和多语言文案、取消预约、恢复开放、踢管理员；分站后台查询当前维护状态，并通过现有通知 WS 接收提醒。

**本文处理分站管理员后台，不处理会员或 H5。维护达到预计结束时间后不会自动开放，需要总站执行 `open`。**

## 一、请求地址和登录身份

| 使用位置 | 当前测试地址 | 登录身份 |
| --- | --- | --- |
| 总站维护列表、保存、操作历史 | `http://192.168.10.220:18002` | 总站管理员 Token，且有对应接口权限 |
| node01 分站维护状态、维护事件文案 | `http://192.168.10.220:38010` | 公开查询，不需要 Token |
| node01 分站通知会话 | `http://192.168.10.220:38004` | 本分站管理员 Token |
| node01 分站通知 WS | `ws://192.168.10.220:38004` | 先建立通知会话，由浏览器携带 Cookie |

下文使用完整地址。其他节点换成各自的分站 API、消息 API 地址；总站地址不随目标分站变化。浏览器使用前端项目现有代理接入，HTTPS 页面使用对应 HTTPS/WSS 入口。`/maintenance/*` 转发到分站后台 API，`/admin/notice/*` 转发到分站消息 API。

`<总站管理员Token>`、`<分站管理员Token>` 替换成实际登录令牌，保留 `Bearer `。不要把总站 Token 当成分站 Token。

POST 的 JSON 放 **Body → raw / JSON**，GET 参数放 Query，不传 Body。维护业务接口没有 `/admin` 前缀；复用的通知会话和 WS 保留原有 `/admin/notice` 路径。

本文以 `id: 63`、`code: OP_617E72`、`name: hao2` 为分站示例。第二个分站 `64 / OP_DEMO64` 仅作批量格式演示，实际必须用列表返回的 ID。

除通知会话的 `expires_at` 是秒外，本文的所有时间字段都是 **Unix 毫秒时间戳**。示例预约时间为 `2026-12-17 15:00～16:00（UTC+08:00）`，实际提交时换成未来的时间；展示时按页面选用的时区格式化。

HTTP 成功返回：`code: 0` 表示成功，`data` 是业务结果，`msg` 是提示。下面的 ID、版本和返回数据是格式示例，不代表已执行维护。

## 二、接口一览

| 用在哪里、做什么 | 方法 | 完整地址 |
| --- | --- | --- |
| 总站维护页面：分站列表、搜索、维护计划和投递状态 | POST | `http://192.168.10.220:18002/operator-maintenance/list` |
| 总站操作：设置或修改维护，取消预约、恢复开放、单独踢管理员 | POST | `http://192.168.10.220:18002/operator-maintenance/save` |
| 总站历史记录弹窗或页面 | POST | `http://192.168.10.220:18002/operator-maintenance/logs` |
| 分站登录页、后台页面：是否维护、时间、当前文案 | GET | `http://192.168.10.220:38010/maintenance/status` |
| 分站收到 WS 后：按事件 ID 查当次文案 | GET | `http://192.168.10.220:38010/maintenance/detail` |
| 分站登录后：建立通知 Cookie 会话 | POST | `http://192.168.10.220:38004/admin/notice/session` |
| 分站登录后：实时接收维护提醒，复用普通通知连接 | WebSocket | `ws://192.168.10.220:38004/admin/notice/ws` |

`save` 没有不同的 HTTP 方法，都是 POST，用 Body 中的 `action` 区分：

| `action` | 做什么 | 是否开启维护 |
| --- | --- | --- |
| `apply` | 新建或完整更新维护计划、时间及文案 | 到开始时间后维护，管理员旧登录会失效 |
| `open` | 未开始时取消预约；已开始时恢复开放 | 关闭维护，允许重新登录 |
| `kick` | 让目标分站管理员旧登录失效 | 不单独开启维护；已有维护计划继续保留 |

### 前端先分清这几个使用位置

| 你正在做什么页面或操作 | 调哪个接口、看什么字段 | 前端据此做什么 |
| --- | --- | --- |
| 总站维护管理页面的表格 | POST `/operator-maintenance/list`，读取 `data.list` | 展示每个分站的名称、编码、计划、时间和投递情况，不拿这个列表拦截分站登录 |
| 总站页面显示“是否设置维护” | 列表每行的 `has_plan` | `true` 有计划（包含未来预约）；`false` 没有计划。若产品把 `true` 统一标为“维护”，它表示总站已设置，不表示分站此刻已开始 |
| 总站点维护、修改、开放或踢线 | POST `/operator-maintenance/save`，填写 `action` 和列表中的版本 | `apply` 保存或更新；`open` 取消预约或开放；`kick` 单独踢管理员 |
| 总站查历史操作 | POST `/operator-maintenance/logs`，读取 `list[].action`、`results`、`messages` | 展示当时做了什么和当时的文字；历史记录不决定当前维护状态 |
| 分站进入登录页，尚未登录 | GET `/maintenance/status`，先看 `maintaining`，再看 `has_plan` | 维护中显示维护页；预约中提示时间但仍可使用；两个都是 `false` 正常展示登录页 |
| 分站判断是否开启提前两分钟提醒 | 状态接口的 `notify_before`，配合 `has_plan`、`maintaining`、`starts_at` | 这个字段是提醒开关，不是“现在正在两分钟内”；具体判断见 6.7 |
| 已登录的分站收到实时消息 | 原通知 WS 的最外层 `type` | 普通通知、提前提醒、维护开始、取消／开放和单独踢线分别处理，见第八节 |
| 收到维护 WS，需要那次提醒的正文 | GET `/maintenance/detail`，使用 WS 的 `data.maintenance.event_id` | 查当次事件的时间和多语言文字；不要使用保存结果中的 `notice_id` |

**分站 `/maintenance/status` 的 `notify_before` 是本次补充字段。旧版本没有返回时，不能把“字段缺失”当成已关闭，也不能仅凭距离开始不足两分钟就认定开启了提醒。新 opbase RPC 和分站后台 API 都更新后，这个字段才会在已部署接口出现。**

## 三、总站查询分站维护列表

**用在维护页面表格、分站选择框。编辑、开放、踢线之前，也要从这里取目标的最新 `revision`。**

### 3.1 查第一页

**请求地址、方法和请求头：**

```http
POST http://192.168.10.220:18002/operator-maintenance/list
Authorization: Bearer <总站管理员Token>
Content-Type: application/json
```

Query 不传，Body：

**请求 Body 示例（前端发送给后端的 JSON）：**

```json
{
  "page": 1,
  "page_size": 20
}
```

| 参数 | 必填 | 填什么、做什么 |
| --- | --- | --- |
| `page` | 否 | 从 1 开始；省略或小于 1 按 1 |
| `page_size` | 否 | 默认 20，最大 100；大于 100 按 100 |
| `search_field` | 否 | `name` 按名称；`code` 按编码；省略或空字符串按名称 |
| `keyword` | 否 | 搜索内容，最多 100 字；去掉两端空格，忽略大小写做包含匹配；空字符串不筛选 |

有维护计划的成功返回示例：

**成功返回示例（后端返回的 JSON）：**

```json
{
  "code": 0,
  "data": {
    "list": [
      {
        "id": 63,
        "name": "hao2",
        "code": "OP_617E72",
        "revision": 1,
        "starts_at": 1797490800000,
        "ends_at": 1797494400000,
        "notify_before": true,
        "has_plan": true,
        "messages": [
          { "language_code": "zh-CN", "text": "系统将进行维护，请提前保存操作。" },
          { "language_code": "en", "text": "Scheduled maintenance. Please save your work." }
        ],
        "scheduled_maintenance": false,
        "delivery_status": 3,
        "online_count": 0,
        "online_count_known": false
      }
    ],
    "total": 1
  },
  "msg": "ok"
}
```

| 返回字段 | 类型 | 是什么，前端怎么用 |
| --- | --- | --- |
| `data.list` | array | 当前页分站，按分站 ID 倒序；没有数据为 `[]` |
| `data.total` | number | 筛选后的分站总数，用于分页 |
| `list[].id` | number | 数字分站 ID，保存时填入 `targets[].operator_id` |
| `list[].name` | string | 分站名称 |
| `list[].code` | string | 分站编码；分站公开查询用 `operator_code`，不要传数字 ID |
| `list[].revision` | number | 总站最新维护版本，保存时原样填入 `expected_revision`；首次未操作为 `0` |
| `list[].starts_at` | number | 总站计划开始时间，毫秒；无时段为 `0` |
| `list[].ends_at` | number | 总站计划预计结束时间，毫秒；无时段为 `0`，不表示到点自动开放 |
| `list[].notify_before` | bool | 是否在开始前两分钟提醒在线管理员 |
| `list[].has_plan` | bool | 总站是否保留维护计划；`open` 后为 `false`，不等同于分站实际执行状态 |
| `list[].messages` | array | 当前完整多语言文案，没填写为 `[]` |
| `messages[].language_code` | string | 该文案的语言编码，按编码选择文字 |
| `messages[].text` | string | 对应语言的纯文本 |
| `list[].scheduled_maintenance` | bool | 总站按开始时间推算应处于维护；不能当成分站执行回执 |
| `list[].delivery_status` | number | 最新指令的投递状态，见下表 |
| `list[].online_count` | number | 只有 `online_count_known: true` 才能当作真实在线人数 |
| `list[].online_count_known` | bool | 当前为 `false`，人数显示“未知”或 `--`，不要显示“0 人在线” |

| `delivery_status` | 含义 | 页面怎么理解 |
| --- | --- | --- |
| `-1` | 没有设置或没有可匹配的投递状态 | 显示未设置或状态未知 |
| `0` | 待发送 | 总站已保存，等待下发 |
| `1` | 已受理，等待回执 | 还不能说分站保存成功 |
| `2` | 等待重试 | 可继续刷新列表等待结果 |
| `3` | 分站确认保存指令 | 保存成功，不表示预约已经开始或管理员全部退出 |
| `4` | 投递失败 | 提示失败，不能当作生效 |
| `5` | 过期状态值 | 按过期展示；不用于判断维护是否结束 |

**总站页面怎样用这份返回：**

| 页面需要判断什么 | 看哪个字段 | 展示或处理方式 |
| --- | --- | --- |
| 有没有设置维护 | 每行 `has_plan` | `true` 表示已设置，可能还没开始；`false` 表示总站没有保留计划 |
| 按总站计划是否已经到开始时间 | `scheduled_maintenance` | `true` 表示总站时间推算应在维护；预计结束不会自动改回开放 |
| 指令是否到达分站 | `delivery_status` | `3` 是分站确认保存指令，其他值按上表展示，不代表所有管理员都已退出 |
| 下一次保存填哪个版本 | `revision` | 原样填入 `targets[].expected_revision`，不要自己加一后再提交 |
| 在线人数是不是零 | `online_count_known` | 当前 `false`，显示“未知”，不要把 `online_count: 0` 当成没人在线 |

**这个列表用于总站展示计划，不返回分站实际 `maintaining`。** 例如总站刚提交开放，`has_plan` 可以先变为 `false`，分站可能还在接收开放指令。总站前端按产品约定展示计划状态，不要把它当成分站登录验证，也不用为表格每一行额外请求分站状态。需要单独核实某个分站是否实际维护时，才查询第六节该分站的 `/maintenance/status`。

### 3.2 按名称搜索

**请求地址、方法和请求头：**

```http
POST http://192.168.10.220:18002/operator-maintenance/list
Authorization: Bearer <总站管理员Token>
Content-Type: application/json
```

**请求 Body 示例（前端发送给后端的 JSON）：**

```json
{
  "page": 1,
  "page_size": 20,
  "search_field": "name",
  "keyword": "hao"
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `page` | `1` | 从第几页开始查，本例 1 为第一页。 |
| `page_size` | `20` | 每页最多返回多少条，本例 20；上限 100。 |
| `search_field` | `"name"` | name 按名称、code 按编码匹配；这不是维护状态筛选。 |
| `keyword` | `"hao"` | 匹配指定字段的搜索文字。 |

返回包含“hao”的分站名称，结构与 3.1 相同，`total` 是名称筛选后的总数。

### 3.3 按编码搜索

**请求地址、方法和请求头：**

```http
POST http://192.168.10.220:18002/operator-maintenance/list
Authorization: Bearer <总站管理员Token>
Content-Type: application/json
```

**请求 Body 示例（前端发送给后端的 JSON）：**

```json
{
  "page": 1,
  "page_size": 20,
  "search_field": "code",
  "keyword": "OP_617E72"
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `page` | `1` | 从第几页开始查，本例 1 为第一页。 |
| `page_size` | `20` | 每页最多返回多少条，本例 20；上限 100。 |
| `search_field` | `"code"` | name 按名称、code 按编码匹配；这不是维护状态筛选。 |
| `keyword` | `"OP_617E72"` | 匹配指定字段的搜索文字。 |

返回编码包含 `OP_617E72` 的分站，字段仍见 3.1。没有匹配项时：

**成功返回示例（后端返回的 JSON）：**

```json
{
  "code": 0,
  "data": { "list": [], "total": 0 },
  "msg": "ok"
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `code` | `0` | 成功为 0；非 0 按错误处理，不读取成功 data。 |
| `data` | `对象` | 成功业务数据对象，下面的 data.* 都从这里读取。 |
| `data.list` | `[]` | 本页记录数组；列表展示这些记录，空数组表示本页没有记录。 |
| `data.total` | `0` | 筛选后的总记录数，用于分页，不是当前页条数。 |
| `msg` | `"ok"` | 后端结果提示，成功为 ok；失败时说明本次原因。 |

## 四、总站设置、修改、开放、踢线

**本节所有场景共用一个保存接口；每小节的 Body 都是一份完整请求。示例互相独立，实际操作必须使用最新列表中的版本。**

### 4.1 请求参数和统一返回

所有保存请求均为：

**请求地址、方法和请求头：**

```http
POST http://192.168.10.220:18002/operator-maintenance/save
Authorization: Bearer <总站管理员Token>
Content-Type: application/json
```

Query 不传。下面是一份可以照着填写的完整请求 Body：设置一个分站的预约维护并开启提前两分钟提醒。示例使用未来时间演示，实际提交需换成尚未过去的时间。

**请求 Body 示例（前端发送给后端的 JSON）：**

```json
{
  "request_no": "maintenance_save_example_001",
  "action": "apply",
  "targets": [
    { "operator_id": 63, "expected_revision": 0 }
  ],
  "starts_at": 1797490800000,
  "ends_at": 1797494400000,
  "notify_before": true,
  "messages": [
    { "language_code": "zh-CN", "text": "系统将进行维护，请提前保存操作。" },
    { "language_code": "en", "text": "Scheduled maintenance. Please save your work." }
  ]
}
```

**请求字段解释（对应上面这份 Body，其他场景仍使用这些字段）：**

| 参数 | 必填 | 填什么、做什么 |
| --- | --- | --- |
| `request_no` | 是 | 本次操作编号，1～64 位字母、数字、下划线或短横线。新操作用新编号，同次网络重试用原编号 |
| `action` | 是 | `apply` 设置或修改；`open` 取消预约或恢复开放；`kick` 单独踢管理员 |
| `targets` | 是 | 1～100 个目标分站，不能重复。单站和批量都用此数组 |
| `targets[].operator_id` | 是 | 列表返回的正整数 `id`，不传编码或管理员 ID |
| `targets[].expected_revision` | 是 | 列表返回的当前 `revision`；首次为 `0`，不能每次写死 `0` |
| `starts_at` | 是 | `apply`：`0` 表示立即，或填开始毫秒时间戳；`open`、`kick` 固定填 `0` |
| `ends_at` | 是 | `apply`：预计结束毫秒时间戳，必须晚于开始及当前时间，不能用 `0` 表示无限期；`open`、`kick` 填 `0` |
| `notify_before` | 是 | `apply` 是否提前两分钟提醒；`open`、`kick` 固定填 `false` |
| `messages` | 否 | 多语言纯文本数组，最多 20 项。`apply` 完整替换，省略或 `[]` 会清空；`kick` 不传或 `[]` 沿用原文案，传非空数组则完整替换；`open` 不传或 `[]`，不接受非空数组 |
| `messages[].language_code` | 有文案时必填 | 1～64 位字母、数字、短横线，第一位须为字母或数字，例如 `zh-CN`、`zh-HK`、`en`、`en-US`、`ms-MY`；忽略大小写不能重复 |
| `messages[].text` | 有文案时必填 | 1～20000 个字符，不能全为空白；按纯文本显示，不能执行 HTML |

开始时间不能早于服务器当前时间超过一分钟；立即维护优先传 `starts_at: 0`，不要拿页面加载时的旧时间提交。维护已经开始后，修改成未来时间不会解除已生效的维护，恢复开放用 `open`。

单站首次保存成功的返回格式：

**成功返回示例（后端返回的 JSON）：**

```json
{
  "code": 0,
  "data": {
    "results": [
      { "operator_id": 63, "revision": 1, "notice_id": 101 }
    ],
    "is_duplicate": false
  },
  "msg": "ok"
}
```

| 返回字段 | 类型 | 是什么，前端怎么用 |
| --- | --- | --- |
| `code` | number | `0` 保存成功；非 0 走错误处理 |
| `data.results` | array | 各分站的保存结果；按 `operator_id` 对应，不依赖数组顺序 |
| `results[].operator_id` | number | 本次目标分站 ID |
| `results[].revision` | number | 本次保存的新版本；成功后刷新列表，下次操作取最新版本 |
| `results[].notice_id` | number | 总站维护指令投递 ID，**不是普通通知 ID，也不是分站 `event_id`**，不能拿它调用通知详情或维护详情 |
| `data.is_duplicate` | bool | `false` 首次保存；`true` 返回同一管理员同一请求编号的原结果，没有重复执行一次保存 |
| `msg` | string | 本次结果提示 |

保存成功仅表示总站已保存计划并准备下发。页面可提示“已提交”，随后查列表的 `delivery_status`，不要立即提示“分站已完成维护”。

前端保存后先检查 `code === 0`。`is_duplicate: true` 也是成功，表示原请求已处理，不能再向用户提示“又执行了一次”。把 `results` 按 `operator_id` 对应回表格行，再重新查列表。网络超时用原编号和原 Body 重试；用户改了时间或文字就是新操作，使用新编号。

### 4.2 一个分站立即维护

使用场景：点击“立即维护”。假设当前 `revision: 0`，维护至指定预计结束时间，不提前提醒。

**请求地址、方法和请求头：**

```http
POST http://192.168.10.220:18002/operator-maintenance/save
Authorization: Bearer <总站管理员Token>
Content-Type: application/json
```

**请求 Body 示例（前端发送给后端的 JSON）：**

```json
{
  "request_no": "maintenance_immediate_001",
  "action": "apply",
  "targets": [ { "operator_id": 63, "expected_revision": 0 } ],
  "starts_at": 0,
  "ends_at": 1797494400000,
  "notify_before": false,
  "messages": [
    { "language_code": "zh-CN", "text": "系统维护中，预计16:00恢复，请稍后再试。" }
  ]
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `request_no` | `"maintenance_immediate_001"` | 这次操作的唯一编号；新操作换编号，同次网络重试保持原编号和原 Body。 |
| `action` | `"apply"` | apply：设置或完整更新维护计划。 |
| `targets` | `数组` | 目标分站数组；一项单站，多项批量，同批共用操作、时段和文案。 |
| `targets[].operator_id` | `63` | 从总站列表 id 取得的数字分站 ID，不是编码或管理员 ID。 |
| `targets[].expected_revision` | `0` | 该目标当前版本，从列表 revision 原样取得；不是提交后想要的新版本。 |
| `starts_at` | `0` | 0 表示立即维护，后端首次保存时展开为当前时间。 |
| `ends_at` | `1797494400000` | 预计结束毫秒时间戳，须晚于开始和当前时间；不会到点自动开放。 |
| `notify_before` | `false` | false 不发送提前两分钟 WS 提醒；到点仍维护并踢管理员。 |
| `messages` | `数组` | 完整替换本计划文案，需把所有想保留的语言一起提交；增加／删除语言也用此数组。 |
| `messages[].language_code` | `"zh-CN"` | 这一项的语言编码；按编码选文字，不按数组位置。 |
| `messages[].text` | `"系统维护中，预计16:00恢复，请稍后再试。"` | 该语言纯文本；只用文本展示，不作为 HTML 执行。 |

**成功返回示例（后端返回的 JSON）：**

```json
{
  "code": 0,
  "data": {
    "results": [ { "operator_id": 63, "revision": 1, "notice_id": 101 } ],
    "is_duplicate": false
  },
  "msg": "ok"
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `code` | `0` | 成功为 0；非 0 按错误处理，不读取成功 data。 |
| `data` | `对象` | 成功业务数据对象，下面的 data.* 都从这里读取。 |
| `data.results` | `数组` | 本次各目标的原保存结果，不是浏览器接收确认。 |
| `data.results[].operator_id` | `63` | 哪一个分站的保存结果；用它对应表格行。 |
| `data.results[].revision` | `1` | 成功保存后的版本，下次新操作先刷新列表取得最新版本。 |
| `data.results[].notice_id` | `101` | 总站维护投递指令 ID，不能拿它查维护详情或普通通知详情。 |
| `data.is_duplicate` | `false` | true 表示返回之前同次请求的结果，不新增一次操作；false 为首次保存。 |
| `msg` | `"ok"` | 后端结果提示，成功为 ok；失败时说明本次原因。 |

`starts_at: 0` 由后端展开成首次保存时间。指令到分站后进入维护流程，使管理员旧登录失效；不是只弹一条普通通知。各返回字段含义见 4.1。

### 4.3 预约维护，同时填写中英文

使用场景：现在先保存计划，预约 `2026-12-17 15:00～16:00（UTC+08:00）`，开始前两分钟提醒。

**请求地址、方法和请求头：**

```http
POST http://192.168.10.220:18002/operator-maintenance/save
Authorization: Bearer <总站管理员Token>
Content-Type: application/json
```

**请求 Body 示例（前端发送给后端的 JSON）：**

```json
{
  "request_no": "maintenance_schedule_001",
  "action": "apply",
  "targets": [ { "operator_id": 63, "expected_revision": 0 } ],
  "starts_at": 1797490800000,
  "ends_at": 1797494400000,
  "notify_before": true,
  "messages": [
    { "language_code": "zh-CN", "text": "系统将进行维护，请提前保存操作。" },
    { "language_code": "en", "text": "Scheduled maintenance. Please save your work." }
  ]
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `request_no` | `"maintenance_schedule_001"` | 这次操作的唯一编号；新操作换编号，同次网络重试保持原编号和原 Body。 |
| `action` | `"apply"` | apply：设置或完整更新维护计划。 |
| `targets` | `数组` | 目标分站数组；一项单站，多项批量，同批共用操作、时段和文案。 |
| `targets[].operator_id` | `63` | 从总站列表 id 取得的数字分站 ID，不是编码或管理员 ID。 |
| `targets[].expected_revision` | `0` | 该目标当前版本，从列表 revision 原样取得；不是提交后想要的新版本。 |
| `starts_at` | `1797490800000` | 预约开始的毫秒时间戳，实际提交换成未来时间。 |
| `ends_at` | `1797494400000` | 预计结束毫秒时间戳，须晚于开始和当前时间；不会到点自动开放。 |
| `notify_before` | `true` | true 开启开始前两分钟的在线 WS 提醒；不是保存后两分钟提醒。 |
| `messages` | `数组` | 完整替换本计划文案，需把所有想保留的语言一起提交；增加／删除语言也用此数组。 |
| `messages[].language_code` | `"zh-CN"` | 这一项的语言编码；按编码选文字，不按数组位置。 |
| `messages[].text` | `"系统将进行维护，请提前保存操作。"` | 该语言纯文本；只用文本展示，不作为 HTML 执行。 |

**成功返回示例（后端返回的 JSON）：**

```json
{
  "code": 0,
  "data": {
    "results": [ { "operator_id": 63, "revision": 1, "notice_id": 102 } ],
    "is_duplicate": false
  },
  "msg": "ok"
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `code` | `0` | 成功为 0；非 0 按错误处理，不读取成功 data。 |
| `data` | `对象` | 成功业务数据对象，下面的 data.* 都从这里读取。 |
| `data.results` | `数组` | 本次各目标的原保存结果，不是浏览器接收确认。 |
| `data.results[].operator_id` | `63` | 哪一个分站的保存结果；用它对应表格行。 |
| `data.results[].revision` | `1` | 成功保存后的版本，下次新操作先刷新列表取得最新版本。 |
| `data.results[].notice_id` | `102` | 总站维护投递指令 ID，不能拿它查维护详情或普通通知详情。 |
| `data.is_duplicate` | `false` | true 表示返回之前同次请求的结果，不新增一次操作；false 为首次保存。 |
| `msg` | `"ok"` | 后端结果提示，成功为 ok；失败时说明本次原因。 |

这仍然是一份计划，不会按语言生成多份计划。分站保存后，状态接口能查到预约时间和两种文案；**不会因为刚保存就立即发提前提醒 WS**。正常在开始前两分钟提醒，若计划送达时已在两分钟内，则在开始前尽快提醒。到开始时间仍会执行维护，不依赖是否勾选提前提醒。

`notify_before: false` 仅关闭提前两分钟的 WS 提醒，不隐藏状态接口里的计划，也不关闭维护开始时的踢线。

### 4.4 修改已有时间或文案

假设当前列表 `revision: 1`，保留时段、更新中文，同时保留英文：

**请求地址、方法和请求头：**

```http
POST http://192.168.10.220:18002/operator-maintenance/save
Authorization: Bearer <总站管理员Token>
Content-Type: application/json
```

**请求 Body 示例（前端发送给后端的 JSON）：**

```json
{
  "request_no": "maintenance_update_001",
  "action": "apply",
  "targets": [ { "operator_id": 63, "expected_revision": 1 } ],
  "starts_at": 1797490800000,
  "ends_at": 1797494400000,
  "notify_before": true,
  "messages": [
    { "language_code": "zh-CN", "text": "维护安排已更新，请在开始前保存操作。" },
    { "language_code": "en", "text": "Scheduled maintenance. Please save your work." }
  ]
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `request_no` | `"maintenance_update_001"` | 这次操作的唯一编号；新操作换编号，同次网络重试保持原编号和原 Body。 |
| `action` | `"apply"` | apply：设置或完整更新维护计划。 |
| `targets` | `数组` | 目标分站数组；一项单站，多项批量，同批共用操作、时段和文案。 |
| `targets[].operator_id` | `63` | 从总站列表 id 取得的数字分站 ID，不是编码或管理员 ID。 |
| `targets[].expected_revision` | `1` | 该目标当前版本，从列表 revision 原样取得；不是提交后想要的新版本。 |
| `starts_at` | `1797490800000` | 预约开始的毫秒时间戳，实际提交换成未来时间。 |
| `ends_at` | `1797494400000` | 预计结束毫秒时间戳，须晚于开始和当前时间；不会到点自动开放。 |
| `notify_before` | `true` | true 开启开始前两分钟的在线 WS 提醒；不是保存后两分钟提醒。 |
| `messages` | `数组` | 完整替换本计划文案，需把所有想保留的语言一起提交；增加／删除语言也用此数组。 |
| `messages[].language_code` | `"zh-CN"` | 这一项的语言编码；按编码选文字，不按数组位置。 |
| `messages[].text` | `"维护安排已更新，请在开始前保存操作。"` | 该语言纯文本；只用文本展示，不作为 HTML 执行。 |

**成功返回示例（后端返回的 JSON）：**

```json
{
  "code": 0,
  "data": {
    "results": [ { "operator_id": 63, "revision": 2, "notice_id": 103 } ],
    "is_duplicate": false
  },
  "msg": "ok"
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `code` | `0` | 成功为 0；非 0 按错误处理，不读取成功 data。 |
| `data` | `对象` | 成功业务数据对象，下面的 data.* 都从这里读取。 |
| `data.results` | `数组` | 本次各目标的原保存结果，不是浏览器接收确认。 |
| `data.results[].operator_id` | `63` | 哪一个分站的保存结果；用它对应表格行。 |
| `data.results[].revision` | `2` | 成功保存后的版本，下次新操作先刷新列表取得最新版本。 |
| `data.results[].notice_id` | `103` | 总站维护投递指令 ID，不能拿它查维护详情或普通通知详情。 |
| `data.is_duplicate` | `false` | true 表示返回之前同次请求的结果，不新增一次操作；false 为首次保存。 |
| `msg` | `"ok"` | 后端结果提示，成功为 ok；失败时说明本次原因。 |

修改时间也用这份完整结构，替换 `starts_at`、`ends_at`。**即使只改文字，也要带完整时段、提醒选项和全部保留语言**；不是只传一个修改字段。新内容要使用新的 `request_no`。已开始的计划编辑时仍需满足时间校验，原开始时间超过一分钟前不能原样重提；若要保持当前维护并更新计划，可传 `starts_at: 0`，它会成为一个新版本，维护开始流程也可能再次执行。

### 4.5 在已有中文文案中增加英文

假设当前版本为 `2`，只有中文。把中文和新增英文一起提交，不能只提交英文：

**请求地址、方法和请求头：**

```http
POST http://192.168.10.220:18002/operator-maintenance/save
Authorization: Bearer <总站管理员Token>
Content-Type: application/json
```

**请求 Body 示例（前端发送给后端的 JSON）：**

```json
{
  "request_no": "maintenance_add_language_001",
  "action": "apply",
  "targets": [ { "operator_id": 63, "expected_revision": 2 } ],
  "starts_at": 1797490800000,
  "ends_at": 1797494400000,
  "notify_before": true,
  "messages": [
    { "language_code": "zh-CN", "text": "系统将进行维护，请提前保存操作。" },
    { "language_code": "en", "text": "Scheduled maintenance. Please save your work." }
  ]
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `request_no` | `"maintenance_add_language_001"` | 这次操作的唯一编号；新操作换编号，同次网络重试保持原编号和原 Body。 |
| `action` | `"apply"` | apply：设置或完整更新维护计划。 |
| `targets` | `数组` | 目标分站数组；一项单站，多项批量，同批共用操作、时段和文案。 |
| `targets[].operator_id` | `63` | 从总站列表 id 取得的数字分站 ID，不是编码或管理员 ID。 |
| `targets[].expected_revision` | `2` | 该目标当前版本，从列表 revision 原样取得；不是提交后想要的新版本。 |
| `starts_at` | `1797490800000` | 预约开始的毫秒时间戳，实际提交换成未来时间。 |
| `ends_at` | `1797494400000` | 预计结束毫秒时间戳，须晚于开始和当前时间；不会到点自动开放。 |
| `notify_before` | `true` | true 开启开始前两分钟的在线 WS 提醒；不是保存后两分钟提醒。 |
| `messages` | `数组` | 完整替换本计划文案，需把所有想保留的语言一起提交；增加／删除语言也用此数组。 |
| `messages[].language_code` | `"zh-CN"` | 这一项的语言编码；按编码选文字，不按数组位置。 |
| `messages[].text` | `"系统将进行维护，请提前保存操作。"` | 该语言纯文本；只用文本展示，不作为 HTML 执行。 |

**成功返回示例（后端返回的 JSON）：**

```json
{
  "code": 0,
  "data": {
    "results": [ { "operator_id": 63, "revision": 3, "notice_id": 104 } ],
    "is_duplicate": false
  },
  "msg": "ok"
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `code` | `0` | 成功为 0；非 0 按错误处理，不读取成功 data。 |
| `data` | `对象` | 成功业务数据对象，下面的 data.* 都从这里读取。 |
| `data.results` | `数组` | 本次各目标的原保存结果，不是浏览器接收确认。 |
| `data.results[].operator_id` | `63` | 哪一个分站的保存结果；用它对应表格行。 |
| `data.results[].revision` | `3` | 成功保存后的版本，下次新操作先刷新列表取得最新版本。 |
| `data.results[].notice_id` | `104` | 总站维护投递指令 ID，不能拿它查维护详情或普通通知详情。 |
| `data.is_duplicate` | `false` | true 表示返回之前同次请求的结果，不新增一次操作；false 为首次保存。 |
| `msg` | `"ok"` | 后端结果提示，成功为 ok；失败时说明本次原因。 |

增加繁体、马来文等也是在 `messages` 各加一项，例如 `language_code: "zh-HK"`、`"ms-MY"`，`text` 填对应翻译。**翻译由总站填写，后端不会自动翻译，也不会自动把 `en-US` 与 `en` 当成同一编码。**

### 4.6 删除英文，只保留中文

假设版本为 `3`，当前有中英文，完整提交仅包含中文的数组：

**请求地址、方法和请求头：**

```http
POST http://192.168.10.220:18002/operator-maintenance/save
Authorization: Bearer <总站管理员Token>
Content-Type: application/json
```

**请求 Body 示例（前端发送给后端的 JSON）：**

```json
{
  "request_no": "maintenance_remove_language_001",
  "action": "apply",
  "targets": [ { "operator_id": 63, "expected_revision": 3 } ],
  "starts_at": 1797490800000,
  "ends_at": 1797494400000,
  "notify_before": true,
  "messages": [
    { "language_code": "zh-CN", "text": "系统将进行维护，请提前保存操作。" }
  ]
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `request_no` | `"maintenance_remove_language_001"` | 这次操作的唯一编号；新操作换编号，同次网络重试保持原编号和原 Body。 |
| `action` | `"apply"` | apply：设置或完整更新维护计划。 |
| `targets` | `数组` | 目标分站数组；一项单站，多项批量，同批共用操作、时段和文案。 |
| `targets[].operator_id` | `63` | 从总站列表 id 取得的数字分站 ID，不是编码或管理员 ID。 |
| `targets[].expected_revision` | `3` | 该目标当前版本，从列表 revision 原样取得；不是提交后想要的新版本。 |
| `starts_at` | `1797490800000` | 预约开始的毫秒时间戳，实际提交换成未来时间。 |
| `ends_at` | `1797494400000` | 预计结束毫秒时间戳，须晚于开始和当前时间；不会到点自动开放。 |
| `notify_before` | `true` | true 开启开始前两分钟的在线 WS 提醒；不是保存后两分钟提醒。 |
| `messages` | `数组` | 完整替换本计划文案，需把所有想保留的语言一起提交；增加／删除语言也用此数组。 |
| `messages[].language_code` | `"zh-CN"` | 这一项的语言编码；按编码选文字，不按数组位置。 |
| `messages[].text` | `"系统将进行维护，请提前保存操作。"` | 该语言纯文本；只用文本展示，不作为 HTML 执行。 |

**成功返回示例（后端返回的 JSON）：**

```json
{
  "code": 0,
  "data": {
    "results": [ { "operator_id": 63, "revision": 4, "notice_id": 105 } ],
    "is_duplicate": false
  },
  "msg": "ok"
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `code` | `0` | 成功为 0；非 0 按错误处理，不读取成功 data。 |
| `data` | `对象` | 成功业务数据对象，下面的 data.* 都从这里读取。 |
| `data.results` | `数组` | 本次各目标的原保存结果，不是浏览器接收确认。 |
| `data.results[].operator_id` | `63` | 哪一个分站的保存结果；用它对应表格行。 |
| `data.results[].revision` | `4` | 成功保存后的版本，下次新操作先刷新列表取得最新版本。 |
| `data.results[].notice_id` | `105` | 总站维护投递指令 ID，不能拿它查维护详情或普通通知详情。 |
| `data.is_duplicate` | `false` | true 表示返回之前同次请求的结果，不新增一次操作；false 为首次保存。 |
| `msg` | `"ok"` | 后端结果提示，成功为 ok；失败时说明本次原因。 |

当前计划里的英文被移除，旧操作历史和已生成的旧事件文案保留原快照。

### 4.7 清空所有自定义文案，保留维护时间

假设当前版本为 `4`，将 `messages` 明确传 `[]`：

**请求地址、方法和请求头：**

```http
POST http://192.168.10.220:18002/operator-maintenance/save
Authorization: Bearer <总站管理员Token>
Content-Type: application/json
```

**请求 Body 示例（前端发送给后端的 JSON）：**

```json
{
  "request_no": "maintenance_clear_text_001",
  "action": "apply",
  "targets": [ { "operator_id": 63, "expected_revision": 4 } ],
  "starts_at": 1797490800000,
  "ends_at": 1797494400000,
  "notify_before": true,
  "messages": []
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `request_no` | `"maintenance_clear_text_001"` | 这次操作的唯一编号；新操作换编号，同次网络重试保持原编号和原 Body。 |
| `action` | `"apply"` | apply：设置或完整更新维护计划。 |
| `targets` | `数组` | 目标分站数组；一项单站，多项批量，同批共用操作、时段和文案。 |
| `targets[].operator_id` | `63` | 从总站列表 id 取得的数字分站 ID，不是编码或管理员 ID。 |
| `targets[].expected_revision` | `4` | 该目标当前版本，从列表 revision 原样取得；不是提交后想要的新版本。 |
| `starts_at` | `1797490800000` | 预约开始的毫秒时间戳，实际提交换成未来时间。 |
| `ends_at` | `1797494400000` | 预计结束毫秒时间戳，须晚于开始和当前时间；不会到点自动开放。 |
| `notify_before` | `true` | true 开启开始前两分钟的在线 WS 提醒；不是保存后两分钟提醒。 |
| `messages` | `[]` | 空数组清空当前自定义文案，但不取消维护。 |

**成功返回示例（后端返回的 JSON）：**

```json
{
  "code": 0,
  "data": {
    "results": [ { "operator_id": 63, "revision": 5, "notice_id": 106 } ],
    "is_duplicate": false
  },
  "msg": "ok"
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `code` | `0` | 成功为 0；非 0 按错误处理，不读取成功 data。 |
| `data` | `对象` | 成功业务数据对象，下面的 data.* 都从这里读取。 |
| `data.results` | `数组` | 本次各目标的原保存结果，不是浏览器接收确认。 |
| `data.results[].operator_id` | `63` | 哪一个分站的保存结果；用它对应表格行。 |
| `data.results[].revision` | `5` | 成功保存后的版本，下次新操作先刷新列表取得最新版本。 |
| `data.results[].notice_id` | `106` | 总站维护投递指令 ID，不能拿它查维护详情或普通通知详情。 |
| `data.is_duplicate` | `false` | true 表示返回之前同次请求的结果，不新增一次操作；false 为首次保存。 |
| `msg` | `"ok"` | 后端结果提示，成功为 ok；失败时说明本次原因。 |

`messages: []` 只清空文字，不取消维护。分站仍显示维护时间，可使用前端自己的通用提示。`apply` 省略 `messages` 也会清空，编辑页面不要漏传。

### 4.8 尚未开始：取消预约

假设当前版本为 `5`，点击“取消预约”，发送 `open`：

**请求地址、方法和请求头：**

```http
POST http://192.168.10.220:18002/operator-maintenance/save
Authorization: Bearer <总站管理员Token>
Content-Type: application/json
```

**请求 Body 示例（前端发送给后端的 JSON）：**

```json
{
  "request_no": "maintenance_cancel_001",
  "action": "open",
  "targets": [ { "operator_id": 63, "expected_revision": 5 } ],
  "starts_at": 0,
  "ends_at": 0,
  "notify_before": false,
  "messages": []
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `request_no` | `"maintenance_cancel_001"` | 这次操作的唯一编号；新操作换编号，同次网络重试保持原编号和原 Body。 |
| `action` | `"open"` | open：尚未开始就取消预约，已经维护就恢复开放。 |
| `targets` | `数组` | 目标分站数组；一项单站，多项批量，同批共用操作、时段和文案。 |
| `targets[].operator_id` | `63` | 从总站列表 id 取得的数字分站 ID，不是编码或管理员 ID。 |
| `targets[].expected_revision` | `5` | 该目标当前版本，从列表 revision 原样取得；不是提交后想要的新版本。 |
| `starts_at` | `0` | 开放或单独踢线固定为 0，不传新时段。 |
| `ends_at` | `0` | 开放或单独踢线固定为 0；开放的实际时间由后端记录。 |
| `notify_before` | `false` | 开放、踢线必须为 false，不新增提前提醒。 |
| `messages` | `[]` | 空数组不提交新文案，保留原文案；开放不接受非空文案。 |

**成功返回示例（后端返回的 JSON）：**

```json
{
  "code": 0,
  "data": {
    "results": [ { "operator_id": 63, "revision": 6, "notice_id": 107 } ],
    "is_duplicate": false
  },
  "msg": "ok"
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `code` | `0` | 成功为 0；非 0 按错误处理，不读取成功 data。 |
| `data` | `对象` | 成功业务数据对象，下面的 data.* 都从这里读取。 |
| `data.results` | `数组` | 本次各目标的原保存结果，不是浏览器接收确认。 |
| `data.results[].operator_id` | `63` | 哪一个分站的保存结果；用它对应表格行。 |
| `data.results[].revision` | `6` | 成功保存后的版本，下次新操作先刷新列表取得最新版本。 |
| `data.results[].notice_id` | `107` | 总站维护投递指令 ID，不能拿它查维护详情或普通通知详情。 |
| `data.is_duplicate` | `false` | true 表示返回之前同次请求的结果，不新增一次操作；false 为首次保存。 |
| `msg` | `"ok"` | 后端结果提示，成功为 ok；失败时说明本次原因。 |

分站收到该版本后取消预约，`has_plan: false`、`maintaining: false`。不要只在前端隐藏提示，必须提交取消操作。

### 4.9 已经开始：恢复开放

假设当前版本为 `6`，点击“开放”，仍发送 `open`：

**请求地址、方法和请求头：**

```http
POST http://192.168.10.220:18002/operator-maintenance/save
Authorization: Bearer <总站管理员Token>
Content-Type: application/json
```

**请求 Body 示例（前端发送给后端的 JSON）：**

```json
{
  "request_no": "maintenance_open_001",
  "action": "open",
  "targets": [ { "operator_id": 63, "expected_revision": 6 } ],
  "starts_at": 0,
  "ends_at": 0,
  "notify_before": false,
  "messages": []
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `request_no` | `"maintenance_open_001"` | 这次操作的唯一编号；新操作换编号，同次网络重试保持原编号和原 Body。 |
| `action` | `"open"` | open：尚未开始就取消预约，已经维护就恢复开放。 |
| `targets` | `数组` | 目标分站数组；一项单站，多项批量，同批共用操作、时段和文案。 |
| `targets[].operator_id` | `63` | 从总站列表 id 取得的数字分站 ID，不是编码或管理员 ID。 |
| `targets[].expected_revision` | `6` | 该目标当前版本，从列表 revision 原样取得；不是提交后想要的新版本。 |
| `starts_at` | `0` | 开放或单独踢线固定为 0，不传新时段。 |
| `ends_at` | `0` | 开放或单独踢线固定为 0；开放的实际时间由后端记录。 |
| `notify_before` | `false` | 开放、踢线必须为 false，不新增提前提醒。 |
| `messages` | `[]` | 空数组不提交新文案，保留原文案；开放不接受非空文案。 |

**成功返回示例（后端返回的 JSON）：**

```json
{
  "code": 0,
  "data": {
    "results": [ { "operator_id": 63, "revision": 7, "notice_id": 108 } ],
    "is_duplicate": false
  },
  "msg": "ok"
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `code` | `0` | 成功为 0；非 0 按错误处理，不读取成功 data。 |
| `data` | `对象` | 成功业务数据对象，下面的 data.* 都从这里读取。 |
| `data.results` | `数组` | 本次各目标的原保存结果，不是浏览器接收确认。 |
| `data.results[].operator_id` | `63` | 哪一个分站的保存结果；用它对应表格行。 |
| `data.results[].revision` | `7` | 成功保存后的版本，下次新操作先刷新列表取得最新版本。 |
| `data.results[].notice_id` | `108` | 总站维护投递指令 ID，不能拿它查维护详情或普通通知详情。 |
| `data.is_duplicate` | `false` | true 表示返回之前同次请求的结果，不新增一次操作；false 为首次保存。 |
| `msg` | `"ok"` | 后端结果提示，成功为 ok；失败时说明本次原因。 |

分站确认新状态后允许重新登录，但不会恢复已经作废的旧登录令牌。开放后可能仍返回旧文字和时间，前端按 `has_plan`、`maintaining` 隐藏旧维护提示，见第六节。

### 4.10 单独踢管理员，不新增文案

使用场景：让目标分站管理员退出，但不新建维护计划。假设版本为 `7`：

**请求地址、方法和请求头：**

```http
POST http://192.168.10.220:18002/operator-maintenance/save
Authorization: Bearer <总站管理员Token>
Content-Type: application/json
```

**请求 Body 示例（前端发送给后端的 JSON）：**

```json
{
  "request_no": "maintenance_kick_001",
  "action": "kick",
  "targets": [ { "operator_id": 63, "expected_revision": 7 } ],
  "starts_at": 0,
  "ends_at": 0,
  "notify_before": false
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `request_no` | `"maintenance_kick_001"` | 这次操作的唯一编号；新操作换编号，同次网络重试保持原编号和原 Body。 |
| `action` | `"kick"` | kick：单独踢管理员，不新开维护，已有计划保留。 |
| `targets` | `数组` | 目标分站数组；一项单站，多项批量，同批共用操作、时段和文案。 |
| `targets[].operator_id` | `63` | 从总站列表 id 取得的数字分站 ID，不是编码或管理员 ID。 |
| `targets[].expected_revision` | `7` | 该目标当前版本，从列表 revision 原样取得；不是提交后想要的新版本。 |
| `starts_at` | `0` | 开放或单独踢线固定为 0，不传新时段。 |
| `ends_at` | `0` | 开放或单独踢线固定为 0；开放的实际时间由后端记录。 |
| `notify_before` | `false` | 开放、踢线必须为 false，不新增提前提醒。 |

**成功返回示例（后端返回的 JSON）：**

```json
{
  "code": 0,
  "data": {
    "results": [ { "operator_id": 63, "revision": 8, "notice_id": 109 } ],
    "is_duplicate": false
  },
  "msg": "ok"
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `code` | `0` | 成功为 0；非 0 按错误处理，不读取成功 data。 |
| `data` | `对象` | 成功业务数据对象，下面的 data.* 都从这里读取。 |
| `data.results` | `数组` | 本次各目标的原保存结果，不是浏览器接收确认。 |
| `data.results[].operator_id` | `63` | 哪一个分站的保存结果；用它对应表格行。 |
| `data.results[].revision` | `8` | 成功保存后的版本，下次新操作先刷新列表取得最新版本。 |
| `data.results[].notice_id` | `109` | 总站维护投递指令 ID，不能拿它查维护详情或普通通知详情。 |
| `data.is_duplicate` | `false` | true 表示返回之前同次请求的结果，不新增一次操作；false 为首次保存。 |
| `msg` | `"ok"` | 后端结果提示，成功为 ok；失败时说明本次原因。 |

不传 `messages` 沿用原文案，`kick` 传 `[]` 也沿用。原来没有维护则仍可重新登录；原来有预约或正在维护，踢线不会取消它。

### 4.11 单独踢管理员，并填写中英文提示

假设当前版本为 `8`，需要自定义本次退出提示：

**请求地址、方法和请求头：**

```http
POST http://192.168.10.220:18002/operator-maintenance/save
Authorization: Bearer <总站管理员Token>
Content-Type: application/json
```

**请求 Body 示例（前端发送给后端的 JSON）：**

```json
{
  "request_no": "maintenance_kick_text_001",
  "action": "kick",
  "targets": [ { "operator_id": 63, "expected_revision": 8 } ],
  "starts_at": 0,
  "ends_at": 0,
  "notify_before": false,
  "messages": [
    { "language_code": "zh-CN", "text": "您的后台登录已下线，请重新登录。" },
    { "language_code": "en", "text": "You have been signed out. Please sign in again." }
  ]
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `request_no` | `"maintenance_kick_text_001"` | 这次操作的唯一编号；新操作换编号，同次网络重试保持原编号和原 Body。 |
| `action` | `"kick"` | kick：单独踢管理员，不新开维护，已有计划保留。 |
| `targets` | `数组` | 目标分站数组；一项单站，多项批量，同批共用操作、时段和文案。 |
| `targets[].operator_id` | `63` | 从总站列表 id 取得的数字分站 ID，不是编码或管理员 ID。 |
| `targets[].expected_revision` | `8` | 该目标当前版本，从列表 revision 原样取得；不是提交后想要的新版本。 |
| `starts_at` | `0` | 开放或单独踢线固定为 0，不传新时段。 |
| `ends_at` | `0` | 开放或单独踢线固定为 0；开放的实际时间由后端记录。 |
| `notify_before` | `false` | 开放、踢线必须为 false，不新增提前提醒。 |
| `messages` | `数组` | 非空数组完整替换当前文案；单独踢线可以省略 messages，省略或 [] 都沿用原文字。 |
| `messages[].language_code` | `"zh-CN"` | 这一项的语言编码；按编码选文字，不按数组位置。 |
| `messages[].text` | `"您的后台登录已下线，请重新登录。"` | 该语言纯文本；只用文本展示，不作为 HTML 执行。 |

**成功返回示例（后端返回的 JSON）：**

```json
{
  "code": 0,
  "data": {
    "results": [ { "operator_id": 63, "revision": 9, "notice_id": 110 } ],
    "is_duplicate": false
  },
  "msg": "ok"
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `code` | `0` | 成功为 0；非 0 按错误处理，不读取成功 data。 |
| `data` | `对象` | 成功业务数据对象，下面的 data.* 都从这里读取。 |
| `data.results` | `数组` | 本次各目标的原保存结果，不是浏览器接收确认。 |
| `data.results[].operator_id` | `63` | 哪一个分站的保存结果；用它对应表格行。 |
| `data.results[].revision` | `9` | 成功保存后的版本，下次新操作先刷新列表取得最新版本。 |
| `data.results[].notice_id` | `110` | 总站维护投递指令 ID，不能拿它查维护详情或普通通知详情。 |
| `data.is_duplicate` | `false` | true 表示返回之前同次请求的结果，不新增一次操作；false 为首次保存。 |
| `msg` | `"ok"` | 后端结果提示，成功为 ok；失败时说明本次原因。 |

非空 `messages` 会完整替换该分站当前保存的文案，并用于本次事件；若同时存在维护计划，也会影响该计划的当前文字。只想保留原计划文字时，使用 4.10，不要把非空数组当作“只对本次弹窗生效”。

### 4.12 批量或全部分站怎么提交

批量仍调用同一个 URL，只增加 `targets`。每个分站带各自最新版本，一批共用同一种 `action`、时间和多语言文案。

**批量预约维护：**

**请求地址、方法和请求头：**

```http
POST http://192.168.10.220:18002/operator-maintenance/save
Authorization: Bearer <总站管理员Token>
Content-Type: application/json
```

**请求 Body 示例（前端发送给后端的 JSON）：**

```json
{
  "request_no": "maintenance_batch_apply_001",
  "action": "apply",
  "targets": [
    { "operator_id": 63, "expected_revision": 9 },
    { "operator_id": 64, "expected_revision": 2 }
  ],
  "starts_at": 1797490800000,
  "ends_at": 1797494400000,
  "notify_before": true,
  "messages": [
    { "language_code": "zh-CN", "text": "系统将进行维护，请提前保存操作。" },
    { "language_code": "en", "text": "Scheduled maintenance. Please save your work." }
  ]
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `request_no` | `"maintenance_batch_apply_001"` | 这次操作的唯一编号；新操作换编号，同次网络重试保持原编号和原 Body。 |
| `action` | `"apply"` | apply：设置或完整更新维护计划。 |
| `targets` | `数组` | 目标分站数组；一项单站，多项批量，同批共用操作、时段和文案。 |
| `targets[].operator_id` | `63` | 从总站列表 id 取得的数字分站 ID，不是编码或管理员 ID。 |
| `targets[].expected_revision` | `9` | 该目标当前版本，从列表 revision 原样取得；不是提交后想要的新版本。 |
| `starts_at` | `1797490800000` | 预约开始的毫秒时间戳，实际提交换成未来时间。 |
| `ends_at` | `1797494400000` | 预计结束毫秒时间戳，须晚于开始和当前时间；不会到点自动开放。 |
| `notify_before` | `true` | true 开启开始前两分钟的在线 WS 提醒；不是保存后两分钟提醒。 |
| `messages` | `数组` | 完整替换本计划文案，需把所有想保留的语言一起提交；增加／删除语言也用此数组。 |
| `messages[].language_code` | `"zh-CN"` | 这一项的语言编码；按编码选文字，不按数组位置。 |
| `messages[].text` | `"系统将进行维护，请提前保存操作。"` | 该语言纯文本；只用文本展示，不作为 HTML 执行。 |

**成功返回示例（后端返回的 JSON）：**

```json
{
  "code": 0,
  "data": {
    "results": [
      { "operator_id": 63, "revision": 10, "notice_id": 111 },
      { "operator_id": 64, "revision": 3, "notice_id": 112 }
    ],
    "is_duplicate": false
  },
  "msg": "ok"
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `code` | `0` | 成功为 0；非 0 按错误处理，不读取成功 data。 |
| `data` | `对象` | 成功业务数据对象，下面的 data.* 都从这里读取。 |
| `data.results` | `数组` | 本次各目标的原保存结果，不是浏览器接收确认。 |
| `data.results[].operator_id` | `63` | 哪一个分站的保存结果；用它对应表格行。 |
| `data.results[].revision` | `10` | 成功保存后的版本，下次新操作先刷新列表取得最新版本。 |
| `data.results[].notice_id` | `111` | 总站维护投递指令 ID，不能拿它查维护详情或普通通知详情。 |
| `data.is_duplicate` | `false` | true 表示返回之前同次请求的结果，不新增一次操作；false 为首次保存。 |
| `msg` | `"ok"` | 后端结果提示，成功为 ok；失败时说明本次原因。 |

两站版本分别从 `9 → 10`、`2 → 3`；各自有一个投递 ID。某个目标版本冲突时，整批总站保存失败，不返回部分保存成功；保存后各站实际投递进度可以不同。

**批量取消预约或开放：**

**请求地址、方法和请求头：**

```http
POST http://192.168.10.220:18002/operator-maintenance/save
Authorization: Bearer <总站管理员Token>
Content-Type: application/json
```

**请求 Body 示例（前端发送给后端的 JSON）：**

```json
{
  "request_no": "maintenance_batch_open_001",
  "action": "open",
  "targets": [
    { "operator_id": 63, "expected_revision": 10 },
    { "operator_id": 64, "expected_revision": 3 }
  ],
  "starts_at": 0,
  "ends_at": 0,
  "notify_before": false,
  "messages": []
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `request_no` | `"maintenance_batch_open_001"` | 这次操作的唯一编号；新操作换编号，同次网络重试保持原编号和原 Body。 |
| `action` | `"open"` | open：尚未开始就取消预约，已经维护就恢复开放。 |
| `targets` | `数组` | 目标分站数组；一项单站，多项批量，同批共用操作、时段和文案。 |
| `targets[].operator_id` | `63` | 从总站列表 id 取得的数字分站 ID，不是编码或管理员 ID。 |
| `targets[].expected_revision` | `10` | 该目标当前版本，从列表 revision 原样取得；不是提交后想要的新版本。 |
| `starts_at` | `0` | 开放或单独踢线固定为 0，不传新时段。 |
| `ends_at` | `0` | 开放或单独踢线固定为 0；开放的实际时间由后端记录。 |
| `notify_before` | `false` | 开放、踢线必须为 false，不新增提前提醒。 |
| `messages` | `[]` | 空数组不提交新文案，保留原文案；开放不接受非空文案。 |

**成功返回示例（后端返回的 JSON）：**

```json
{
  "code": 0,
  "data": {
    "results": [
      { "operator_id": 63, "revision": 11, "notice_id": 113 },
      { "operator_id": 64, "revision": 4, "notice_id": 114 }
    ],
    "is_duplicate": false
  },
  "msg": "ok"
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `code` | `0` | 成功为 0；非 0 按错误处理，不读取成功 data。 |
| `data` | `对象` | 成功业务数据对象，下面的 data.* 都从这里读取。 |
| `data.results` | `数组` | 本次各目标的原保存结果，不是浏览器接收确认。 |
| `data.results[].operator_id` | `63` | 哪一个分站的保存结果；用它对应表格行。 |
| `data.results[].revision` | `11` | 成功保存后的版本，下次新操作先刷新列表取得最新版本。 |
| `data.results[].notice_id` | `113` | 总站维护投递指令 ID，不能拿它查维护详情或普通通知详情。 |
| `data.is_duplicate` | `false` | true 表示返回之前同次请求的结果，不新增一次操作；false 为首次保存。 |
| `msg` | `"ok"` | 后端结果提示，成功为 ok；失败时说明本次原因。 |

**批量单独踢管理员：**

**请求地址、方法和请求头：**

```http
POST http://192.168.10.220:18002/operator-maintenance/save
Authorization: Bearer <总站管理员Token>
Content-Type: application/json
```

**请求 Body 示例（前端发送给后端的 JSON）：**

```json
{
  "request_no": "maintenance_batch_kick_001",
  "action": "kick",
  "targets": [
    { "operator_id": 63, "expected_revision": 11 },
    { "operator_id": 64, "expected_revision": 4 }
  ],
  "starts_at": 0,
  "ends_at": 0,
  "notify_before": false
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `request_no` | `"maintenance_batch_kick_001"` | 这次操作的唯一编号；新操作换编号，同次网络重试保持原编号和原 Body。 |
| `action` | `"kick"` | kick：单独踢管理员，不新开维护，已有计划保留。 |
| `targets` | `数组` | 目标分站数组；一项单站，多项批量，同批共用操作、时段和文案。 |
| `targets[].operator_id` | `63` | 从总站列表 id 取得的数字分站 ID，不是编码或管理员 ID。 |
| `targets[].expected_revision` | `11` | 该目标当前版本，从列表 revision 原样取得；不是提交后想要的新版本。 |
| `starts_at` | `0` | 开放或单独踢线固定为 0，不传新时段。 |
| `ends_at` | `0` | 开放或单独踢线固定为 0；开放的实际时间由后端记录。 |
| `notify_before` | `false` | 开放、踢线必须为 false，不新增提前提醒。 |

**成功返回示例（后端返回的 JSON）：**

```json
{
  "code": 0,
  "data": {
    "results": [
      { "operator_id": 63, "revision": 12, "notice_id": 115 },
      { "operator_id": 64, "revision": 5, "notice_id": 116 }
    ],
    "is_duplicate": false
  },
  "msg": "ok"
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `code` | `0` | 成功为 0；非 0 按错误处理，不读取成功 data。 |
| `data` | `对象` | 成功业务数据对象，下面的 data.* 都从这里读取。 |
| `data.results` | `数组` | 本次各目标的原保存结果，不是浏览器接收确认。 |
| `data.results[].operator_id` | `63` | 哪一个分站的保存结果；用它对应表格行。 |
| `data.results[].revision` | `12` | 成功保存后的版本，下次新操作先刷新列表取得最新版本。 |
| `data.results[].notice_id` | `115` | 总站维护投递指令 ID，不能拿它查维护详情或普通通知详情。 |
| `data.is_duplicate` | `false` | true 表示返回之前同次请求的结果，不新增一次操作；false 为首次保存。 |
| `msg` | `"ok"` | 后端结果提示，成功为 ok；失败时说明本次原因。 |

“全部分站”没有 `is_all` 字段，也不能用 `operator_id: 0`。前端逐页查询第三节列表，收集全部目标的 `id`、`revision` 后组成 `targets`；如果全部只有上述两站，直接提交对应的批量示例即可。超过 100 个分站则每 100 个分一批，每批一个新 `request_no`；各批独立提交，不保证跨批全部成功或全部失败。

### 4.13 网络超时或版本冲突怎么处理

例如 4.3 请求超时，不确定是否保存成功：使用**原 Token 对应管理员、原 URL、原 `request_no` 和完全相同的 Body**重试，不改 `starts_at: 0` 等原始参数，不重新取版本后塞进原请求。已经保存过则返回原结果：

**成功返回示例（后端返回的 JSON）：**

```json
{
  "code": 0,
  "data": {
    "results": [ { "operator_id": 63, "revision": 1, "notice_id": 102 } ],
    "is_duplicate": true
  },
  "msg": "ok"
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `code` | `0` | 成功为 0；非 0 按错误处理，不读取成功 data。 |
| `data` | `对象` | 成功业务数据对象，下面的 data.* 都从这里读取。 |
| `data.results` | `数组` | 本次各目标的原保存结果，不是浏览器接收确认。 |
| `data.results[].operator_id` | `63` | 哪一个分站的保存结果；用它对应表格行。 |
| `data.results[].revision` | `1` | 成功保存后的版本，下次新操作先刷新列表取得最新版本。 |
| `data.results[].notice_id` | `102` | 总站维护投递指令 ID，不能拿它查维护详情或普通通知详情。 |
| `data.is_duplicate` | `true` | true 表示返回之前同次请求的结果，不新增一次操作；false 为首次保存。 |
| `msg` | `"ok"` | 后端结果提示，成功为 ok；失败时说明本次原因。 |

`is_duplicate: true` 仍是成功，版本和投递 ID 不会因为重试增加。内容发生修改时用新编号。

旧页面拿 `expected_revision: 1` 提交，但当前已经是 `2`，返回 HTTP 409，例如：

**错误返回示例（后端返回的 JSON）：**

```json
{
  "code": 409,
  "msg": "分站维护设置已变化，请刷新后重试"
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `code` | `409` | 成功为 0；非 0 按错误处理，不读取成功 data。 |
| `msg` | `"分站维护设置已变化，请刷新后重试"` | 后端结果提示，成功为 ok；失败时说明本次原因。 |

此时重新查询列表，让用户确认最新计划，再以最新版本、新请求编号提交。不能无提示自动覆盖其他人的更新。

## 五、总站查询维护操作历史

**用于操作历史列表。记录当时谁提交、哪种操作、各站版本和指令编号，以及当次请求的文案。**

### 5.1 查询全部历史

**请求地址、方法和请求头：**

```http
POST http://192.168.10.220:18002/operator-maintenance/logs
Authorization: Bearer <总站管理员Token>
Content-Type: application/json
```

**请求 Body 示例（前端发送给后端的 JSON）：**

```json
{
  "operator_id": 0,
  "page": 1,
  "page_size": 20
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `operator_id` | `0` | 0 查全部操作历史；不代表要操作全部分站。 |
| `page` | `1` | 从第几页开始查，本例 1 为第一页。 |
| `page_size` | `20` | 每页最多返回多少条，本例 20；上限 100。 |

### 5.2 只查询一个分站的历史

**请求地址、方法和请求头：**

```http
POST http://192.168.10.220:18002/operator-maintenance/logs
Authorization: Bearer <总站管理员Token>
Content-Type: application/json
```

**请求 Body 示例（前端发送给后端的 JSON）：**

```json
{
  "operator_id": 63,
  "page": 1,
  "page_size": 20
}
```

| 参数 | 必填 | 是什么 |
| --- | --- | --- |
| `operator_id` | 否 | `0` 或省略查全部；正整数按该分站筛选，不能传负数 |
| `page` | 否 | 默认 1，从 1 开始 |
| `page_size` | 否 | 默认 20，最大 100 |

Query 不传。两种查询成功结构相同，例如：

**成功返回示例（后端返回的 JSON）：**

```json
{
  "code": 0,
  "data": {
    "list": [
      {
        "id": 201,
        "request_no": "maintenance_schedule_001",
        "action": "apply",
        "sender_id": 1,
        "created_at": 1797487200000,
        "results": [ { "operator_id": 63, "revision": 1, "notice_id": 102 } ],
        "messages": [
          { "language_code": "zh-CN", "text": "系统将进行维护，请提前保存操作。" },
          { "language_code": "en", "text": "Scheduled maintenance. Please save your work." }
        ]
      }
    ],
    "total": 1
  },
  "msg": "ok"
}
```

| 返回字段 | 类型 | 是什么 |
| --- | --- | --- |
| `data.list` | array | 当前页操作日志，按操作时间、ID 倒序；无数据为 `[]` |
| `data.total` | number | 满足分站筛选条件的日志总数，不是分站数 |
| `list[].id` | number | 操作日志 ID，与维护投递 ID、分站事件 ID 不同 |
| `list[].request_no` | string | 原始操作编号 |
| `list[].action` | string | `apply` 设置或更新、`open` 取消或开放、`kick` 踢管理员 |
| `list[].sender_id` | number | 发起操作的总站管理员 ID，不是分站管理员 ID |
| `list[].created_at` | number | 首次保存操作的毫秒时间戳 |
| `list[].results` | array | 当时各目标的保存结果，子字段含义见 4.1；不是最新执行状态 |
| `list[].messages` | array | 当次请求的完整文案快照；后续编辑不会覆盖它，空数组为未提交文案 |
| `messages[].language_code`、`messages[].text` | string | 当时保存的语言和文字 |

日志的 `messages` 是请求快照。`kick` 没传文字、`open` 没传文字时，这里可以是 `[]`，不表示当时分站事件一定没有沿用原计划文案。当前日志接口不返回当次计划的 `starts_at`、`ends_at`，不能把当前计划时间套到历史记录里。

按分站筛选批量操作时，返回匹配的整条日志，`results` 可能仍包含其他目标分站。页面只想展示本站结果时，再按 `results[].operator_id` 过滤展示。

## 六、分站查询当前维护状态

**这是分站登录前的维护验证，也用于已登录页面和维护页面刷新状态。它不验证账号密码，不是登录接口。** 进入页面先查询，不需要 Token，也不用先连接 WS。先按返回状态选择正常页、预约提示或维护页。

### 6.1 请求地址和参数

**GET 请求示例（参数在 URL，不传 Body，无需 Token）：**

```http
GET http://192.168.10.220:38010/maintenance/status?operator_code=OP_617E72
```

不传 Body，不要求 Authorization。

| Query 参数 | 必填 | 填什么 |
| --- | --- | --- |
| `operator_code` | 是 | 当前域名所属分站编码，例如 `OP_617E72`；前端沿用已有域名初始化结果，不传数字分站 ID |

本接口不会根据域名自动补 `operator_code`，前端取得编码后明确传入。编码为 1～64 位字母、数字、下划线或短横线，第一位为字母或数字；必须使用当前站真实编码，不能用随意填写的编码探测本站是否正常。

### 6.2 有预约，但还没开始

**成功返回示例（后端返回的 JSON）：**

```json
{
  "code": 0,
  "data": {
    "has_plan": true,
    "maintaining": false,
    "notify_before": true,
    "messages": [
      { "language_code": "zh-CN", "text": "系统将进行维护，请提前保存操作。" },
      { "language_code": "en", "text": "Scheduled maintenance. Please save your work." }
    ],
    "starts_at": 1797490800000,
    "ends_at": 1797494400000,
    "revision": 1,
    "logout_completed": false
  },
  "msg": "ok"
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `code` | `0` | 成功为 0；非 0 按错误处理，不读取成功 data。 |
| `data` | `对象` | 成功业务数据对象，下面的 data.* 都从这里读取。 |
| `data.has_plan` | `true` | 是否有有效预约或维护计划；true 不一定已开始，false 时忽略旧计划文字和时间。 |
| `data.maintaining` | `false` | 当前是否维护：true 显示维护页；false 再看 has_plan 决定预约提示或正常页。 |
| `data.notify_before` | `true` | 是否开启提前两分钟提醒的开关；不是当前是否在提醒范围，也不是自动补发标记。 |
| `data.messages` | `数组` | 本次状态的当前文案，或这条事件的历史文案；按状态／事件类型决定是否展示。 |
| `data.messages[].language_code` | `"zh-CN"` | 返回文字的语言编码；切换界面语言后按编码重新选择。 |
| `data.messages[].text` | `"系统将进行维护，请提前保存操作。"` | 对应语言正文，弹窗或维护提示用这段纯文本。 |
| `data.starts_at` | `1797490800000` | 开始时间，毫秒；仅用于显示和倒计时，是否维护看 maintaining。 |
| `data.ends_at` | `1797494400000` | 预计结束或实际开放时间，毫秒；到这个时间不能前端自行开放。 |
| `data.revision` | `1` | 此分站当前版本或此事件所属版本；事件版本需与当前状态核对。 |
| `data.logout_completed` | `false` | 当前计划维护开始的后端踢线完成标记，不代表浏览器已退出，不用于判断单独踢线或页面状态。 |
| `msg` | `"ok"` | 后端结果提示，成功为 ok；失败时说明本次原因。 |

前端看到 `maintaining: false`、`has_plan: true`，说明只是预约：展示 `starts_at`、`ends_at` 和当前语言 `messages[].text`，仍可正常登录、操作，不需要跳到阻塞使用的维护页。`notify_before` 决定有没有开启提前提醒，是否已在两分钟范围见 6.7；不能把 `has_plan: true` 直接当成禁止登录。

### 6.3 当前正在维护

仍调用 6.1 的 GET，返回示例：

**成功返回示例（后端返回的 JSON）：**

```json
{
  "code": 0,
  "data": {
    "has_plan": true,
    "maintaining": true,
    "notify_before": true,
    "messages": [
      { "language_code": "zh-CN", "text": "系统将进行维护，请提前保存操作。" },
      { "language_code": "en", "text": "Scheduled maintenance. Please save your work." }
    ],
    "starts_at": 1797490800000,
    "ends_at": 1797494400000,
    "revision": 1,
    "logout_completed": true
  },
  "msg": "ok"
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `code` | `0` | 成功为 0；非 0 按错误处理，不读取成功 data。 |
| `data` | `对象` | 成功业务数据对象，下面的 data.* 都从这里读取。 |
| `data.has_plan` | `true` | 是否有有效预约或维护计划；true 不一定已开始，false 时忽略旧计划文字和时间。 |
| `data.maintaining` | `true` | 当前是否维护：true 显示维护页；false 再看 has_plan 决定预约提示或正常页。 |
| `data.notify_before` | `true` | 是否开启提前两分钟提醒的开关；不是当前是否在提醒范围，也不是自动补发标记。 |
| `data.messages` | `数组` | 本次状态的当前文案，或这条事件的历史文案；按状态／事件类型决定是否展示。 |
| `data.messages[].language_code` | `"zh-CN"` | 返回文字的语言编码；切换界面语言后按编码重新选择。 |
| `data.messages[].text` | `"系统将进行维护，请提前保存操作。"` | 对应语言正文，弹窗或维护提示用这段纯文本。 |
| `data.starts_at` | `1797490800000` | 开始时间，毫秒；仅用于显示和倒计时，是否维护看 maintaining。 |
| `data.ends_at` | `1797494400000` | 预计结束或实际开放时间，毫秒；到这个时间不能前端自行开放。 |
| `data.revision` | `1` | 此分站当前版本或此事件所属版本；事件版本需与当前状态核对。 |
| `data.logout_completed` | `true` | 当前计划维护开始的后端踢线完成标记，不代表浏览器已退出，不用于判断单独踢线或页面状态。 |
| `msg` | `"ok"` | 后端结果提示，成功为 ok；失败时说明本次原因。 |

**看 `maintaining: true` 判断正在维护。** 展示维护页、开始时间、预计结束时间和对应语言文字，不放行业务操作。`ends_at` 已过也不能自行切回正常页面，重新查询到 `maintaining: false` 才恢复。

### 6.4 已取消预约或已经手动开放

**成功返回示例（后端返回的 JSON）：**

```json
{
  "code": 0,
  "data": {
    "has_plan": false,
    "maintaining": false,
    "notify_before": false,
    "messages": [
      { "language_code": "zh-CN", "text": "系统将进行维护，请提前保存操作。" }
    ],
    "starts_at": 1797490800000,
    "ends_at": 1797489000000,
    "revision": 2,
    "logout_completed": false
  },
  "msg": "ok"
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `code` | `0` | 成功为 0；非 0 按错误处理，不读取成功 data。 |
| `data` | `对象` | 成功业务数据对象，下面的 data.* 都从这里读取。 |
| `data.has_plan` | `false` | 是否有有效预约或维护计划；true 不一定已开始，false 时忽略旧计划文字和时间。 |
| `data.maintaining` | `false` | 当前是否维护：true 显示维护页；false 再看 has_plan 决定预约提示或正常页。 |
| `data.notify_before` | `false` | 是否开启提前两分钟提醒的开关；不是当前是否在提醒范围，也不是自动补发标记。 |
| `data.messages` | `数组` | 本次状态的当前文案，或这条事件的历史文案；按状态／事件类型决定是否展示。 |
| `data.messages[].language_code` | `"zh-CN"` | 返回文字的语言编码；切换界面语言后按编码重新选择。 |
| `data.messages[].text` | `"系统将进行维护，请提前保存操作。"` | 对应语言正文，弹窗或维护提示用这段纯文本。 |
| `data.starts_at` | `1797490800000` | 开始时间，毫秒；仅用于显示和倒计时，是否维护看 maintaining。 |
| `data.ends_at` | `1797489000000` | 预计结束或实际开放时间，毫秒；到这个时间不能前端自行开放。 |
| `data.revision` | `2` | 此分站当前版本或此事件所属版本；事件版本需与当前状态核对。 |
| `data.logout_completed` | `false` | 当前计划维护开始的后端踢线完成标记，不代表浏览器已退出，不用于判断单独踢线或页面状态。 |
| `msg` | `"ok"` | 后端结果提示，成功为 ok；失败时说明本次原因。 |

隐藏维护和预约提示，允许正常登录。这里保留了旧文字，`ends_at` 是实际取消或开放时间，取消发生在开始之前时它可以小于 `starts_at`。**不能只看文字非空、时间存在或时间大小来判断还在维护。**

### 6.5 从未设置过维护

**成功返回示例（后端返回的 JSON）：**

```json
{
  "code": 0,
  "data": {
    "has_plan": false,
    "maintaining": false,
    "notify_before": false,
    "messages": [],
    "starts_at": 0,
    "ends_at": 0,
    "revision": 0,
    "logout_completed": false
  },
  "msg": "ok"
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `code` | `0` | 成功为 0；非 0 按错误处理，不读取成功 data。 |
| `data` | `对象` | 成功业务数据对象，下面的 data.* 都从这里读取。 |
| `data.has_plan` | `false` | 是否有有效预约或维护计划；true 不一定已开始，false 时忽略旧计划文字和时间。 |
| `data.maintaining` | `false` | 当前是否维护：true 显示维护页；false 再看 has_plan 决定预约提示或正常页。 |
| `data.notify_before` | `false` | 是否开启提前两分钟提醒的开关；不是当前是否在提醒范围，也不是自动补发标记。 |
| `data.messages` | `[]` | 本次状态的当前文案，或这条事件的历史文案；按状态／事件类型决定是否展示。 |
| `data.starts_at` | `0` | 开始时间，毫秒；仅用于显示和倒计时，是否维护看 maintaining。 |
| `data.ends_at` | `0` | 预计结束或实际开放时间，毫秒；到这个时间不能前端自行开放。 |
| `data.revision` | `0` | 此分站当前版本或此事件所属版本；事件版本需与当前状态核对。 |
| `data.logout_completed` | `false` | 当前计划维护开始的后端踢线完成标记，不代表浏览器已退出，不用于判断单独踢线或页面状态。 |
| `msg` | `"ok"` | 后端结果提示，成功为 ok；失败时说明本次原因。 |

正常进入页面，不显示维护时间；`0` 不要格式化为 1970 年。

### 6.6 全部返回字段与判断顺序

| 返回字段 | 类型 | 是什么，前端怎么用 |
| --- | --- | --- |
| `data.has_plan` | bool | 当前分站是否有预约或有效维护计划；不是“有历史记录” |
| `data.maintaining` | bool | 当前是否处于维护，维护页与登录限制以这个值为准 |
| `data.notify_before` | bool | 是否开启该计划的提前两分钟提醒；有有效计划且勾选才为 `true`，无计划或手动开放后为 `false`。这是开关，不表示此刻已进入两分钟范围 |
| `data.messages` | array | 当前多语言文字，可能为空，也可能在开放后保留；是否展示先看状态 |
| `messages[].language_code` | string | 当前文案语言编码 |
| `messages[].text` | string | 对应语言纯文本，前端自己选语言，后端不自动返回单一语言 |
| `data.starts_at` | number | 开始毫秒时间戳；首次无记录为 `0`，历史可能保留 |
| `data.ends_at` | number | 预计结束或实际开放毫秒时间戳；不用于自动解除维护 |
| `data.revision` | number | 分站已保存的维护版本，用于排除旧事件；没有记录为 `0`，开放后也不会重置为 `0` |
| `data.logout_completed` | bool | 本版本维护开始踢线是否已确认提交，不表示每个浏览器已退出，也不是当前是否维护的判断字段 |

单独踢线后，状态接口的 `logout_completed` 仍可能是 `false`，不能据此认为踢线失败；这个字段只描述当前计划的维护开始处理。浏览器是否要退出看自己连接收到的 `maintenance_started`、`force_logout` 或原有认证失败处理。

| 判断顺序 | 前端行为 |
| --- | --- |
| 先看 `maintaining === true` | 展示维护页，不放行业务；不要等待 `logout_completed` 才展示 |
| 否则看 `has_plan === true` | 展示预约时间及文案，尚可正常使用 |
| 两个都是 `false` | 隐藏维护提示，忽略残留历史文字和时间 |

只在 HTTP 成功且 `code: 0` 时更新状态。接口失败保留已确认的维护状态并提示查询失败，不能按“正常开放”处理。

### 6.7 如何判断已开启提前两分钟提醒、现在是否到了提醒范围

仍调用 6.1 的 GET，不增加请求参数、不传 Body。`notify_before` 是后端返回值，前端不要放进 Query。收到 `code: 0` 后，使用 `data` 中这些字段：

| 判断 | 看什么 | 含义 |
| --- | --- | --- |
| 现在是否已经维护 | `maintaining === true` | 先显示维护页，不再弹“即将维护” |
| 是否有预约 | `maintaining === false && has_plan === true` | 尚未开始，可以展示预约起止时间和文案 |
| 是否勾选了提前提醒 | `notify_before === true` | 开启了提醒；`false` 时不要做提前两分钟弹窗 |
| 当前是否在开始前两分钟内 | `starts_at - Date.now() > 0` 且 `<= 120000` | 还没开始，距离开始最多两分钟；时间单位都是毫秒 |

例如 15:00 开始，14:59 进入页面：状态接口可返回 `has_plan: true`、`maintaining: false`、`notify_before: true` 和 15:00 的 `starts_at`，前端就能识别“已预约、开启提醒、当前在提前两分钟范围”。

**当前约定：暂时不做离线用户上线后的提醒补发或补弹。** 上面的计算用于识别提醒开关和时间范围，进入页面仍按当前状态展示预约提示；提前弹窗按在线时实际收到的 `maintenance_warning` 处理。不要把 14:58 的 WS 当成 14:59 上线后一定会重新收到。后续若启用首屏补弹，可用下面的条件，不需要新增“发送提醒”接口。

**前端字段判断示例（仅计算条件，不自动弹窗）：**

```javascript
function maintenanceReminderState(status, now = Date.now()) {
  const remaining = status.starts_at - now;
  const scheduled = status.has_plan === true && status.maintaining === false;
  return {
    scheduled,
    reminderEnabled: scheduled && status.notify_before === true,
    withinTwoMinutes: scheduled && remaining > 0 && remaining <= 120000,
    reminderWindowActive: scheduled && status.notify_before === true
      && remaining > 0 && remaining <= 120000
  };
}
```

`reminderWindowActive` 才是“已预约、还没开始、已开启提醒、现在在开始前两分钟内”的完整判断；它不是接口新增字段，也不会自动调用弹窗。若本机时间不准，前端算出的倒计时也会有偏差，实际是否维护继续以 `maintaining` 为准。

## 七、分站按事件 ID 查询维护文案

**用于收到维护 WS 后展示这一次提醒的文字。首屏没有事件 ID 时直接查第六节状态，不需要猜事件 ID。**

两个查询不要混用：`status` 查现在的状态和当前文案，决定是否显示维护页；`detail` 查某一次事件保存的文字，给对应提醒弹窗使用。两者都不要求 Token。只展示最新维护信息时，收到 WS 后直接查 `status` 也能取得当前文案；需要按那次事件展示时再查 `detail`。

**GET 请求示例（参数在 URL，不传 Body，无需 Token）：**

```http
GET http://192.168.10.220:38010/maintenance/detail?operator_code=OP_617E72&event_id=301
```

不传 Body，不需要 Token。

| Query 参数 | 必填 | 是什么 |
| --- | --- | --- |
| `operator_code` | 是 | 当前分站编码，与事件所属分站一致；格式同状态接口 |
| `event_id` | 是 | WS 的 `data.maintenance.event_id`，正整数；不是保存响应的 `notice_id` |

**成功返回示例（后端返回的 JSON）：**

```json
{
  "code": 0,
  "data": {
    "event_id": 301,
    "revision": 1,
    "kind": "maintenance_warning",
    "starts_at": 1797490800000,
    "ends_at": 1797494400000,
    "messages": [
      { "language_code": "zh-CN", "text": "系统将进行维护，请提前保存操作。" },
      { "language_code": "en", "text": "Scheduled maintenance. Please save your work." }
    ]
  },
  "msg": "ok"
}
```

| 返回字段 | 类型 | 是什么 |
| --- | --- | --- |
| `data.event_id` | number | 此次维护事件 ID，可用于弹窗去重 |
| `data.revision` | number | 此事件所属维护版本，不代表现在仍是此版本 |
| `data.kind` | string | 事件类型，四种值和用法见第八节 |
| `data.starts_at` | number | 事件生成时的计划开始毫秒时间戳 |
| `data.ends_at` | number | 事件生成时的预计结束或实际开放毫秒时间戳 |
| `data.messages` | array | 事件发生时的多语言快照，之后修改当前计划不会覆盖这里 |
| `messages[].language_code`、`messages[].text` | string | 当时的语言及纯文本 |

事件不存在或不属于所传分站返回 404。**历史详情还能查到，不代表还应弹窗。** 先查询当前状态，事件版本低于当前版本时不再用旧文案覆盖当前计划；如果事件版本比查询结果新，重新查询状态，状态未确认前不要把旧结果当成开放。

| 详情返回 `kind` | 这是哪次消息 | 前端怎么用 |
| --- | --- | --- |
| `maintenance_warning` | 开始前的提醒 | 版本仍有效且还没开始时，选择 `messages` 对应语言弹窗；不退出，不跳维护页 |
| `maintenance_started` | 维护开始、旧登录下线提醒 | 已收到该连接的退出事件就清理该次登录；时间和文字用于提示，页面去向仍查 `status` |
| `maintenance_ended` | 预约取消或手动开放 | 清预约提示、刷新状态；一般不必再查结束文案，更不能沿用旧文字继续提示维护 |
| `force_logout` | 单独踢线提醒 | 展示退出文字，退出当前连接所属登录；不能因时间已过去或 `has_plan: false` 忽略退出 |

**仅手动查询到某条历史详情，不代表前端此刻收到退出指令。** `kind` 解释这次事件是什么；不能打开一条旧 `force_logout` 详情就踢掉当前新登录。

## 八、分站实时提醒：复用通知 WS

已有普通通知 WS 就在原连接处理维护事件，不要另建一个维护 WS。没有连接时，按下面两步接入。

### 收到 WS 先看哪里

先看最外层 `type`，不要只看有没有编号。维护和普通通知用同一连接，但编号位置和查询接口不同：

| WS 返回的 `type` | 大白话含义 | 取哪个字段、接着做什么 |
| --- | --- | --- |
| `notice_created` | 收到普通通知 | 用 `data.notice_id` 查普通通知详情，刷新通知列表和未读数 |
| `maintenance_warning` | 维护前提醒你保存操作 | 用 `data.maintenance.event_id` 查维护文案，结合当前状态确认后弹提醒，不踢线 |
| `maintenance_started` | 已开始维护，你的这次登录需退出 | 清当前连接所属登录，再查公开状态决定维护页或登录页 |
| `maintenance_ended` | 不维护了：取消预约或手动开放 | 在线页面重新查状态，移除预约提示，不恢复旧 Token |
| `force_logout` | 单独让你的这次登录下线 | 清本次登录，查事件文案提示；它本身不代表开启维护 |
| `ready`、`sync_required` | 已连上或请重新同步 | 重新查状态、通知列表和未读数，不把它们当一条维护通知弹窗 |

**普通通知推送示例（前端接收，用来与下面的维护消息区分）：**

```json
{
  "type": "notice_created",
  "data": { "notice_id": 12 }
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `type` | `"notice_created"` | WS 最外层消息类型，前端先按它区分普通通知、提醒、维护开始、开放或单独踢线。 |
| `data` | `对象` | 成功业务数据对象，下面的 data.* 都从这里读取。 |
| `data.notice_id` | `12` | 维护、ready、sync_required 为 0，不查普通通知详情；notice_created 时为普通通知 ID。 |

这里 `notice_id: 12` 是普通通知编号，查询分站消息 API 的 `/admin/notice/detail?id=12`；具体请求及返回见 [通知接口文档](notice-api.md)。维护消息的 `notice_id` 固定是 `0`，不是没有编号，真正用的是 `data.maintenance.event_id`。

### 8.1 先创建通知会话

**POST 请求示例（地址、请求头；不传 Body）：**

```http
POST http://192.168.10.220:38004/admin/notice/session
Authorization: Bearer <分站管理员Token>
```

Query、Body 都不传。账号需要会话与 WS 两项接口权限。成功返回：

**成功返回示例（后端返回的 JSON）：**

```json
{
  "code": 0,
  "data": { "expires_at": 1797498000 },
  "msg": "ok"
}
```

| 返回内容 | 是什么 |
| --- | --- |
| `data.expires_at` | 会话到期时间，**秒**时间戳，沿用原访问令牌到期时间，不是 WS 密钥 |
| 响应头 `Set-Cookie` | 写入通知专用 HttpOnly Cookie，浏览器后续连接 WS 自动携带，不由 JS 读取 |

### 8.2 再建立 WS 连接

工具测试地址：

**WS 连接地址（前端发起连接）：**

```text
ws://192.168.10.220:38004/admin/notice/ws
```

Postman / Apifox 使用上一步实际收到的 Cookie：

**WS 请求头示例（连接时携带）：**

```http
Cookie: operator_notice_session=<上一步取得的Cookie值>
```

不传 Query、Body，不在 URL 放 Token，不用 Authorization 替代 Cookie。握手成功是 HTTP `101 Switching Protocols`。

连接只接收服务端事件，不发送业务消息，也不要 `socket.send('ping')` 或发送 JSON 心跳；这些文本消息会导致服务端关闭连接。协议层 Ping/Pong 由 WebSocket 处理，浏览器不需要手写回复。

浏览器通过现有同源代理调用会话，再连接同源 WS；正式 HTTPS 页面使用 WSS。Cookie 的 Secure、SameSite 及允许来源由现有服务配置决定，跨域调用不能只换一个 URL 就保证浏览器会携带 Cookie。普通通知完整接入说明见 [通知接口文档第十节](notice-api.md#十实时提醒先建会话再连接-ws)。

下面是浏览器连接示例，`onEvent` 中按 8.3～8.7 处理；已接入普通通知时只扩展原 `onmessage`：

**前端调用示例（创建会话并连接 WS）：**

```javascript
async function connectMaintenanceSocket(accessToken, onEvent) {
  const response = await fetch('/admin/notice/session', {
    method: 'POST',
    credentials: 'same-origin',
    headers: { Authorization: `Bearer ${accessToken}` }
  });
  const result = await response.json();
  if (!response.ok || result.code !== 0) {
    throw new Error(result.msg || '建立通知会话失败');
  }

  const url = new URL('/admin/notice/ws', window.location.origin);
  url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:';
  const socket = new WebSocket(url);
  socket.onmessage = ({ data }) => {
    try {
      Promise.resolve(onEvent(JSON.parse(data))).catch(console.error);
    } catch (error) {
      console.error('通知消息解析失败', error);
    }
  };
  return socket;
}
```

连接属于建立时的那次登录。退出或重新登录后关闭旧连接和旧的异步处理，避免旧连接回调影响新登录。意外断线按现有通知逻辑退避重连、重新建会话；收到强制退出后停止旧 Token 的重连，不用失效 Token 一直重试。

### 8.3 连接成功、重新同步

连接成功：

**WS 服务端推送示例（前端接收）：**

```json
{
  "type": "ready",
  "data": { "notice_id": 0 }
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `type` | `"ready"` | WS 最外层消息类型，前端先按它区分普通通知、提醒、维护开始、开放或单独踢线。 |
| `data` | `对象` | 成功业务数据对象，下面的 data.* 都从这里读取。 |
| `data.notice_id` | `0` | 维护、ready、sync_required 为 0，不查普通通知详情；notice_created 时为普通通知 ID。 |

服务要求补查：

**WS 服务端推送示例（前端接收）：**

```json
{
  "type": "sync_required",
  "data": { "notice_id": 0 }
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `type` | `"sync_required"` | WS 最外层消息类型，前端先按它区分普通通知、提醒、维护开始、开放或单独踢线。 |
| `data` | `对象` | 成功业务数据对象，下面的 data.* 都从这里读取。 |
| `data.notice_id` | `0` | 维护、ready、sync_required 为 0，不查普通通知详情；notice_created 时为普通通知 ID。 |

收到任一事件，除了原普通通知列表、未读数补查，还要重新调用 `/maintenance/status`。WS 不重放离线期间的全部事件，不能把“没收到提醒”理解为“没有维护”。

### 8.4 提前两分钟提醒

**这是让在线管理员提前保存操作的弹窗提醒，不是踢线。** 总站保存计划时勾选 `notify_before: true`，例如 19:12 开始，正常在 19:10 左右生成事件并向当时连接着的分站管理员推送。不是保存后等两分钟，也不是刚保存就立即推送。

**WS 服务端推送示例（前端接收）：**

```json
{
  "type": "maintenance_warning",
  "data": {
    "notice_id": 0,
    "maintenance": {
      "event_id": 301,
      "revision": 1,
      "starts_at": 1797490800000,
      "ends_at": 1797494400000
    }
  }
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `type` | `"maintenance_warning"` | WS 最外层消息类型，前端先按它区分普通通知、提醒、维护开始、开放或单独踢线。 |
| `data` | `对象` | 成功业务数据对象，下面的 data.* 都从这里读取。 |
| `data.notice_id` | `0` | 维护、ready、sync_required 为 0，不查普通通知详情；notice_created 时为普通通知 ID。 |
| `data.maintenance` | `对象` | 本次维护公开摘要，不含正文；以下字段从这个对象读取。 |
| `data.maintenance.event_id` | `301` | 查询 /maintenance/detail 的 event_id，并按该编号去重提醒弹窗。 |
| `data.maintenance.revision` | `1` | 这次事件所属版本；旧预约消息不能盖掉新计划，新旧登录连接也需隔离。 |
| `data.maintenance.starts_at` | `1797490800000` | 当次计划开始毫秒时间；提前提醒展示倒计时，不能单凭它切维护页。 |
| `data.maintenance.ends_at` | `1797494400000` | 当次预计结束或实际开放毫秒时间；单独踢线可保留旧计划时间。 |

处理示例：先查 `/maintenance/status?operator_code=OP_617E72`，确认当前仍为相同版本的预约，`has_plan: true`、`maintaining: false`，再查 `/maintenance/detail?operator_code=OP_617E72&event_id=301`，按当前语言显示“即将维护”及时间。已取消、更新版本或已进入维护时，不再弹旧预约提醒；进入维护则按当前状态展示维护页。

### 8.5 维护开始

**这条既是维护开始通知，也是针对该连接旧登录的退出提醒。** 不要只刷新普通通知列表，也不要等用户下一次点按钮才处理。

**WS 服务端推送示例（前端接收）：**

```json
{
  "type": "maintenance_started",
  "data": {
    "notice_id": 0,
    "maintenance": {
      "event_id": 302,
      "revision": 1,
      "starts_at": 1797490800000,
      "ends_at": 1797494400000
    }
  }
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `type` | `"maintenance_started"` | WS 最外层消息类型，前端先按它区分普通通知、提醒、维护开始、开放或单独踢线。 |
| `data` | `对象` | 成功业务数据对象，下面的 data.* 都从这里读取。 |
| `data.notice_id` | `0` | 维护、ready、sync_required 为 0，不查普通通知详情；notice_created 时为普通通知 ID。 |
| `data.maintenance` | `对象` | 本次维护公开摘要，不含正文；以下字段从这个对象读取。 |
| `data.maintenance.event_id` | `302` | 查询 /maintenance/detail 的 event_id，并按该编号去重提醒弹窗。 |
| `data.maintenance.revision` | `1` | 这次事件所属版本；旧预约消息不能盖掉新计划，新旧登录连接也需隔离。 |
| `data.maintenance.starts_at` | `1797490800000` | 当次计划开始毫秒时间；提前提醒展示倒计时，不能单凭它切维护页。 |
| `data.maintenance.ends_at` | `1797494400000` | 当次预计结束或实际开放毫秒时间；单独踢线可保留旧计划时间。 |

旧登录已失效的当前连接会收到退出提醒。清理这次登录的前端状态、停止该连接重连，进入登录或维护页面；公开状态接口仍可调用。用 `event_id: 302` 查当次文案，同时查当前状态决定展示维护页还是已经开放的登录页。文案查询失败也不能继续使用已失效登录。

### 8.6 手动开放或取消预约

**这条主要让仍在线的页面知道“不维护了”。** 例如 19:10 已提醒、19:12 才开始，19:11 总站取消预约，仍连接着的管理员就能收到并清除提示。不只提前两分钟范围，只要预约还没开始、连接还在，取消都可以收到。

**WS 服务端推送示例（前端接收）：**

```json
{
  "type": "maintenance_ended",
  "data": {
    "notice_id": 0,
    "maintenance": {
      "event_id": 303,
      "revision": 2,
      "starts_at": 1797490800000,
      "ends_at": 1797489000000
    }
  }
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `type` | `"maintenance_ended"` | WS 最外层消息类型，前端先按它区分普通通知、提醒、维护开始、开放或单独踢线。 |
| `data` | `对象` | 成功业务数据对象，下面的 data.* 都从这里读取。 |
| `data.notice_id` | `0` | 维护、ready、sync_required 为 0，不查普通通知详情；notice_created 时为普通通知 ID。 |
| `data.maintenance` | `对象` | 本次维护公开摘要，不含正文；以下字段从这个对象读取。 |
| `data.maintenance.event_id` | `303` | 查询 /maintenance/detail 的 event_id，并按该编号去重提醒弹窗。 |
| `data.maintenance.revision` | `2` | 这次事件所属版本；旧预约消息不能盖掉新计划，新旧登录连接也需隔离。 |
| `data.maintenance.starts_at` | `1797490800000` | 当次计划开始毫秒时间；提前提醒展示倒计时，不能单凭它切维护页。 |
| `data.maintenance.ends_at` | `1797489000000` | 当次预计结束或实际开放毫秒时间；单独踢线可保留旧计划时间。 |

重新查状态，确认 `maintaining: false`、`has_plan: false` 后隐藏维护提示；不必专门查结束事件文案，原文字可能还写着“即将维护”，不能拿它当新的提醒正文。结束事件不自动恢复旧 Token。

**已经被踢下线、WS 已断开的用户，不依赖这条消息恢复页面。** 维护页通过公开 `/maintenance/status` 定时查询或点击刷新，确认开放后显示登录页。不要为了等待结束通知，用已失效 Token 不断重连 WS。

### 8.7 单独踢管理员

**这是退出提醒，不是预约提醒，也不等于开始维护。** 总站 `action: "kick"` 对应这一类消息；管理员旧登录失效后，收到的连接应退出。

**WS 服务端推送示例（前端接收）：**

```json
{
  "type": "force_logout",
  "data": {
    "notice_id": 0,
    "maintenance": {
      "event_id": 304,
      "revision": 3,
      "starts_at": 1797490800000,
      "ends_at": 1797494400000
    }
  }
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `type` | `"force_logout"` | WS 最外层消息类型，前端先按它区分普通通知、提醒、维护开始、开放或单独踢线。 |
| `data` | `对象` | 成功业务数据对象，下面的 data.* 都从这里读取。 |
| `data.notice_id` | `0` | 维护、ready、sync_required 为 0，不查普通通知详情；notice_created 时为普通通知 ID。 |
| `data.maintenance` | `对象` | 本次维护公开摘要，不含正文；以下字段从这个对象读取。 |
| `data.maintenance.event_id` | `304` | 查询 /maintenance/detail 的 event_id，并按该编号去重提醒弹窗。 |
| `data.maintenance.revision` | `3` | 这次事件所属版本；旧预约消息不能盖掉新计划，新旧登录连接也需隔离。 |
| `data.maintenance.starts_at` | `1797490800000` | 当次计划开始毫秒时间；提前提醒展示倒计时，不能单凭它切维护页。 |
| `data.maintenance.ends_at` | `1797494400000` | 当次预计结束或实际开放毫秒时间；单独踢线可保留旧计划时间。 |

退出当前连接所属的登录，清 Token、停止该登录的 WS 重连。按 `event_id: 304` 查文字提示；再查当前状态，正在维护则显示维护页，否则显示登录页。单独踢线也可能发生在无计划时，**不能因为 `has_plan: false` 就忽略 `force_logout`**。事件时间是已有计划快照，无计划时不要拿它判断是否退出。

### 8.8 WS 字段说明

| 字段 | 是什么 |
| --- | --- |
| `type` | 事件类型，按上面每种处理 |
| `data.notice_id` | 维护事件固定为 `0`，不要查普通通知详情；普通通知的 `notice_created` 仍按原逻辑处理 |
| `data.maintenance` | 维护事件摘要；`ready`、`sync_required` 没有此对象 |
| `maintenance.event_id` | 分站维护事件 ID，用来调用 `/maintenance/detail`，同一事件重复提醒可按它去重 |
| `maintenance.revision` | 此事件版本；旧版本的文案不覆盖新计划 |
| `maintenance.starts_at` | 计划开始毫秒时间戳 |
| `maintenance.ends_at` | 预计结束或实际开放毫秒时间戳，不是自动解除条件 |

| 收到后要做的判断 | 使用字段 | 不要用什么替代 |
| --- | --- | --- |
| 普通通知还是维护／踢线 | WS 最外层 `type` | 不按 `notice_id` 是否为 0 猜类型 |
| 查哪一次维护文案 | WS 的 `data.maintenance.event_id` | 不用总站保存返回的 `results[].notice_id` |
| 提前提醒是否属于当前计划 | 事件 `revision` 与状态接口 `revision` | 旧事件不覆盖新版本；版本新于状态时重查状态 |
| 是否显示维护页 | 状态接口 `data.maintaining` | 不直接按 WS 时间、详情 `kind`、预计结束或历史文字判断 |
| 是否处理退出 | 自己当前连接收到的 `maintenance_started` 或 `force_logout` | 不把单独踢线强行要求为 `has_plan: true`，也不等待状态接口的 `logout_completed` |

WS 不带正文，正文从维护事件详情或当前状态查询。查询结果晚到时也要核对分站、当前登录和版本，不能让较旧响应覆盖已确认的新版本。

## 九、前端怎样展示时间和多语言

### 9.1 进入页面、刷新、断线期间怎么处理

1. 分站域名初始化完成，取得真实 `operator_code`，立即查 `/maintenance/status`，登录页也调用。
2. 按第六节判断顺序展示维护、预约或正常页面，按下面的语言规则选文案。
3. 登录成功后复用通知 WS；`ready`、`sync_required` 和维护事件到来时补查状态。
4. 预约到开始时间、页面重新回到前台时重新查状态。维护页没有有效登录 WS 时，可每 15 秒查一次状态，另提供“刷新状态”按钮；15 秒是前端建议间隔，不是接口参数。
5. `ends_at` 到了只重新查询，不自行开放。查询失败显示稍后重试，不把失败变成 `maintaining: false`。

6. 状态返回 `notify_before` 后，可按 6.7 识别提前提醒开关和两分钟范围。当前暂不实现上线补发／补弹；收到在线 `maintenance_warning` 才走对应提醒弹窗。

### 9.2 怎样选择当前语言

后端返回全部 `messages`，没有 `language` 查询参数，不会按 `X-Lang` 自动挑选这一组文案。数组顺序可能变化，按 `language_code` 找，不按下标。

例如当前界面语言是 `en-US`，后端保存的是 `en`，前端可以约定：先精确匹配，再找 `en`，再找站点默认语言；都没有则显示前端自己的通用提示。**这是前端回退策略，不是后端自动翻译。**

**前端展示处理示例（语言选择与维护状态）：**

```javascript
function selectMaintenanceText(messages, locale, defaultLocale = 'zh-CN') {
  const texts = new Map(
    messages.map(item => [item.language_code.toLowerCase(), item.text])
  );
  const language = locale.toLowerCase();
  return texts.get(language)
    || texts.get(language.split('-')[0])
    || texts.get(defaultLocale.toLowerCase())
    || '';
}

function maintenanceView(status, locale) {
  const mode = status.maintaining ? 'maintaining'
    : status.has_plan ? 'scheduled' : 'normal';
  if (mode === 'normal') return { mode, text: '', startsAt: null, endsAt: null };
  const fallback = mode === 'maintaining'
    ? '系统维护中，请稍后再试。'
    : '系统即将维护，请提前保存操作。';
  return {
    mode,
    text: selectMaintenanceText(status.messages, locale) || fallback,
    startsAt: status.starts_at > 0 ? new Date(status.starts_at) : null,
    endsAt: status.ends_at > 0 ? new Date(status.ends_at) : null
  };
}
```

示例 `fallback` 接入前端自己的 i18n 通用提示；`new Date()` 直接用毫秒，不再乘 1000。文字用文本插值或 `textContent` 展示，不用 `v-html`、`innerHTML`。切换页面语言时重新选 `messages`，不用重新提交维护计划。

### 9.3 多语言编辑页怎样避免误清空

打开编辑弹窗时，用总站列表 `messages` 填充每种语言输入框。新增语言加一项，修改替换对应项，删除移除对应项；保存时提交最终完整数组。`apply` 没有“只追加一种语言”的独立接口。

例如原来 `zh-CN + en`，只提交 `zh-CN` 就会删除英文；只提交 `en` 就会删除中文。要保留两种，必须两项都传。所有目标分站共用该次请求的文字，若要每站不同文案，分开请求。

## 十、错误返回和处理

失败时 HTTP 状态与 Body 的 `code` 对应，只返回 `code`、`msg`，不要读取成功结构的 `data`。

| HTTP / code | 场景 | 前端怎么做 |
| --- | --- | --- |
| `400` | 编号、目标、版本、语言或时间参数不合法；`open`、`kick` 错传时段等 | 展示 `msg`，修正参数后作为新操作提交 |
| `401` | 缺少登录令牌或身份无效 | 需登录的总站、会话接口回登录页；公开维护查询本身不要求 Token |
| `403` | 不是总站管理员、无对应权限；通知会话或 WS 来源不符合配置 | 核对账号权限及来源，不自动当作维护已结束 |
| `404` | 目标分站或指定分站的维护事件不存在 | 用真实分站 ID、编码和该站事件 ID，不把 `notice_id` 当 `event_id` |
| `409` | 请求编号已用于其他内容；当前维护版本与页面版本不一致 | 新内容换编号；版本冲突先刷新、确认后再提交 |
| `503` | 维护、认证或其他下游服务暂不可用 | 保留页面状态，提示稍后重试，不清空计划或假报开放 |
| `500` | 内部处理失败 | 提示失败，保留编辑内容并反馈后端 |

时间不合法的返回示例：

**错误返回示例（后端返回的 JSON）：**

```json
{
  "code": 400,
  "msg": "维护结束须晚于开始及当前时间，开始不能早于当前超过1分钟"
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `code` | `400` | 成功为 0；非 0 按错误处理，不读取成功 data。 |
| `msg` | `"维护结束须晚于开始及当前时间，开始不能早于当前超过1分钟"` | 后端结果提示，成功为 ok；失败时说明本次原因。 |

同一个请求编号被用于不同内容：

**错误返回示例（后端返回的 JSON）：**

```json
{
  "code": 409,
  "msg": "维护请求编号已用于其他内容"
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `code` | `409` | 成功为 0；非 0 按错误处理，不读取成功 data。 |
| `msg` | `"维护请求编号已用于其他内容"` | 后端结果提示，成功为 ok；失败时说明本次原因。 |

维护事件不存在：

**错误返回示例（后端返回的 JSON）：**

```json
{
  "code": 404,
  "msg": "维护事件不存在"
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `code` | `404` | 成功为 0；非 0 按错误处理，不读取成功 data。 |
| `msg` | `"维护事件不存在"` | 后端结果提示，成功为 ok；失败时说明本次原因。 |

维护状态查询暂不可用：

**错误返回示例（后端返回的 JSON）：**

```json
{
  "code": 503,
  "msg": "维护服务暂不可用，请稍后重试"
}
```

**上面这份示例的字段解释：**

| 字段 | 本例值 | 大白话说明 |
| --- | --- | --- |
| `code` | `503` | 成功为 0；非 0 按错误处理，不读取成功 data。 |
| `msg` | `"维护服务暂不可用，请稍后重试"` | 后端结果提示，成功为 ok；失败时说明本次原因。 |

`msg` 以实际返回为准。保存请求网络超时后按 4.13 原请求重试；状态查询失败不代表没有计划，WS 未收到也不代表维护未生效。
