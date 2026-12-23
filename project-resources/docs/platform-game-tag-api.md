# Platform Game Tag API 文档

## 基本信息

- **基础 URL**: `http://192.168.10.220:18003`
- **API 前缀**: `/platform-game/game-tag`
- **认证方式**: JWT Token (Header: Authorization)
- **中间件**: Jwt, ActionLog, Authority

---

## 数据模型

### GameTagInfo (游戏标签信息)
```json
{
  "id": 1,
  "name": "热门游戏",
  "name_i18n": "{\"en\":\"Popular Games\",\"zh-TW\":\"熱門遊戲\"}",
  "match_keywords": ["热门", "推荐"],
  "sort_no": 100,
  "status": 1,
  "game_count": 50,
  "source": "{}",
  "deleted_at": 0,
  "user_code": "admin",
  "user_name": "管理员",
  "created_at": 1700000000000,
  "updated_at": 1700000000000
}
```

**字段说明**:
- `id` (int64): 标签ID
- `name` (string): 标签名称
- `name_i18n` (string): 【新增】标签名称（多语言JSON）
- `match_keywords` (string[]): 匹配关键字列表
- `sort_no` (int64): 排序号
- `status` (int64): 状态 (1=正常, 2=暂停)
- `game_count` (int64): 关联游戏数量
- `source` (string): 源数据（JSON字符串）
- `deleted_at` (int32): 软删除时间戳 (0表示未删除)
- `user_code` (string): 操作员代码
- `user_name` (string): 操作员名称
- `created_at` (int64): 创建时间戳 (毫秒)
- `updated_at` (int64): 更新时间戳 (毫秒)

### TagGameCheckItem (游戏勾选项 - 创建/更新用)
```json
{
  "code": "GAME001",
  "category_code": "SLOT",
  "provider_code": "PROVIDER001",
  "check_status": 1
}
```

**字段说明**:
- `code` (string): 游戏编码
- `category_code` (string): 分类代码
- `provider_code` (string): 供应商代码
- `check_status` (int32): 勾选状态 (1=勾选, 2=未勾选)

### TagGameCheckItemWithName (游戏勾选项详情 - 返回结果用)
```json
{
  "code": "GAME001",
  "name": "金瓜老虎机",
  "check_status": 1
}
```

**字段说明**:
- `code` (string): 游戏编码
- `name` (string): 游戏名称
- `check_status` (int32): 勾选状态 (1=勾选, 2=未勾选)

### GameName
```json
{
  "code": "GAME001",
  "name": "金瓜老虎机"
}
```

### TagGameProviderDetail
```json
{
  "provider_code": "PROVIDER001",
  "provider_settings": {
    "allowed_countries": ["CN"],
    "blocked_countries": []
  },
  "game_list": [
    {"code": "GAME001", "name": "金瓜老虎机"},
    {"code": "GAME002", "name": "钻石老虎机"}
  ]
}
```

### TagGameRelationDetail
```json
{
  "category_code": "SLOT",
  "provider_list": [
    {
      "provider_code": "PROVIDER001",
      "provider_settings": {...},
      "game_list": [...]
    }
  ]
}
```

---

## API 接口

### 1. 获取游戏标签列表

**请求**:
- **方法**: GET
- **路径**: `/list`
- **完整 URL**: `GET http://192.168.10.220:18003/platform-game/game-tag/list`

**查询参数**:
| 参数名 | 类型 | 必需 | 说明 | 示例 |
|--------|------|------|------|------|
| page | int32 | 否 | 页码（默认1） | 1 |
| page_size | int32 | 否 | 每页大小（默认20，最大1000） | 20 |
| name | string | 否 | 标签名称（模糊搜索） | 热门 |
| status | int32 | 否 | 状态筛选 (1=启用, 2=禁用) | 1 |
| is_deleted | int32 | 否 | 软删除筛选 (0=未删除, 1=已删除) | 0 |

**请求示例**:
```bash
curl -X GET "http://192.168.10.220:18003/platform-game/game-tag/list?page=1&page_size=20&name=热门&status=1" \
  -H "Authorization: Bearer YOUR_JWT_TOKEN"
```

