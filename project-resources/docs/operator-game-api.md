# Operator Game API 文档

## 概述

Operator Game API 提供游戏、渠道、厂商等相关的管理接口，用于运营后台对游戏资源的管理。

---

## 1. 游戏列表 API

### 接口信息
```
GET /operator-game/game/list
```
- **方法**: `GET`
- **权限**: 需要 JWT 认证
- **中间件**: Jwt, ActionLog, Authority

### 请求示例
```
GET /operator-game/game/list?game_code=game_001&tag_id_list=1,2,3&status=1 HTTP/1.1
Host: api.example.com
Authorization: Bearer <token>
```

### 请求参数 (GameListReq)

| 字段名 | 类型 | 说明 | 必填 | 备注 |
|--------|------|------|------|------|
| page | int64 | 页码 | 否 | 默认1 |
| page_size | int64 | 每页大小 | 否 | 默认15 |
| game_code | string | 游戏编码 | 否 | 精确匹配 |
| name | string | 游戏名称 | 否 | 模糊匹配 |
| category_code | string | 分类编码 | 否 | 分类筛选 |
| provider_code | string | 厂商编码 | 否 | 厂商筛选 |
| channel_code | string | 渠道编码 | 否 | 渠道筛选 |
| **tag_id_list** | []int64 | **游戏标签ID列表** | 否 | **【新增】** 支持多个标签ID过滤 |
| status | int16 | 状态 | 否 | 1=启用，2=禁用 |

### 返回数据 (GameListResp)

```json
{
  "list": [
    {
      "id": 1,
      "game_code": "game_001",
      "name": "Game Name",
      "status": 1,
      "category_code": "cat_001",
      "provider_code": "provider_001",
      "channel_code": "channel_001",
      "category_name": "分类名称",
      "provider_name": "厂商名称",
      "channel_name": "渠道名称",
      "currency_list": [
        {
          "code": "CNY",
          "name": "人民币"
        }
      ],
      "tag_list": [
        {
          "id": 1,
          "name": "标签1"
        }
      ],
      "provider_key": "key_xxx",
      "image_url": "https://example.com/game.png",
      "sort_no": 1,
      "supports_embed": true,
      "supports_redirect": false,
      "created_at": 1700000000,
      "updated_at": 1700000000,
      "user_code": "admin",
      "user_name": "管理员"
    }
  ],
  "total": 100
}
```

### 返回字段说明 (GameResp)

| 字段名 | 类型 | 说明 | 备注 |
|--------|------|------|------|
| id | int64 | 游戏ID | |
| game_code | string | 游戏编码 | |
| name | string | 游戏名称 | |
| status | int32 | 状态 | 1=启用，2=禁用 |
| category_code | string | 分类编码 | |
| provider_code | string | 厂商编码 | |
| channel_code | string | 渠道编码 | |
| category_name | string | 分类名称 | |
| provider_name | string | 厂商名称 | |
| channel_name | string | 渠道名称 | |
| currency_list | []GameCurrencyInfo | 货币列表 | |
| **tag_list** | []GameTag | **游戏标签列表** | **【新增】** |
| provider_key | string | 厂商Key | |
| image_url | string | 游戏图片URL | |
| sort_no | int64 | 排序号 | |
| supports_embed | bool | 是否支持嵌入 | |
| supports_redirect | bool | 是否支持重定向 | |
| created_at | int64 | 创建时间戳 | |
| updated_at | int64 | 更新时间戳 | |
| **user_code** | string | **操作员代码** | **【新增】** |
| **user_name** | string | **操作员名称** | **【新增】** |

#### GameTag 结构

| 字段名 | 类型 | 说明 |
|--------|------|------|
| id | int64 | 标签ID |
| name | string | 标签名称 |

#### GameCurrencyInfo 结构

| 字段名 | 类型 | 说明 |
|--------|------|------|
| code | string | 币种Code |
| name | string | 币种名称 |

---

## 2. 厂商列表 API

### 接口信息
```
GET /operator-game/game-provider/list
```
- **方法**: `GET`
- **权限**: 需要 JWT 认证
- **中间件**: Jwt, ActionLog, Authority

### 请求示例
```
GET /operator-game/game-provider/list?provider_code=provider_001&channel_code=channel_001 HTTP/1.1
Host: api.example.com
Authorization: Bearer <token>
```

### 请求参数 (GameProviderListReq)

| 字段名 | 类型 | 说明 | 必填 | 备注 |
|--------|------|------|------|------|
| page | int64 | 页码 | 否 | 默认1 |
| page_size | int64 | 每页大小 | 否 | 默认15 |
| provider_code | string | 厂商编码 | 否 | 精确匹配 |
| **channel_code** | string | **渠道编码** | 否 | **【新增】** 渠道筛选 |
| **allowed_country_code** | string | **允许国家编码列表** | 否 | **【新增】** 允许国家过滤 |
| **blocked_country_code** | string | **受限国家编码列表** | 否 | **【新增】** 受限国家过滤 |
| name | string | 厂商名称 | 否 | 模糊匹配 |
| status | int16 | 状态 | 否 | 1=启用，2=禁用 |

### 返回数据 (GameProviderListResp)

