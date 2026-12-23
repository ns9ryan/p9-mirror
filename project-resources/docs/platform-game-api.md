# Platform Game API 文档

## 概述

Platform Game API 提供游戏、渠道、厂商等相关的管理接口。

---

## 1. 游戏列表 API

### 接口信息
```
GET /platform-game/game/list
```
- **方法**: `GET`
- **权限**: 需要 JWT 认证
- **中间件**: Jwt, ActionLog, Authority

### 请求示例
```
GET /platform-game/game/list?page=1&page_size=15&game_code=game_001&tag_id_list=1,2,3&status=1 HTTP/1.1
Host: api.example.com
Authorization: Bearer <token>
```

### 请求参数 (GameListReq)

| 字段名 | 类型 | 说明 | 必填 | 备注 |
|--------|------|------|------|------|
| page | int64 | 页码 | 否 | 默认1 |
| page_size | int64 | 每页大小 | 否 | 默认15 |
| game_code | string | 游戏编码 | 否 | 精确匹配 |
| category_code | string | 分类编码 | 否 | 分类筛选 |
| provider_code | string | 厂商编码 | 否 | 厂商筛选 |
| channel_code | string | 渠道编码 | 否 | 渠道筛选 |
| **tag_id_list** | []int64 | **游戏标签ID列表** | 否 | **【新增】** 支持多个标签ID过滤 |
| status | int16 | 状态 | 否 | 1=启用，2=禁用 |
| is_deleted | int16 | 软删除 | 否 | 0=未删除(默认)，1=已删除 |
| sort_by | string | 排序字段 | 否 | id/sort_no/created_at |
| sort_order | string | 排序顺序 | 否 | asc/desc |

### 返回数据 (GameListResp)

```json
{
  "list": [
    {
      "id": 1,
      "game_code": "game_001",
      "source_game_code": "source_001",
      "source_provider_key": "provider_key_xxx",
      "name": "{\"default\": \"Game Name\"}",
      "category_name_i18n": "分类名称",
      "provider_name_i18n": "厂商名称",
      "channel_name_i18n": "渠道名称",
      "category_code": "cat_001",
      "provider_code": "provider_001",
      "channel_code": "channel_001",
      "provider_key": "key_xxx",
      "game_currency_info": [
        {
          "currency_code": "CNY",
          "currency_name": "人民币"
        }
      ],
      "image_url": "https://example.com/game.png",
      "sort_no": 1,
      "supports_embed": true,
      "supports_redirect": false,
      "tag_list": [
        {
          "id": 1,
          "name": "标签1"
        }
      ],
      "status": 1,
      "is_deleted": 0,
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
| source_game_code | string | 上游游戏编码 | |
| source_provider_key | string | 上游厂商Key | |
| name | string | 游戏名称 | 多语言JSON |
| category_name_i18n | string | 分类名称 | |
| provider_name_i18n | string | 厂商名称 | |
| channel_name_i18n | string | 渠道名称 | |
| **category_code** | string | **分类编码** | **【新增】** |
| **provider_code** | string | **厂商编码** | **【新增】** |
| **channel_code** | string | **渠道编码** | **【新增】** |
| provider_key | string | 厂商Key | |
| game_currency_info | []GameCurrencyInfo | 游戏币种信息列表 | |
| image_url | string | 游戏图片URL | |
| sort_no | int32 | 排序号 | |
| supports_embed | bool | 是否支持嵌入 | |
| supports_redirect | bool | 是否支持重定向 | |
| tag_list | []GameTag | 游戏标签列表 | |
| status | int16 | 状态 | 1=启用，2=禁用 |
| is_deleted | int16 | 软删除 | 0=正常，1=已删除 |
| created_at | int64 | 创建时间戳 | |
| updated_at | int64 | 更新时间戳 | |
| user_code | string | 操作员代码 | |
| user_name | string | 操作员名称 | |

#### GameTag 结构

| 字段名 | 类型 | 说明 |
|--------|------|------|
| id | int64 | 标签ID |
| name | string | 标签名称 |

#### GameCurrencyInfo 结构

| 字段名 | 类型 | 说明 |
|--------|------|------|
| currency_code | string | 币种Code |
| currency_name | string | 币种名称 |

---

## 2. 厂商列表 API

### 接口信息
```
GET /platform-game/game-provider/list
```
- **方法**: `GET`
- **权限**: 需要 JWT 认证
- **中间件**: Jwt, ActionLog, Authority

### 请求示例
```
GET /platform-game/game-provider/list?page=1&page_size=15&provider_code=provider_001&channel_code=channel_001 HTTP/1.1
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
| **allowed_country_code** | string | **允许国家编码** | 否 | **【新增】** 允许国家过滤 |
| **blocked_country_code** | string | **受限国家编码** | 否 | **【新增】** 受限国家过滤 |
| status | int16 | 状态 | 否 | 1=启用，2=禁用 |
| is_deleted | int16 | 软删除 | 否 | 0=未删除(默认)，1=已删除 |
| sort_by | string | 排序字段 | 否 | id/sort_no/created_at |
| sort_order | string | 排序顺序 | 否 | asc/desc |