**响应示例**:
```json
{
  "items": [
    {
      "id": 1,
      "name": "热门游戏",
      "name_i18n": "{\"en\":\"Popular Games\",\"zh-TW\":\"熱門遊戲\"}",
      "match_keywords": ["热门", "推荐"],
      "sort_no": 100,
      "status": 1,
      "game_count": 50,
      "source": "{}",
      "deleted_at": 0,
      "user_code": "admin",
      "user_name": "管理员",
      "created_at": 1700000000000,
      "updated_at": 1700000000000
    }
  ],
  "total": 1,
  "page": 1,
  "page_size": 20
}
```

**响应字段**:
- `items` (GameTagInfo[]): 标签列表
- `total` (int64): 总数
- `page` (int32): 当前页
- `page_size` (int32): 每页大小

**状态码**: 200 (成功)

---

### 2. 获取游戏标签详情

**请求**:
- **方法**: GET
- **路径**: `/get`
- **完整 URL**: `GET http://192.168.10.220:18003/platform-game/game-tag/get`

**查询参数**:
| 参数名 | 类型 | 必需 | 说明 | 示例 |
|--------|------|------|------|------|
| tag_id | int32 | 是 | 标签ID | 1 |
| game_check_page | int32 | 否 | 游戏勾选列表页码（默认1） | 1 |
| game_check_page_size | int32 | 否 | 游戏勾选列表每页大小（默认10，最大1000） | 10 |
| game_check_status | int32 | 否 | 游戏勾选状态筛选 (1=勾选, 2=未勾选) | 1 |
| game_check_category_code | string | 否 | 按分类筛选 | SLOT |
| game_check_provider_code | string | 否 | 按供应商筛选 | PROVIDER001 |

**请求示例**:
```bash
curl -X GET "http://192.168.10.220:18003/platform-game/game-tag/get?tag_id=1&game_check_page=1&game_check_page_size=10" \
  -H "Authorization: Bearer YOUR_JWT_TOKEN"
```

**响应示例**:
```json
{
  "item": {
    "id": 1,
    "name": "热门游戏",
    "name_i18n": "{\"en\":\"Popular Games\",\"zh-TW\":\"熱門遊戲\"}",
    "match_keywords": ["热门", "推荐"],
    "sort_no": 100,
    "status": 1,
    "game_count": 50,
    "source": "{}",
    "deleted_at": 0,
    "user_code": "admin",
    "user_name": "管理员",
    "created_at": 1700000000000,
    "updated_at": 1700000000000
  },
  "game_check_list": [
    {
      "code": "GAME001",
      "name": "金瓜老虎机",
      "check_status": 1
    },
    {
      "code": "GAME002",
      "name": "钻石老虎机",
      "check_status": 2
    }
  ],
  "game_check_total": 50,
  "game_check_page": 1,
  "game_check_page_size": 10
}
```

**响应字段**:
- `item` (GameTagInfo): 标签信息
- `game_check_list` (TagGameCheckItemWithName[]): 游戏勾选列表
- `game_check_total` (int64): 游戏总数
- `game_check_page` (int32): 当前页
- `game_check_page_size` (int32): 每页大小

**状态码**: 200 (成功)

---

### 3. 创建游戏标签

**请求**:
- **方法**: POST
- **路径**: `/create`
- **完整 URL**: `POST http://192.168.10.220:18003/platform-game/game-tag/create`
- **Content-Type**: application/json

**请求体参数**:
| 参数名 | 类型 | 必需 | 说明 | 示例 |
|--------|------|------|------|------|
| name | string | 是 | 标签名称 | 热门游戏 |
| name_i18n | string | 否 | 【新增】标签名称（多语言JSON） | {"en":"Popular Games","zh-TW":"熱門遊戲"} |
| match_keywords | string[] | 否 | 匹配关键字列表 | ["热门", "推荐"] |
| sort_no | int64 | 否 | 排序号 | 100 |
| status | int64 | 否 | 状态 (1=启用, 2=禁用, 默认1) | 1 |
| game_check_list | TagGameCheckItem[] | 否 | 游戏勾选列表 | [...] |