```json
{
  "list": [
    {
      "id": 1,
      "provider_code": "provider_001",
      "channel_code": "channel_001",
      "abbreviation": "PRV",
      "name": "Provider Name",
      "channel_name": "Channel Name",
      "logo_url": "https://example.com/logo.png",
      "sort_no": 1,
      "status": 1,
      "settings": {
        "allowed_countries": [
          {
            "code": "CN",
            "name": "中国"
          }
        ],
        "blocked_countries": [
          {
            "code": "US",
            "name": "美国"
          }
        ]
      },
      "created_at": 1700000000,
      "updated_at": 1700000000,
      "user_code": "admin",
      "user_name": "管理员"
    }
  ],
  "total": 50,
  "page": 1,
  "page_size": 15
}
```

### 返回字段说明 (GameProviderResp)

| 字段名 | 类型 | 说明 | 备注 |
|--------|------|------|------|
| id | int64 | 厂商ID | |
| provider_code | string | 厂商编码 | |
| channel_code | string | 渠道编码 | |
| abbreviation | string | 厂商简称 | |
| name | string | 厂商名称 | |
| channel_name | string | 渠道名称 | |
| logo_url | string | 厂商Logo URL | |
| sort_no | int32 | 排序号 | |
| status | int32 | 状态 | 1=启用，2=禁用 |
| **settings** | GameProviderSettings | **厂商配置** | **【新增】** 包含国家限制等 |
| created_at | int64 | 创建时间戳 | |
| updated_at | int64 | 更新时间戳 | |
| user_code | string | 操作员代码 | |
| user_name | string | 操作员名称 | |

#### GameProviderSettings 结构

| 字段名 | 类型 | 说明 |
|--------|------|------|
| allowed_countries | []CountryInfo | 允许的国家列表 |
| blocked_countries | []CountryInfo | 禁用的国家列表 |

#### CountryInfo 结构

| 字段名 | 类型 | 说明 |
|--------|------|------|
| code | string | 国家代码（ISO代码） |
| name | string | 国家名称 |

---

## 3. 渠道列表 API

### 接口信息
```
GET /operator-game/game-channel/list
```
- **方法**: `GET`
- **权限**: 需要 JWT 认证
- **中间件**: Jwt, ActionLog, Authority

### 请求示例
```
GET /operator-game/game-channel/list?channel_code=channel_001&category_code=cat_001&load_type=1 HTTP/1.1
Host: api.example.com
Authorization: Bearer <token>
```

### 请求参数 (GameChannelListReq)

| 字段名 | 类型 | 说明 | 必填 | 备注 |
|--------|------|------|------|------|
| page | int64 | 页码 | 否 | 默认1 |
| page_size | int64 | 每页大小 | 否 | 默认15 |
| channel_code | string | 渠道编码 | 否 | 精确匹配 |
| **category_code** | string | **分类编码** | 否 | **【新增】** 按分类过滤 |
| **provider_code** | string | **厂商编码** | 否 | **【新增】** 通过厂商查询渠道 |
| **load_type** | int32 | **支持跳转方式** | 否 | **【新增】** 1=内嵌，2=跳转 |
| name | string | 渠道名称 | 否 | 模糊匹配 |
| status | int16 | 状态 | 否 | 1=启用，2=禁用 |

### 返回数据 (GameChannelListResp)

```json
{
  "list": [
    {
      "id": 1,
      "channel_code": "channel_001",
      "provider_count": 10,
      "game_count": 100,
      "category_list": [
        {
          "category_code": "cat_001",
          "name": "分类1"
        },
        {
          "category_code": "cat_002",
          "name": "分类2"
        }
      ],
      "name": "Channel Name",
      "sort_no": 1,
      "load_type": 1,
      "status": 1,
      "created_at": 1700000000,
      "updated_at": 1700000000
    }
  ],
  "total": 20,
  "page": 1,
  "page_size": 15
}
```

### 返回字段说明 (GameChannelResp)

| 字段名 | 类型 | 说明 | 备注 |
|--------|------|------|------|
| id | int64 | 渠道ID | |
| channel_code | string | 渠道编码 | |
| provider_count | int32 | 厂商数量 | |
| game_count | int32 | 游戏数量 | |
| category_list | []GameCategory | 分类列表 | |
| name | string | 渠道名称 | |
| sort_no | int32 | 排序号 | |
| **load_type** | int32 | **加载类型** | **【新增】** 1=内嵌，2=跳转 |
| status | int32 | 状态 | 1=启用，2=禁用 |
| created_at | int64 | 创建时间戳 | |
| updated_at | int64 | 更新时间戳 | |

#### GameCategory 结构

| 字段名 | 类型 | 说明 |
|--------|------|------|
| category_code | string | 分类编码 |
| name | string | 分类名称 |

---

## 4. 获取筛选选项 API

### 接口信息
```
GET /operator-game/game/filter-options
```
- **方法**: `GET`
- **权限**: 需要 JWT 认证
- **中间件**: Jwt, ActionLog, Authority
- **用途**: 获取游戏筛选所需的分类、厂商、渠道选项列表

### 请求示例
```
GET /operator-game/game/filter-options HTTP/1.1
Host: api.example.com
Authorization: Bearer <token>
```

### 请求参数

此接口无需任何请求参数。

### 返回数据 (GetFilterOptionsResp)

```json
{
  "category": [
    {
      "code": "cat_001",
      "name": "分类1"
    },
    {
      "code": "cat_002",
      "name": "分类2"
    }
  ],
  "provider": [
    {
      "code": "provider_001",
      "name": "厂商1"
    },
    {
      "code": "provider_002",
      "name": "厂商2"
    }
  ],
  "channel": [
    {
      "code": "channel_001",
      "name": "渠道1"
    },
    {
      "code": "channel_002",
      "name": "渠道2"
    }
  ]
}
```

