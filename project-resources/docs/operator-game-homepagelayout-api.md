# Operator Game Homepage Layout API 文档

## 基本信息

- **基础 URL**: `http://192.168.10.220:38003`
- **API 前缀**: `/operator-game/homepage-layout`
- **认证方式**: JWT Token (Header: Authorization)
- **中间件**: Jwt, ActionLog, Authority

---

## 数据模型

### GameHomepageLayoutResp (版面信息)
```json
{
  "id": 1,
  "code": "homepage_layout_001",
  "status": 1,
  "sections": [
    {
      "section_code": "section_001",
      "component_type": "game_grid",
      "name_i18n": {"en": "Popular Games", "zh": "热门游戏"},
      "sort_no": 1,
      "status": 1,
      "config": [
        {
          "double_display": false,
          "exclusive_provider": {
            "image": "https://example.com/image.png",
            "category_code": "SLOT",
            "provider_code": "PROVIDER001",
            "channel_code": "CHANNEL001",
            "game_code": "GAME001",
            "status": true
          }
        }
      ],
      "games": [
        {
          "game_code": "GAME001",
          "sort_no": 1
        }
      ],
      "activities": [
        {
          "activity_id": "activity_001",
          "sort_no": 1
        }
      ]
    }
  ],
  "user_code": "admin",
  "user_name": "管理员",
  "created_at": 1700000000000,
  "updated_at": 1700000000000
}
```

**字段说明**:
- `id` (int64): 版面ID
- `code` (string): 版面编码
- `status` (int32): 状态 (1=启用, 2=禁用)
- `sections` (SectionResp[]): 版面组件列表
- `user_code` (string): 操作员代码
- `user_name` (string): 操作员名称
- `created_at` (int64): 创建时间戳 (毫秒)
- `updated_at` (int64): 更新时间戳 (毫秒)

### SectionResp (版面组件信息)
```json
{
  "section_code": "section_001",
  "component_type": "game_grid",
  "name_i18n": {"en": "Popular Games", "zh": "热门游戏"},
  "sort_no": 1,
  "status": 1,
  "config": [...],
  "games": [...],
  "activities": [...]
}
```

**字段说明**:
- `section_code` (string): 版面编码
- `component_type` (string): 组件类型
- `name_i18n` (map[string]string): 多语言名称
- `sort_no` (int64): 排序号
- `status` (int32): 状态 (1=启用, 2=禁用)
- `config` (SectionConfigResp[]): 版面配置列表
- `games` (SectionGameResp[]): 版面游戏列表
- `activities` (SectionActivityResp[]): 版面活动列表

### SectionConfigResp (版面配置)
```json
{
  "double_display": false,
  "exclusive_provider": {
    "image": "https://example.com/image.png",
    "category_code": "SLOT",
    "provider_code": "PROVIDER001",
    "channel_code": "CHANNEL001",
    "game_code": "GAME001",
    "status": true
  }
}
```

**字段说明**:
- `double_display` (bool): 双列展示设置
- `exclusive_provider` (ExclusiveProviderSettingResp): 独享厂商设置

### ExclusiveProviderSettingResp (独享厂商设置)
```json
{
  "image": "https://example.com/image.png",
  "category_code": "SLOT",
  "provider_code": "PROVIDER001",
  "channel_code": "CHANNEL001",
  "game_code": "GAME001",
  "status": true
}
```

**字段说明**:
- `image` (string): 图片URL
- `category_code` (string): 分类编码
- `provider_code` (string): 厂商编码
- `channel_code` (string): 渠道编码
- `game_code` (string): 游戏编码
- `status` (bool): 状态

### SectionGameResp (版面游戏)
```json
{
  "game_code": "GAME001",
  "sort_no": 1
}
```

**字段说明**:
- `game_code` (string): 游戏编码
- `sort_no` (int64): 排序号

### SectionActivityResp (版面活动)
```json
{
  "activity_id": "activity_001",
  "sort_no": 1
}
```

**字段说明**:
- `activity_id` (string): 活动ID
- `sort_no` (int64): 排序号

---

## API 接口

### 1. 获取版面列表

**请求**:
- **方法**: GET
- **路径**: `/list`
- **完整 URL**: `GET http://192.168.10.220:18001/operator-game/homepage-layout/list`

**查询参数**:
| 参数名 | 类型 | 必需 | 说明 | 示例 |
|--------|------|------|------|------|
| page | int64 | 否 | 页码（默认1） | 1 |
| page_size | int64 | 否 | 每页大小（默认15） | 15 |
| code | string | 否 | 版面编码 | homepage_layout_001 |
| status | int16 | 否 | 状态筛选 (1=启用, 2=禁用) | 1 |