### 返回数据 (GameProviderListResp)

```json
{
  "list": [
    {
      "id": 1,
      "provider_code": "provider_001",
      "source_provider_code": "source_provider_001",
      "abbreviation": "PRV",
      "name": "{\"default\": \"Provider Name\"}",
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
      "is_deleted": 0,
      "created_at": 1700000000,
      "updated_at": 1700000000,
      "user_code": "admin",
      "user_name": "管理员"
    }
  ],
  "total": 50
}
```

### 返回字段说明 (GameProviderResp)

| 字段名 | 类型 | 说明 | 备注 |
|--------|------|------|------|
| id | int64 | 厂商ID | |
| provider_code | string | 厂商编码 | |
| **channel_code** | string | **渠道编码** | **【新增】** |
| abbreviation | string | 厂商简称/缩写 | |
| name | string | 厂商名称 | 多语言JSON |
| **channel_name** | string | **渠道名称** | **【新增】** |
| logo_url | string | 厂商Logo URL | |
| sort_no | int32 | 排序号 | |
| status | int16 | 状态 | 1=启用，2=禁用 |
| settings | GameProviderSettings | 厂商配置 | 包含国家限制等 |
| is_deleted | int16 | 软删除 | 0=正常，1=已删除 |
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
GET /platform-game/game-channel/list
```
- **方法**: `GET`
- **权限**: 需要 JWT 认证
- **中间件**: Jwt, ActionLog, Authority

### 请求示例
```
GET /platform-game/game-channel/list?page=1&page_size=15&channel_code=channel_001&category_code=cat_001&provider_code=provider_001&load_type=1 HTTP/1.1
Host: api.example.com
Authorization: Bearer <token>
```

### 请求参数 (GameChannelListReq)

| 字段名 | 类型 | 说明 | 必填 | 备注 |
|--------|------|------|------|------|
| page | int64 | 页码 | 否 | 默认1 |
| page_size | int64 | 每页大小 | 否 | 默认15 |
| channel_code | string | 渠道编码 | 否 | 精确匹配 |
| **category_code** | string | **分类编码** | 否 | **【新增】** 按分类过滤（需要渠道的 category_list 字段包含该分类） |
| **provider_code** | string | **厂商编码** | 否 | **【新增】** 厂商筛选 |
| **load_type** | int32 | **支持跳转方式** | 否 | **【新增】** 1=内嵌，2=跳转 |
| status | int16 | 状态 | 否 | 1=启用，2=禁用 |
| is_deleted | int16 | 软删除 | 否 | 0=未删除(默认)，1=已删除 |
| sort_by | string | 排序字段 | 否 | id/sort_no/created_at |
| sort_order | string | 排序顺序 | 否 | asc/desc |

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
          "code": "cat_001",
          "name": "分类1"
        },
        {
          "code": "cat_002",
          "name": "分类2"
        }
      ],
      "name": "{\"default\": \"Channel Name\"}",
      "sort_no": 1,
      "load_type": 1,
      "status": 1,
      "is_deleted": 0,
      "created_at": 1700000000,
      "updated_at": 1700000000,
      "user_code": "admin",
      "user_name": "管理员"
    }
  ],
  "total": 20
}
```

### 返回字段说明 (GameChannelResp)