### 返回字段说明

| 字段名 | 类型 | 说明 | 备注 |
|--------|------|------|------|
| category | []FilterOption | 分类选项列表 | 包含分类编码和已翻译的分类名称 |
| provider | []FilterOption | 厂商选项列表 | 包含厂商编码和已翻译的厂商名称 |
| channel | []FilterOption | 渠道选项列表 | 包含渠道编码和已翻译的渠道名称 |

#### FilterOption 结构

| 字段名 | 类型 | 说明 |
|--------|------|------|
| code | string | 编码（如分类编码、厂商编码、渠道编码） |
| name | string | 名称（已进行多语言翻译） |

### 使用场景

此 API 主要用于：
- 游戏筛选表单的初始化，获取可选的分类、厂商、渠道选项
- 下拉列表等选择器控件的数据源
- 前端展示时的国际化翻译支持

### 示例代码

**请求：**
```bash
curl -X GET "http://api.example.com/operator-game/game/filter-options" \
  -H "Authorization: Bearer <token>"
```

**响应成功：**
```json
{
  "category": [
    {"code": "slots", "name": "老虎机"},
    {"code": "table", "name": "桌面游戏"}
  ],
  "provider": [
    {"code": "provider_a", "name": "供应商A"},
    {"code": "provider_b", "name": "供应商B"}
  ],
  "channel": [
    {"code": "channel_1", "name": "渠道1"}
  ]
}
```

---

## 5. 游戏标签列表 API

### 接口信息
```
GET /operator-game/game-tag/list
```
- **方法**: `GET`
- **权限**: 需要 JWT 认证
- **中间件**: Jwt, ActionLog, Authority

### 请求示例
```
GET /operator-game/game-tag/list?page=1&page_size=15&name=热门&status=1 HTTP/1.1
Host: api.example.com
Authorization: Bearer <token>
```

### 请求参数 (GameTagListReq)

| 字段名 | 类型 | 说明 | 必填 | 备注 |
|--------|------|------|------|------|
| page | int64 | 页码 | 否 | 默认1 |
| page_size | int64 | 每页大小 | 否 | 默认15 |
| name | string | 标签名称 | 否 | 模糊搜索 |
| status | int32 | 状态 | 否 | 1=正常，2=暂停 |

### 返回数据 (GameTagListResp)

```json
{
  "list": [
    {
      "id": 1,
      "name": "热门游戏",
      "match_keywords": ["hot", "popular", "trending"],
      "status": 1,
      "sort_no": 1,
      "created_at": 1700000000000,
      "updated_at": 1700000000000,
      "user_code": "admin",
      "user_name": "管理员"
    }
  ],
  "total": 50,
  "page": 1,
  "page_size": 15
}
```

### 返回字段说明 (GameTagInfo)

| 字段名 | 类型 | 说明 | 备注 |
|--------|------|------|------|
| id | int64 | 标签ID | |
| name | string | 标签名称 | 根据当前语言返回对应的标签名 |
| match_keywords | []string | 匹配关键字列表 | 用于标签匹配的关键字 |
| status | int32 | 状态 | 1=正常，2=暂停 |
| sort_no | int32 | 排序号 | 越小优先级越高 |
| created_at | int64 | 创建时间戳 | 毫秒级 |
| updated_at | int64 | 更新时间戳 | 毫秒级 |
| user_code | string | 操作员代码 | 创建或最后修改者的操作员代码 |
| user_name | string | 操作员名称 | 创建或最后修改者的操作员名称 |

### 使用场景

此 API 主要用于：
- 获取游戏标签列表，支持分页
- 按标签名称进行模糊搜索
- 按状态筛选（正常/暂停）
- 前端展示时的国际化翻译支持

### 示例代码

**请求：**
```bash
curl -X GET "http://api.example.com/operator-game/game-tag/list?page=1&page_size=15&status=1" \
  -H "Authorization: Bearer <token>"
```

**响应成功：**
```json
{
  "list": [
    {
      "id": 1,
      "name": "热门游戏",
      "match_keywords": ["hot", "popular"],
      "status": 1,
      "sort_no": 1,
      "created_at": 1700000000000,
      "updated_at": 1700000000000,
      "user_code": "admin",
      "user_name": "管理员"
    },
    {
      "id": 2,
      "name": "新上线",
      "match_keywords": ["new", "latest"],
      "status": 1,
      "sort_no": 2,
      "created_at": 1700001000000,
      "updated_at": 1700001000000,
      "user_code": "admin",
      "user_name": "管理员"
    }
  ],
  "total": 10,
  "page": 1,
  "page_size": 15
}
```

---

## 6. 游戏置顶 API

### 接口信息
```
POST /operator-game/game/pin-top
```
- **方法**: `POST`
- **权限**: 需要 JWT 认证
- **中间件**: Jwt, ActionLog, Authority
- **用途**: 将指定游戏置顶到列表最前面，自动处理排序号重排

### 请求示例
```
POST /operator-game/game/pin-top HTTP/1.1
Host: api.example.com
Authorization: Bearer <token>
Content-Type: application/json

{
  "game_code": "game_001"
}
```

### 请求参数 (PinTopGameReq)

