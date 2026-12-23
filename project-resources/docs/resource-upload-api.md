# 总站、分站统一图片上传

上传创建 OSS 对象并返回预览 URL 和对象 Key，不自动保存业务配置，也不删除旧图片。VIP 等级、头像记录和网站设置仍通过原保存接口处理。

## 地址与认证

| 入口 | 当前开发环境示例 | 登录身份 |
| --- | --- | --- |
| 总站 | `POST http://192.168.10.220:18001/resource/upload` | 总站后台 Token |
| 分站 | `POST http://192.168.10.220:38010/resource/upload` | 对应分站后台 Token |

换环境时使用实际 API 地址。请求头为 `Authorization: Bearer <access_token>`，可附 `X-Lang: zh-CN`。Body 选择 form-data，让客户端生成带 boundary 的 Content-Type。

账号需要本站 `POST /resource/upload` 及对应 OSS 的 `POST /p9/oss/file/upload` 权限。默认头像、头像框和 VIP 保存前还会通过 OSS 校验素材引用，需要 `GET /p9/oss/url/detail` 权限。目录登记不等于角色已授权。

## 上传字段

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `file` | File | 是 | 唯一图片文件，不是路径或 URL 文本 |
| `scene` | Text | 否 | 图片用途名称；省略或空白使用 `image` |

场景统一去除首尾空白并转小写，以小写字母开头，最长 64 字符，允许数字、下划线和短横线。可以直接使用 `event_banner`、`oo` 等新名称，不需要后端增加白名单。

**上传不再提交 `min_level`。** 也不提交 `operator_code`、`group_no`、`id`、桶名或路径。额外字段、重复字段及多个文件会被拒绝。站点由 Token 决定，前端不能指定其他站点。

## 图片限制

所有场景支持完整 PNG、JPG、JPEG，后缀必须与真实格式一致，不缩放或转码。损坏、截断、空文件和非图片会被拒绝。头像框不再附加中心透明或图案检查。

实际限制读取 OSS 生效的 YAML 或 Etcd 配置。仓库主 YAML 的规格为：

| 场景示例 | 固定宽高 | 单文件上限 |
| --- | --- | --- |
| `vipicon` | 115x165 | 200 KiB |
| `default_avatar` | 200x200 | 200 KiB |
| `default_avatar_frame` | 145x145 | 200 KiB |
| `logo`、`image` | 不固定 | 32 MiB |
| 未配置的新场景 | 不固定 | 32 MiB |

以上数字可由 OSS 配置调整，前端应以实际交付配置为准。默认最大宽高为 4096，总像素最多 16777216。后台文件传输最多 32 MiB，另有 64 KiB 表单开销；同时受 OSS 和网关上限约束。

## 路径与业务保存

| 场景 | 总站新 Key 示例 | 分站新 Key 示例 |
| --- | --- | --- |
| `image` | `public/platform/image/日期/随机名.png` | `public/operator/image/站点编码/日期/随机名.png` |
| 未登记专用目录的 `event_banner` | `public/platform/event_banner/日期/随机名.png` | `public/operator/event_banner/站点编码/日期/随机名.png` |
| 已登记专用目录的 `oo` | `oo-platform/日期/随机名.png` | `oo-operator/站点编码/日期/随机名.png` |
| `vipicon` | `vipicon-platform/日期/随机名.png` | `vipicon-operator/站点编码/日期/随机名.png` |
| `default_avatar` | `avatar-resource/avatars/随机名.png` | `avatar-resource/avatars/站点编码/随机名.png` |
| `default_avatar_frame` | `avatar-resource/avatar-frames/随机名.png` | `avatar-resource/avatar-frames/站点编码/随机名.png` |
| `logo` | `logo-platform/日期/随机名.png` | `logo-operator/站点编码/日期/随机名.png` |

后缀按实际格式生成。前端直接使用返回值，不根据场景拼目录或文件名。新增专用路径只在 OSS 代码登记；普通场景无需后端改代码。

只有在`oss/common/object/object.go`的`siteImageScenes`中登记的场景使用`场景-platform`或`场景-operator`顶层目录，当前已有`logo`、`vipicon`、`oo`。普通场景继续进入`public/platform`或`public/operator`，头像和头像框保留专用目录。具体后端扩展步骤见[后端扩展说明](../../platform-base/docs/resource-upload-extension.md)。分站按Token所属站点隔离，每次上传只生成新随机文件名，不覆盖已有图片。

原头像、头像框、Logo、VIP 等级目录、`public/platform`和`public/operator`目录及已上传的站点前缀目录继续兼容，不搬迁对象、不批量修改历史数据库。VIP 图片不再与等级目录绑定，同一张合法图片可以保存到不同等级组；等级信息在业务保存接口提交。

总站VIP新上传进入`vipicon-platform`，旧`vipicon/platform/日期/图片`及`vipicon/日期/图片`仍可使用。为延续历史VIP目录的身份限制，分站编码仍不能使用`platform`上传VIP图片。

## 成功响应

```json
{
  "code": 0,
  "msg": "ok",
  "data": {
    "url": "http://192.168.10.220:9200/oss-bucket/oo-platform/20261130/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.png",
    "key": "oo-platform/20261130/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.png",
    "scene": "oo",
    "visibility": "public",
    "url_expires_in": 0
  }
}
```

`url` 用于预览，`key` 用于保存引用，`scene` 为实际规范化场景。`visibility` 固定公开，`url_expires_in=0` 表示永久地址。

头像、头像框修改仍提交 `id + image_url`；总站 VIP 保存仍提交 `list[].min_level + max_level + icon_url`；分站 VIP 保存仍提交 `group_no + icon_url`；Logo 仍使用网站设置中的 `site_logo_url`。字段继续接收原 URL/Key 形式，不改成新的字段名。

保存前的 OSS 校验只核对素材引用规则，不重新解码历史图片，也不代表检查过对象存在。OSS 校验失败或不可用时不执行业务保存。旧 VIP 外部永久 URL 保留原兼容语义，不请求外部地址。

## 接入顺序与错误

1. 登录并取得对应后台 Token。
2. 上传 `file + scene`，成功后使用 `data.url` 预览并保留 `data.key`。
3. 用户确认后调用原业务保存接口，保存成功后重新查询。
4. 保存失败保留原配置；不要自行调用删除接口清理仍可能被引用的图片。

参数、图片或归属不符通常返回 400；认证和权限失败沿用 401、403、498；OSS 不可用、超时或响应异常可能返回 502/503。不能只凭预览成功判定业务配置已保存。

业务接口分别见 [总站素材](./platform-base-resource-api.md)、[分站 VIP](./operator-vip-icon-api.md)、[网站设置](./operator-base-api.md)。后端扩展位置见 `platform-base/docs/resource-upload-extension.md` 和 `operator-admin-api/docs/resource-upload-extension.md`。