| 字段名 | 类型 | 说明 | 备注 |
|--------|------|------|------|
| id | int64 | 渠道ID | |
| channel_code | string | 渠道编码 | |
| provider_count | int32 | 该渠道的供应商数量 | |
| game_count | int32 | 该渠道的游戏数量 | |
| category_list | []CategoryInfo | 该渠道的游戏分类列表 | |
| name | string | 渠道名称 | 多语言JSON |
| sort_no | int32 | 排序号 | |
| **load_type** | int32 | **支持跳转方式** | **【新增】** 1=内嵌，2=跳转 |
| status | int16 | 状态 | 1=启用，2=禁用 |
| is_deleted | int16 | 软删除 | 0=正常，1=已删除 |
| created_at | int64 | 创建时间戳 | |
| updated_at | int64 | 更新时间戳 | |
| user_code | string | 操作员代码 | |
| user_name | string | 操作员名称 | |

#### CategoryInfo 结构

| 字段名 | 类型 | 说明 |
|--------|------|------|
| code | string | 分类编码 |
| name | string | 分类名称 |

---

## 变更记录

### 2026-12-21

#### 新增置顶接口
- **游戏置顶** (`POST /platform-game/game/pin-top`) - 将指定游戏置顶，根据 sort_no 最小值决定排序策略
- **分类置顶** (`POST /platform-game/game-category/pin-top`) - 将指定分类置顶，根据 sort_no 最小值决定排序策略
- **厂商置顶** (`POST /platform-game/game-provider/pin-top`) - 将指定厂商置顶，根据 sort_no 最小值决定排序策略
- **渠道置顶** (`POST /platform-game/game-channel/pin-top`) - 将指定渠道置顶，根据 sort_no 最小值决定排序策略

**置顶逻辑说明**：
- 置顶时获取 sort_no 最小的记录
- 若最小 sort_no <= 1，则所有数据重新排序（10001、10002、10003...）
- 若最小 sort_no > 1，则将指定数据的 sort_no 设置为 (最小sort_no - 1)

### 2026-12-11

#### 游戏列表 API (`/platform-game/game/list`)
- **新增请求参数**: `tag_id_list` ([]int64) - 支持按游戏标签ID列表过滤
- **新增返回字段**:
  - `category_code` (string) - 分类编码
  - `provider_code` (string) - 厂商编码
  - `channel_code` (string) - 渠道编码

#### 厂商列表 API (`/platform-game/game-provider/list`)
- **新增请求参数**:
  - `channel_code` (string) - 支持按渠道编码过滤
  - `allowed_country_code` (string) - 支持按允许国家编码过滤
  - `blocked_country_code` (string) - 支持按受限国家编码过滤

#### 渠道列表 API (`/platform-game/game-channel/list`)
- **新增请求参数**:
  - `category_code` (string) - 支持按分类编码过滤（基于 category_list 字段）
  - `load_type` (int32) - 支持按支持跳转方式过滤（1=内嵌，2=跳转）
- **新增返回字段**:
  - `load_type` (int32) - 支持跳转方式（1=内嵌，2=跳转）

#### 删除 name 入参筛选
- **删除请求参数**:
  - 游戏列表 API: 删除 name 字段（游戏名称模糊搜索）
  - 厂商列表 API: 删除 name 字段（厂商名称模糊搜索）
  - 渠道列表 API: 删除 name 字段（渠道名称模糊搜索）
---

## 4. 游戏置顶 API

### 接口信息
```
POST /platform-game/game/pin-top
```
- **方法**: `POST`
- **权限**: 需要 JWT 认证
- **中间件**: Jwt, ActionLog, Authority

### 功能说明

将指定游戏置顶，调整其 sort_no 排序值。逻辑如下：
1. 获取 sort_no 最小的游戏记录
2. 判断该记录的 sort_no 是否 <= 1
3. 若 <= 1：所有游戏重新排序（sort_no 分别设为 10001、10002、10003...）
4. 否则：将指定游戏的 sort_no 设置为 (最小sort_no - 1)

### 请求示例
```
POST /platform-game/game/pin-top HTTP/1.1
Host: api.example.com
Authorization: Bearer <token>
Content-Type: application/json

{
  "game_code": "game_001"
}
```

### 请求参数 (PinTopGameReq)

| 字段名 | 类型 | 说明 | 必填 |
|--------|------|------|------|
| game_code | string | 游戏编码 | 是 |

### 返回数据

```json
{
  "code": 0,
  "message": "Game game_001 pinned to top"
}
```

---

## 5. 分类置顶 API

### 接口信息
```
POST /platform-game/game-category/pin-top
```
- **方法**: `POST`
- **权限**: 需要 JWT 认证
- **中间件**: Jwt, ActionLog, Authority