| 字段名 | 类型 | 说明 | 必填 | 备注 |
|--------|------|------|------|------|
| game_code | string | 游戏编码 | 是 | 要置顶的游戏编码 |

### 返回数据 (PinTopGameResp)

```json
{
  "code": 0,
  "message": "Game game_001 pinned to top",
  "data": {}
}
```

### 功能说明

此接口用于将指定的游戏置顶到列表最前面。具体处理逻辑如下：

1. **查询目标游戏**：根据 game_code 查询要置顶的游戏记录

2. **检查当前排序状态**：
   - 获取当前所有游戏中 sort_no（排序号）最小的游戏
   - 如果最小 sort_no <= 1，说明排序空间不足，需要重新整理所有游戏的排序号

3. **排序空间充足的情况**（sort_no > 1）：
   - 将目标游戏的 sort_no 设置为：`min_sort_no - 1`
   - 目标游戏自动移到最前面

4. **排序空间不足的情况**（sort_no <= 1）：
   - 对所有游戏重新排序，从 10001 开始递增（10001, 10002, 10003...）
   - 然后将目标游戏的 sort_no 设置为 10000
   - 目标游戏排在最前面

### 排序号说明

- **sort_no 值越小，游戏显示在列表中的位置越靠前**
- 初始排序号范围通常为 10001 以上（预留 10000 以内的空间用于紧急置顶操作）
- 当排序号频繁变动时，系统会自动触发整理，重新分配排序号

### 使用场景

此 API 主要用于：
- 运营人员快速将热门游戏、新上线游戏置顶显示
- 调整游戏在列表中的显示顺序
- 提高特定游戏的曝光度

### 示例代码

**请求：**
```bash
curl -X POST "http://api.example.com/operator-game/game/pin-top" \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -d '{
    "game_code": "game_001"
  }'
```

**响应成功（排序空间充足）：**
```json
{
  "code": 0,
  "message": "Game game_001 pinned to top",
  "data": {}
}
```

**响应成功（排序空间不足，系统自动重排）：**
```json
{
  "code": 0,
  "message": "Game game_001 pinned to top",
  "data": {}
}
```

**响应失败（游戏不存在）：**
```json
{
  "code": 500,
  "message": "game not found",
  "data": null
}
```

**响应失败（内部错误）：**
```json
{
  "code": 500,
  "message": "internal error",
  "data": null
}
```

### 性能优化

该接口在处理大量游戏重排时采用并发处理策略：
- **最大并发数**：10
- 使用信号量机制控制并发 goroutine 数量
- 确保数据库压力可控，同时保证操作高效完成
- 任何一个游戏更新失败，整个操作返回错误，不会部分成功

### 错误处理

| 错误码 | 说明 | 处理建议 |
|--------|------|--------|
| 500 | 游戏不存在 | 检查 game_code 是否正确 |
| 500 | DAO Manager 不可用 | 检查服务连接是否正常 |
| 500 | 获取游戏失败 | 重试操作或检查数据库连接 |
| 500 | 更新排序号失败 | 检查数据库权限或磁盘空间 |

---

## 7. 分类置顶 API

### 接口信息
```
POST /operator-game/game-category/pin-top
```
- **方法**: `POST`
- **权限**: 需要 JWT 认证
- **中间件**: Jwt, ActionLog, Authority
- **用途**: 将指定分类置顶到列表最前面，自动处理排序号重排

### 请求示例
```
POST /operator-game/game-category/pin-top HTTP/1.1
Host: api.example.com
Authorization: Bearer <token>
Content-Type: application/json

{
  "category_code": "cat_001"
}
```

### 请求参数 (PinTopGameCategoryReq)

| 字段名 | 类型 | 说明 | 必填 | 备注 |
|--------|------|------|------|------|
| category_code | string | 分类编码 | 是 | 要置顶的分类编码 |

### 返回数据 (PinTopGameCategoryResp)

```json
{
  "code": 0,
  "message": "Category cat_001 pinned to top",
  "data": {}
}
```

### 功能说明

此接口用于将指定的分类置顶到列表最前面。具体处理逻辑与游戏置顶接口相同：

1. **查询目标分类**：根据 category_code 查询要置顶的分类记录

2. **检查当前排序状态**：
   - 获取当前所有分类中 sort_no（排序号）最小的分类
   - 如果最小 sort_no <= 1，说明排序空间不足，需要重新整理

3. **排序空间充足的情况**（sort_no > 1）：
   - 将目标分类的 sort_no 设置为：`min_sort_no - 1`

4. **排序空间不足的情况**（sort_no <= 1）：
   - 对所有分类重新排序，从 10001 开始递增
   - 然后将目标分类的 sort_no 设置为 10000

### 使用场景

此 API 主要用于：
- 运营人员快速将热门分类置顶显示
- 调整分类在列表中的显示顺序
- 提高特定分类的曝光度

---

## 8. 厂商置顶 API

### 接口信息
```
POST /operator-game/game-provider/pin-top
```
- **方法**: `POST`
- **权限**: 需要 JWT 认证
- **中间件**: Jwt, ActionLog, Authority
- **用途**: 将指定厂商置顶到列表最前面，自动处理排序号重排

### 请求示例
```
POST /operator-game/game-provider/pin-top HTTP/1.1
Host: api.example.com
Authorization: Bearer <token>
Content-Type: application/json

{
  "provider_code": "provider_001"
}
```