**请求示例**:
```bash
curl -X GET "http://192.168.10.220:18001/operator-game/homepage-layout/list?page=1&page_size=15&code=homepage_layout_001&status=1" \
  -H "Authorization: Bearer YOUR_JWT_TOKEN"
```

**响应示例**:
```json
{
  "list": [
    {
      "id": 1,
      "code": "homepage_layout_001",
      "status": 1,
      "sections": [...],
      "user_code": "admin",
      "user_name": "管理员",
      "created_at": 1700000000000,
      "updated_at": 1700000000000
    }
  ],
  "total": 1,
  "page": 1,
  "page_size": 15
}
```

**响应字段**:
- `list` (GameHomepageLayoutResp[]): 版面列表
- `total` (int64): 总数
- `page` (int32): 当前页
- `page_size` (int32): 每页大小

**状态码**: 200 (成功)

---

### 2. 获取版面详情

**请求**:
- **方法**: GET
- **路径**: `/get`
- **完整 URL**: `GET http://192.168.10.220:18001/operator-game/homepage-layout/get`

**查询参数**:
| 参数名 | 类型 | 必需 | 说明 | 示例 |
|--------|------|------|------|------|
| id | int64 | 是 | 版面ID | 1 |

**请求示例**:
```bash
curl -X GET "http://192.168.10.220:18001/operator-game/homepage-layout/get?id=1" \
  -H "Authorization: Bearer YOUR_JWT_TOKEN"
```

**响应示例**:
```json
{
  "id": 1,
  "code": "homepage_layout_001",
  "status": 1,
  "sections": [
    {
      "section_code": "section_001",
      "component_type": "game_grid",
      "name_i18n": {"en": "Popular Games", "zh": "热门游戏"},
      "sort_no": 1,
      "status": 1,
      "config": [
        {
          "double_display": false,
          "exclusive_provider": {
            "image": "https://example.com/image.png",
            "category_code": "SLOT",
            "provider_code": "PROVIDER001",
            "channel_code": "CHANNEL001",
            "game_code": "GAME001",
            "status": true
          }
        }
      ],
      "games": [
        {
          "game_code": "GAME001",
          "sort_no": 1
        }
      ],
      "activities": [
        {
          "activity_id": "activity_001",
          "sort_no": 1
        }
      ]
    }
  ],
  "user_code": "admin",
  "user_name": "管理员",
  "created_at": 1700000000000,
  "updated_at": 1700000000000
}
```

**状态码**: 200 (成功)

---

### 3. 更新版面

**请求**:
- **方法**: POST
- **路径**: `/update`
- **完整 URL**: `POST http://192.168.10.220:18001/operator-game/homepage-layout/update`

**请求体 (application/json)**:
| 字段名 | 类型 | 必需 | 说明 | 示例 |
|--------|------|------|------|------|
| id | int64 | 是 | 版面ID | 1 |
| status | int16 | 否 | 状态：1启用/2禁用 | 1 |
| sections | SectionResp[] | 否 | 版面组件 | [...] |

**请求示例**:
```bash
curl -X POST "http://192.168.10.220:18001/operator-game/homepage-layout/update" \
  -H "Authorization: Bearer YOUR_JWT_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "id": 1,
    "status": 1,
    "sections": [
      {
        "section_code": "section_001",
        "component_type": "game_grid",
        "name_i18n": {"en": "Popular Games", "zh": "热门游戏"},
        "sort_no": 1,
        "status": 1,
        "config": [
          {
            "double_display": false,
            "exclusive_provider": {
              "image": "https://example.com/image.png",
              "category_code": "SLOT",
              "provider_code": "PROVIDER001",
              "channel_code": "CHANNEL001",
              "game_code": "GAME001",
              "status": true
            }
          }
        ],
        "games": [
          {
            "game_code": "GAME001",
            "sort_no": 1
          }
        ],
        "activities": [
          {
            "activity_id": "activity_001",
            "sort_no": 1
          }
        ]
      }
    ]
  }'
```

**响应示例**:
```json
{
  "id": 1,
  "code": "homepage_layout_001",
  "status": 1,
  "sections": [...],
  "user_code": "admin",
  "user_name": "管理员",
  "created_at": 1700000000000,
  "updated_at": 1700000000000
}
```

**状态码**: 200 (成功)