### 功能说明

将指定游戏分类置顶，调整其 sort_no 排序值。逻辑如下：
1. 获取 sort_no 最小的分类记录
2. 判断该记录的 sort_no 是否 <= 1
3. 若 <= 1：所有分类重新排序（sort_no 分别设为 10001、10002、10003...）
4. 否则：将指定分类的 sort_no 设置为 (最小sort_no - 1)

### 请求示例
```
POST /platform-game/game-category/pin-top HTTP/1.1
Host: api.example.com
Authorization: Bearer <token>
Content-Type: application/json

{
  "category_code": "cat_001"
}
```

### 请求参数 (PinTopGameCategoryReq)

| 字段名 | 类型 | 说明 | 必填 |
|--------|------|------|------|
| category_code | string | 分类编码 | 是 |

### 返回数据

```json
{
  "code": 0,
  "message": "Category cat_001 pinned to top"
}
```

---

## 6. 厂商置顶 API

### 接口信息
```
POST /platform-game/game-provider/pin-top
```
- **方法**: `POST`
- **权限**: 需要 JWT 认证
- **中间件**: Jwt, ActionLog, Authority

### 功能说明

将指定游戏厂商置顶，调整其 sort_no 排序值。逻辑如下：
1. 获取 sort_no 最小的厂商记录
2. 判断该记录的 sort_no 是否 <= 1
3. 若 <= 1：所有厂商重新排序（sort_no 分别设为 10001、10002、10003...）
4. 否则：将指定厂商的 sort_no 设置为 (最小sort_no - 1)

### 请求示例
```
POST /platform-game/game-provider/pin-top HTTP/1.1
Host: api.example.com
Authorization: Bearer <token>
Content-Type: application/json

{
  "provider_code": "provider_001"
}
```

### 请求参数 (PinTopGameProviderReq)

| 字段名 | 类型 | 说明 | 必填 |
|--------|------|------|------|
| provider_code | string | 厂商编码 | 是 |

### 返回数据

```json
{
  "code": 0,
  "message": "Provider provider_001 pinned to top"
}
```

---

## 7. 渠道置顶 API

### 接口信息
```
POST /platform-game/game-channel/pin-top
```
- **方法**: `POST`
- **权限**: 需要 JWT 认证
- **中间件**: Jwt, ActionLog, Authority

### 功能说明

将指定游戏渠道置顶，调整其 sort_no 排序值。逻辑如下：
1. 获取 sort_no 最小的渠道记录
2. 判断该记录的 sort_no 是否 <= 1
3. 若 <= 1：所有渠道重新排序（sort_no 分别设为 10001、10002、10003...）
4. 否则：将指定渠道的 sort_no 设置为 (最小sort_no - 1)

### 请求示例
```
POST /platform-game/game-channel/pin-top HTTP/1.1
Host: api.example.com
Authorization: Bearer <token>
Content-Type: application/json

{
  "channel_code": "channel_001"
}
```

### 请求参数 (PinTopGameChannelReq)

| 字段名 | 类型 | 说明 | 必填 |
|--------|------|------|------|
| channel_code | string | 渠道编码 | 是 |

### 返回数据

```json
{
  "code": 0,
  "message": "Channel channel_001 pinned to top"
}
```

---

## 8. 标签置顶 API

### 接口信息
```
POST /platform-game/game-tag/pin-top
```
- **方法**: `POST`
- **权限**: 需要 JWT 认证
- **中间件**: Jwt, ActionLog, Authority

### 功能说明

将指定游戏标签置顶，调整其 sort_no 排序值。逻辑如下：
1. 获取 sort_no 最小的标签记录
2. 判断该记录的 sort_no 是否 <= 1
3. 若 <= 1：所有标签重新排序（sort_no 分别设为 10001、10002、10003...）
4. 否则：将指定标签的 sort_no 设置为 (最小sort_no - 1)

### 请求示例
```
POST /platform-game/game-tag/pin-top HTTP/1.1
Host: api.example.com
Authorization: Bearer <token>
Content-Type: application/json

{
  "tag_id": 1
}
```

### 请求参数 (PinTopGameTagReq)

| 字段名 | 类型 | 说明 | 必填 |
|--------|------|------|------|
| tag_id | int64 | 标签ID | 是 |

### 返回数据

```json
{
  "code": 0,
  "message": "Tag 1 pinned to top"
}
```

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