### 请求参数 (PinTopGameProviderReq)

| 字段名 | 类型 | 说明 | 必填 | 备注 |
|--------|------|------|------|------|
| provider_code | string | 厂商编码 | 是 | 要置顶的厂商编码 |

### 返回数据 (PinTopGameProviderResp)

```json
{
  "code": 0,
  "message": "Provider provider_001 pinned to top",
  "data": {}
}
```

### 功能说明

此接口用于将指定的厂商置顶到列表最前面。具体处理逻辑与游戏置顶接口相同：

1. **查询目标厂商**：根据 provider_code 查询要置顶的厂商记录

2. **检查当前排序状态**：
   - 获取当前所有厂商中 sort_no（排序号）最小的厂商
   - 如果最小 sort_no <= 1，说明排序空间不足，需要重新整理

3. **排序空间充足的情况**（sort_no > 1）：
   - 将目标厂商的 sort_no 设置为：`min_sort_no - 1`

4. **排序空间不足的情况**（sort_no <= 1）：
   - 对所有厂商重新排序，从 10001 开始递增
   - 然后将目标厂商的 sort_no 设置为 10000

### 使用场景

此 API 主要用于：
- 运营人员快速将热门厂商置顶显示
- 调整厂商在列表中的显示顺序
- 提高特定厂商的曝光度

### 性能优化

该接口在处理大量厂商重排时采用并发处理策略：
- **最大并发数**：10
- 使用信号量机制控制并发 goroutine 数量
- 确保数据库压力可控，同时保证操作高效完成

---

## 9. 渠道置顶 API

### 接口信息
```
POST /operator-game/game-channel/pin-top
```
- **方法**: `POST`
- **权限**: 需要 JWT 认证
- **中间件**: Jwt, ActionLog, Authority
- **用途**: 将指定渠道置顶到列表最前面，自动处理排序号重排

### 请求示例
```
POST /operator-game/game-channel/pin-top HTTP/1.1
Host: api.example.com
Authorization: Bearer <token>
Content-Type: application/json

{
  "channel_code": "channel_001"
}
```

### 请求参数 (PinTopGameChannelReq)

| 字段名 | 类型 | 说明 | 必填 | 备注 |
|--------|------|------|------|------|
| channel_code | string | 渠道编码 | 是 | 要置顶的渠道编码 |

### 返回数据 (PinTopGameChannelResp)

```json
{
  "code": 0,
  "message": "Channel channel_001 pinned to top",
  "data": {}
}
```

### 功能说明

此接口用于将指定的渠道置顶到列表最前面。具体处理逻辑与游戏置顶接口相同：

1. **查询目标渠道**：根据 channel_code 查询要置顶的渠道记录

2. **检查当前排序状态**：
   - 获取当前所有渠道中 sort_no（排序号）最小的渠道
   - 如果最小 sort_no <= 1，说明排序空间不足，需要重新整理

3. **排序空间充足的情况**（sort_no > 1）：
   - 将目标渠道的 sort_no 设置为：`min_sort_no - 1`

4. **排序空间不足的情况**（sort_no <= 1）：
   - 对所有渠道重新排序，从 10001 开始递增
   - 然后将目标渠道的 sort_no 设置为 10000

### 使用场景

此 API 主要用于：
- 运营人员快速将热门渠道置顶显示
- 调整渠道在列表中的显示顺序
- 提高特定渠道的曝光度

### 性能优化

该接口在处理大量渠道重排时采用并发处理策略：
- **最大并发数**：10
- 使用信号量机制控制并发 goroutine 数量
- 确保数据库压力可控，同时保证操作高效完成

---

## 10. 首页版面列表 API

### 接口信息
```
GET /operator-game/homepage-layout/list
```
- **方法**: `GET`
- **权限**: 需要 JWT 认证
- **中间件**: Jwt, ActionLog, Authority
- **用途**: 获取首页版面列表，支持按版面编码和状态筛选

### 请求示例
```
GET /operator-game/homepage-layout/list?code=layout_001&status=1 HTTP/1.1
Host: api.example.com
Authorization: Bearer <token>
```

### 请求参数 (GameHomepageLayoutListReq)

| 字段名 | 类型 | 说明 | 必填 | 备注 |
|--------|------|------|------|------|
| page | int64 | 页码 | 否 | 默认1 |
| page_size | int64 | 每页大小 | 否 | 默认15 |
| code | string | 版面编码 | 否 | 精确匹配 |
| status | int16 | 状态 | 否 | 1=启用，2=禁用 |

### 返回数据 (GameHomepageLayoutListResp)

```json
{
  "list": [
    {
      "id": 1,
      "code": "layout_001",
      "status": 1,
      "sections": [
        {
          "section_code": "section_001",
          "component_type": "grid",
          "name": "热门游戏",
          "name_i18n": {
            "en": "Hot Games",
            "zh": "热门游戏"
          },
          "logo": "HOT",
          "sort_no": 1,
          "status": 1,
          "config": [
            {
              "double_display": true,
              "exclusive_provider": {
                "image": "https://example.com/logo.png",
                "category_code": "cat_001",
                "provider_code": "provider_001",
                "channel_code": "channel_001",
                "game_code": "game_001",
                "status": true
              }
            }
          ],
          "games": [
            {
              "game_code": "game_001",
              "sort_no": 1
            }
          ],
          "activities": [
            {
              "activity_id": "activity_001",
              "sort_no": 1
            }
          ],
          "inherit_platform": false
        }
      ],
      "user_code": "admin",
      "user_name": "管理员",
      "created_at": 1700000000,
      "updated_at": 1700000000
    }
  ],
  "total": 10,
  "page": 1,
  "page_size": 15
}
```