**请求示例**:
```bash
curl -X POST "http://192.168.10.220:18003/platform-game/game-tag/create" \
  -H "Authorization: Bearer YOUR_JWT_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "name": "热门游戏",
    "name_i18n": "{\"en\":\"Popular Games\",\"zh-TW\":\"熱門遊戲\"}",
    "match_keywords": ["热门", "推荐"],
    "sort_no": 100,
    "status": 1,
    "game_check_list": [
      {
        "code": "GAME001",
        "category_code": "SLOT",
        "provider_code": "PROVIDER001",
        "check_status": 1
      }
    ]
  }'
```

**响应示例**:
```json
{
  "code": 0,
  "message": "success",
  "data": {
    "id": 1,
    "name": "热门游戏",
    "name_i18n": "{\"en\":\"Popular Games\",\"zh-TW\":\"熱門遊戲\"}",
    "match_keywords": ["热门", "推荐"],
    "sort_no": 100,
    "status": 1,
    "game_count": 1,
    "source": "{}",
    "deleted_at": 0,
    "user_code": "admin",
    "user_name": "管理员",
    "created_at": 1700000000000,
    "updated_at": 1700000000000
  }
}
```

**响应字段**:
- `code` (int32): 状态码 (0=成功, 其他=失败)
- `message` (string): 提示信息
- `data` (GameTagInfo): 创建的标签信息

**状态码**: 200 (成功)

---

### 4. 更新游戏标签

**请求**:
- **方法**: POST
- **路径**: `/update`
- **完整 URL**: `POST http://192.168.10.220:18003/platform-game/game-tag/update`
- **Content-Type**: application/json

**请求体参数**:
| 参数名 | 类型 | 必需 | 说明 | 示例 |
|--------|------|------|------|------|
| id | int64 | 是 | 标签ID | 1 |
| name | string | 否 | 标签名称 | 热门游戏 |
| name_i18n | string | 否 | 【新增】标签名称（多语言JSON） | {"en-US":"Popular Games","zh-TW":"熱門遊戲"} |
| match_keywords | string[] | 否 | 匹配关键字列表 | ["热门", "推荐"] |
| sort_no | int64 | 否 | 排序号 | 100 |
| status | int64 | 否 | 状态 (1=启用, 2=禁用) | 1 |
| game_check_list | TagGameCheckItem[] | 否 | 游戏勾选列表 | [...] |

**请求示例**:
```bash
curl -X POST "http://192.168.10.220:18003/platform-game/game-tag/update" \
  -H "Authorization: Bearer YOUR_JWT_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "id": 1,
    "name": "热门游戏",
    "match_keywords": ["热门", "推荐"],
    "sort_no": 100,
    "status": 1,
    "game_check_list": [
      {
        "code": "GAME001",
        "category_code": "SLOT",
        "provider_code": "PROVIDER001",
        "check_status": 1
      },
      {
        "code": "GAME002",
        "category_code": "SLOT",
        "provider_code": "PROVIDER001",
        "check_status": 2
      }
    ]
  }'
```

**响应示例**:
```json
{
  "code": 0,
  "message": "success",
  "data": {
    "id": 1,
    "name": "热门游戏",
    "match_keywords": ["热门", "推荐"],
    "sort_no": 100,
    "status": 1,
    "game_count": 2,
    "source": "{}",
    "deleted_at": 0,
    "user_code": "admin",
    "user_name": "管理员",
    "created_at": 1700000000000,
    "updated_at": 1700000000000
  }
}
```

**响应字段**:
- `code` (int32): 状态码 (0=成功, 其他=失败)
- `message` (string): 提示信息
- `data` (GameTagInfo): 更新后的标签信息

**状态码**: 200 (成功)

---

### 5. 删除游戏标签 (软删除)