### 返回字段说明 (GameHomepageLayoutResp)

| 字段名 | 类型 | 说明 | 备注 |
|--------|------|------|------|
| id | int64 | 版面ID | |
| code | string | 版面编码 | |
| status | int32 | 状态 | 1=启用，2=禁用 |
| sections | []SectionResp | 版面组件列表 | 包含所有版面分组配置 |
| user_code | string | 操作员代码 | 创建或最后修改者的操作员代码 |
| user_name | string | 操作员名称 | 创建或最后修改者的操作员名称 |
| created_at | int64 | 创建时间戳 | |
| updated_at | int64 | 更新时间戳 | |

#### SectionResp 结构

| 字段名 | 类型 | 说明 | 备注 |
|--------|------|------|------|
| section_code | string | 版面编码 | |
| component_type | string | 组件类型 | 如: grid, carousel, banner 等 |
| name | string | 名称 | 默认语言的版面名称 |
| name_i18n | map[string]string | 多语言名称 | 包含不同语言的版面名称翻译 |
| **logo** | string | **图标** | **【新增】** 版面分类图标，见下方常量定义 |
| sort_no | int64 | 排序号 | 越小显示位置越靠前 |
| status | int32 | 状态 | 1=启用，2=禁用 |
| config | []SectionConfigResp | 版面配置 | 包含展示方式、独享厂商等配置 |
| games | []SectionGameResp | 版面游戏 | 该版面包含的游戏列表 |
| activities | []SectionActivityResp | 版面活动 | 该版面包含的活动列表 |
| **inherit_platform** | bool | **是否继承总站** | **【新增】** 是否为继承总站的版面 |

#### SectionConfigResp 结构

| 字段名 | 类型 | 说明 |
|--------|------|------|
| double_display | bool | 双列展示设置 |
| exclusive_provider | ExclusiveProviderSettingResp | 独享厂商设置 |

#### ExclusiveProviderSettingResp 结构

| 字段名 | 类型 | 说明 |
|--------|------|------|
| image | string | 图片URL |
| category_code | string | 分类编码 |
| provider_code | string | 厂商编码 |
| channel_code | string | 渠道编码 |
| game_code | string | 游戏编码 |
| status | bool | 状态 |

#### SectionGameResp 结构

| 字段名 | 类型 | 说明 |
|--------|------|------|
| game_code | string | 游戏编码 |
| sort_no | int64 | 排序号 |

#### SectionActivityResp 结构

| 字段名 | 类型 | 说明 |
|--------|------|------|
| activity_id | string | 活动ID |
| sort_no | int64 | 排序号 |

### Logo 常量定义

版面图标（Logo）采用预定义常量，用于标识不同的游戏分类版面：

```go
const (
    // 热门
    HomepageLayoutHotIcon = "HOT"
    // 扑克
    HomepageLayoutPokerIcon = "POKER"
    // 老虎机
    HomepageLayoutSlotsIcon = "SLOTS"
    // 轮盘
    HomepageLayoutRouletteIcon = "ROULETTE"
    // 骰子
    HomepageLayoutDiceIcon = "DICE"
    // 棋牌
    HomepageLayoutCardsIcon = "CARDS"
    // 体育
    HomepageLayoutSportsIcon = "SPORTS"
    // AI/电竞
    HomepageLayoutEsportsIcon = "ESPORTS"
    // 彩票
    HomepageLayoutLotteryIcon = "LOTTERY"
    // 奖池
    HomepageLayoutJackpotIcon = "JACKPOT"
)
```

### 使用场景

此 API 主要用于：
- 获取首页版面配置列表
- 查看各版面包含的游戏和活动
- 支持按版面编码和状态筛选
- 前端展示时的国际化翻译支持

### 示例代码

**请求：**
```bash
curl -X GET "http://api.example.com/operator-game/homepage-layout/list?page=1&page_size=15&status=1" \
  -H "Authorization: Bearer <token>"
```

**响应成功：**
```json
{
  "list": [
    {
      "id": 1,
      "code": "layout_001",
      "status": 1,
      "sections": [
        {
          "section_code": "hot_games",
          "component_type": "grid",
          "name": "热门游戏",
          "name_i18n": {"en": "Hot Games", "zh": "热门游戏"},
          "logo": "HOT",
          "sort_no": 1,
          "status": 1,
          "config": [],
          "games": [
            {"game_code": "game_001", "sort_no": 1},
            {"game_code": "game_002", "sort_no": 2}
          ],
          "activities": [],
          "inherit_platform": false
        }
      ],
      "user_code": "admin",
      "user_name": "管理员",
      "created_at": 1700000000,
      "updated_at": 1700000000
    }
  ],
  "total": 1,
  "page": 1,
  "page_size": 15
}
```

---

## 11. 获取首页版面详情 API

### 接口信息
```
GET /operator-game/homepage-layout/get
```
- **方法**: `GET`
- **权限**: 需要 JWT 认证
- **中间件**: Jwt, ActionLog, Authority
- **用途**: 获取指定首页版面的详细信息

### 请求示例
```
GET /operator-game/homepage-layout/get?id=1 HTTP/1.1
Host: api.example.com
Authorization: Bearer <token>
```

### 请求参数 (GameHomepageLayoutGetReq)

| 字段名 | 类型 | 说明 | 必填 | 备注 |
|--------|------|------|------|------|
| id | int64 | 版面ID | 是 | 要查询的版面ID |

### 返回数据 (GameHomepageLayoutResp)

返回的数据结构与版面列表 API 一致，参考上一章节的返回字段说明。

---

## 12. 更新首页版面 API

### 接口信息
```
POST /operator-game/homepage-layout/update
```
- **方法**: `POST`
- **权限**: 需要 JWT 认证
- **中间件**: Jwt, ActionLog, Authority
- **用途**: 更新首页版面配置，包括版面状态、版面组件等

### 请求示例
```
POST /operator-game/homepage-layout/update HTTP/1.1
Host: api.example.com
Authorization: Bearer <token>
Content-Type: application/json

{
  "id": 1,
  "status": 1,
  "sections": [
    {
      "section_code": "hot_games",
      "component_type": "grid",
      "name": "热门游戏",
      "name_i18n": {"en": "Hot Games", "zh": "热门游戏"},
      "logo": "HOT",
      "sort_no": 1,
      "status": 1,
      "config": [],
      "games": [
        {"game_code": "game_001", "sort_no": 1}
      ],
      "activities": [],
      "inherit_platform": false
    }
  ]
}
```

### 请求参数 (GameHomepageLayoutUpdateReq)

| 字段名 | 类型 | 说明 | 必填 | 备注 |
|--------|------|------|------|------|
| id | int64 | 版面ID | 是 | 要更新的版面ID |
| status | int16 | 状态 | 否 | 1=启用，2=禁用 |
| sections | []SectionResp | 版面组件 | 否 | 完整的版面组件配置 |

### 返回数据 (GameHomepageLayoutResp)

返回的数据结构与版面列表 API 一致，参考前面的返回字段说明。

### 功能说明

此接口用于更新首页版面配置：

1. **更新版面状态**：启用或禁用整个版面

2. **更新版面组件**：
   - 修改现有版面分组（Section）的配置
   - 调整版面分组的排序（sort_no）
   - 更新版面分组中的游戏和活动列表
   - 配置版面分组的展示方式（双列展示、独享厂商等）

3. **版面分组配置说明**：
   - **Logo**：版面分类图标，使用预定义常量（HOT、POKER、SLOTS 等）
   - **inherit_platform**：是否为继承总站的版面
     - `true`：该版面继承自总站配置，本地分站仅做展示
     - `false`：该版面为本地分站独有配置

### 使用场景

此 API 主要用于：
- 修改首页版面配置
- 调整版面分组的显示顺序和状态
- 更新版面中的游戏和活动列表
- 配置版面的展示方式（双列、独享厂商等）

### 示例代码

**请求：**
```bash
curl -X POST "http://api.example.com/operator-game/homepage-layout/update" \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -d '{
    "id": 1,
    "status": 1,
    "sections": [
      {
        "section_code": "hot_games",
        "component_type": "grid",
        "name": "热门游戏",
        "name_i18n": {"en": "Hot Games", "zh": "热门游戏"},
        "logo": "HOT",
        "sort_no": 1,
        "status": 1,
        "config": [],
        "games": [
          {"game_code": "game_001", "sort_no": 1},
          {"game_code": "game_002", "sort_no": 2}
        ],
        "activities": [],
        "inherit_platform": false
      }
    ]
  }'
```

**响应成功：**
```json
{
  "code": 0,
  "message": "Homepage layout updated successfully",
  "data": {
    "id": 1,
    "code": "layout_001",
    "status": 1,
    "sections": [...],
    "user_code": "admin",
    "user_name": "管理员",
    "created_at": 1700000000,
    "updated_at": 1700001000
  }
}
```

---

## 变更记录

### 2026-12-21

#### 新增首页版面管理 API
- **新增三个接口**:
  - GET `/operator-game/homepage-layout/list` - 获取首页版面列表
  - GET `/operator-game/homepage-layout/get` - 获取首页版面详情
  - POST `/operator-game/homepage-layout/update` - 更新首页版面

#### SectionResp 结构新增字段
- **logo** (string) - **【新增】** 版面分类图标
  - 采用预定义常量：HOT、POKER、SLOTS、ROULETTE、DICE、CARDS、SPORTS、ESPORTS、LOTTERY、JACKPOT
  - 用于前端展示不同分类的图标标识

- **inherit_platform** (bool) - **【新增】** 是否为继承总站的版面
  - `true`: 版面继承自总站配置
  - `false`: 版面为本地分站独有配置
  - 用于区分版面的来源和权限管理

#### Logo 常量说明
- 新增 10 个版面分类图标常量定义
- 用于标识不同的游戏分类版面
- 前端根据 logo 值显示对应的图标

### 2026-12-21

#### 新增游戏置顶 API (`/operator-game/game/pin-top`)
- **接口类型**: 新增 POST 接口
- **功能**: 将指定游戏置顶到列表最前面，自动处理排序号管理
- **请求参数**:
  - `game_code` (string, 必填) - 要置顶的游戏编码
- **返回类型**: PinTopGameResp
- **智能排序管理**:
  - 排序空间充足时：直接调整目标游戏排序号
  - 排序空间不足时：自动对全部游戏重新排序（10001开始）