**请求**:
- **方法**: POST
- **路径**: `/delete`
- **完整 URL**: `POST http://192.168.10.220:18003/platform-game/game-tag/delete`
- **Content-Type**: application/json

**请求体参数**:
| 参数名 | 类型 | 必需 | 说明 | 示例 |
|--------|------|------|------|------|
| id | int64 | 是 | 标签ID | 1 |

**请求示例**:
```bash
curl -X POST "http://192.168.10.220:18003/platform-game/game-tag/delete" \
  -H "Authorization: Bearer YOUR_JWT_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "id": 1
  }'
```

**响应示例**:
```json
{
  "code": 0,
  "message": "success"
}
```

**响应字段**:
- `code` (int32): 状态码 (0=成功, 其他=失败)
- `message` (string): 提示信息

**状态码**: 200 (成功)

---

### 6. 获取游戏标签关联关系详情

**请求**:
- **方法**: GET
- **路径**: `/relation-detail`
- **完整 URL**: `GET http://192.168.10.220:18003/platform-game/game-tag/relation-detail`
- **场景**: 是用于后台中“游戏管理-首页版面-编辑”所需要的列表，参照v1版本中“系统设置-首页版面管理-编辑”的关联游戏列表展示

**查询参数**:
| 参数名 | 类型 | 必需 | 说明 | 示例 |
|--------|------|------|------|------|
| tag_id | int64 | 是 | 标签ID | 1 |

**请求示例**:
```bash
curl -X GET "http://192.168.10.220:18003/platform-game/game-tag/relation-detail?tag_id=1" \
  -H "Authorization: Bearer YOUR_JWT_TOKEN"
```

**响应示例**:
```json
{
  "code": 0,
  "message": "success",
  "items": [
    {
      "category_code": "SLOT",
      "provider_list": [
        {
          "provider_code": "PROVIDER001",
          "provider_settings": {
            "allowed_countries": ["CN"],
            "blocked_countries": []
          },
          "game_list": [
            {
              "code": "GAME001",
              "name": "金瓜老虎机"
            },
            {
              "code": "GAME002",
              "name": "钻石老虎机"
            }
          ]
        }
      ]
    },
    {
      "category_code": "BACCARAT",
      "provider_list": [...]
    }
  ]
}
```

**响应字段**:
- `code` (int32): 状态码 (0=成功, 其他=失败)
- `message` (string): 提示信息
- `items` (TagGameRelationDetail[]): 游戏标签关联关系列表

**状态码**: 200 (成功)

---

## 错误处理

所有 API 返回的错误响应格式一致，包含 `code` 和 `message` 字段：

```json
{
  "code": 400,
  "message": "参数错误或服务异常"
}
```

**常见错误码**:
| 错误码 | 说明 |
|--------|------|
| 0 | 成功 |
| 400 | 请求参数错误 |
| 401 | 未授权（JWT 无效或过期） |
| 403 | 禁止访问（权限不足） |
| 404 | 资源不存在 |
| 500 | 服务器内部错误 |

---

## 认证

所有请求都需要在 Header 中携带有效的 JWT Token：

```bash
Authorization: Bearer <your_jwt_token>
```

获取 JWT Token 的方式请参考系统登录 API 文档。

---

## 限制和规范

1. **分页限制**:
   - `page_size` 最大值为 1000
   - `page` 最小值为 1

2. **速率限制**:
   - 单个用户每分钟最多 100 次请求
   - 单个 IP 每分钟最多 1000 次请求

3. **数据长度限制**:
   - `name` 字段最长 100 个字符
   - `match_keywords` 数组最多 10 个元素，每个元素最长 50 个字符

4. **时间戳格式**:
   - 所有时间戳均为毫秒级 Unix 时间戳

---

## 更新日志

### v2.0 (2026-12-08)
- 重构游戏勾选功能，支持游戏详情展示
- 新增 `GameCheckList` 参数，支持游戏勾选管理
- 新增 `relation-detail` 接口获取关联关系详情
- 优化响应结构，新增 `code` 和 `message` 字段
- 新增游戏数量统计字段 `game_count`