- **并发优化**:
  - 大量游戏重排时采用并发处理（最大并发数10）
  - 确保数据库压力可控
  - 实现原子操作：全部成功或全部失败

#### 新增分类置顶 API (`/operator-game/game-category/pin-top`)
- **接口类型**: 新增 POST 接口
- **功能**: 将指定分类置顶到列表最前面，自动处理排序号管理
- **请求参数**:
  - `category_code` (string, 必填) - 要置顶的分类编码
- **返回类型**: PinTopGameCategoryResp
- **智能排序管理**:
  - 排序空间充足时：直接调整目标分类排序号
  - 排序空间不足时：自动对全部分类重新排序（10001开始）

#### 新增厂商置顶 API (`/operator-game/game-provider/pin-top`)
- **接口类型**: 新增 POST 接口
- **功能**: 将指定厂商置顶到列表最前面，自动处理排序号管理
- **请求参数**:
  - `provider_code` (string, 必填) - 要置顶的厂商编码
- **返回类型**: PinTopGameProviderResp
- **智能排序管理**:
  - 排序空间充足时：直接调整目标厂商排序号
  - 排序空间不足时：自动对全部厂商重新排序（10001开始）
- **并发优化**:
  - 大量厂商重排时采用并发处理（最大并发数10）
  - 确保数据库压力可控

#### 新增渠道置顶 API (`/operator-game/game-channel/pin-top`)
- **接口类型**: 新增 POST 接口
- **功能**: 将指定渠道置顶到列表最前面，自动处理排序号管理
- **请求参数**:
  - `channel_code` (string, 必填) - 要置顶的渠道编码
- **返回类型**: PinTopGameChannelResp
- **智能排序管理**:
  - 排序空间充足时：直接调整目标渠道排序号
  - 排序空间不足时：自动对全部渠道重新排序（10001开始）
- **并发优化**:
  - 大量渠道重排时采用并发处理（最大并发数10）
  - 确保数据库压力可控

### 2026-12-11

#### 新增获取筛选选项 API (`/operator-game/game/filter-options`)
- **接口类型**: 新增 GET 接口
- **功能**: 获取游戏筛选所需的分类、厂商、渠道选项列表
- **返回字段**:
  - `category` ([]FilterOption) - 分类选项列表，包含编码和已翻译的名称
  - `provider` ([]FilterOption) - 厂商选项列表，包含编码和已翻译的名称
  - `channel` ([]FilterOption) - 渠道选项列表，包含编码和已翻译的名称
- **特点**:
  - 无需请求参数
  - 返回的名称已进行多语言翻译
  - 适用于前端初始化筛选表单

#### 游戏列表 API (`/operator-game/game/list`)
- **新增请求参数**: `tag_id_list` ([]int64) - 支持按游戏标签ID列表过滤
- **新增返回字段**:
  - `user_code` (string) - 操作员代码
  - `user_name` (string) - 操作员名称

#### 厂商列表 API (`/operator-game/game-provider/list`)
- **新增请求参数**:
  - `channel_code` (string) - 支持按渠道编码过滤
  - `allowed_country_code` (string) - 支持按允许国家编码列表过滤
  - `blocked_country_code` (string) - 支持按受限国家编码列表过滤
- **新增返回字段**:
  - `settings` (GameProviderSettings) - 厂商配置（国家限制等）

#### 渠道列表 API (`/operator-game/game-channel/list`)
- **新增请求参数**:
  - `category_code` (string) - 支持按分类编码过滤
  - `load_type` (int32) - 支持按支持跳转方式过滤（1=内嵌，2=跳转）
- **新增返回字段**:
  - `load_type` (int32) - 加载类型（1=内嵌，2=跳转）

#### 新增游戏标签列表 API (`/operator-game/game-tag/list`)
- **接口类型**: 新增 GET 接口
- **功能**: 获取游戏标签列表，支持分页、模糊搜索和状态筛选
- **请求参数**:
  - `page` (int64) - 页码，默认1
  - `page_size` (int64) - 每页大小，默认15
  - `name` (string) - 标签名称，支持模糊搜索
  - `status` (int32) - 状态筛选，1=正常，2=暂停
- **返回字段**:
  - `list` ([]GameTagInfo) - 标签列表，包含ID、名称、匹配关键字、状态等信息
  - `total` (int64) - 总数
  - `page` (int64) - 当前页码
  - `page_size` (int64) - 每页大小
- **特点**:
  - 支持多语言翻译，返回的标签名称根据当前语言进行翻译
  - 包含匹配关键字列表用于标签匹配
  - 返回操作员信息（代码和名称）

#### 删除 name 入参筛选
- **删除请求参数**:
  - 游戏列表 API: 删除 name 字段（游戏名称模糊搜索）
  - 厂商列表 API: 删除 name 字段（厂商名称模糊搜索）
  - 渠道列表 API: 删除 name 字段（渠道名称模糊搜索）
---

## 通用返回结构

所有接口都遵循统一的返回结构（除了 List 类接口）：

```json
{
  "code": 0,
  "message": "success",
  "data": {}
}
```

### 状态码

| 状态码 | 说明 |
|--------|------|
| 0 | 成功 |
| 非0 | 失败，具体错误信息见 message 字段 |

---

## 认证与授权

所有接口需要在请求头中传入有效的 JWT Token：

```
Authorization: Bearer <token>
```

---
