# 扩展分站图片上传

分站 `POST /resource/upload` 只接收唯一 `file` 和可选 `scene`，省略场景使用 `image`。站点来自已验证的 Token，不再提交 `min_level`、站点编码或对象目录。

## 接入位置

- `internal/handler/resource/upload_resource_handler.go` 解析表单并清理本次临时文件。
- `internal/logic/resource/upload_resource_logic.go` 校验分站后台身份并调用公共上传包，不维护场景白名单。
- `platform-base/pkg/resourceupload` 仅处理表单、HTTP 转发和响应协议；转发 Token、IP、语言及 `X-Upload-Type: image`。
- OSS 的 `api/internal/logic/upload/image.go` 统一检查 PNG/JPEG 的真实格式、完整性、宽高和文件大小。
- OSS 的 `common/object/object.go` 统一规划目录并识别历史图片 Key。

新增普通场景直接由前端传名称，不需要在两个后台加常量。需要尺寸限制时添加 `upload.scenes.<scene>.image`；需要专用路径时只在 OSS 的 `PlanImageKey` 登记，并同步该服务的 Key 解析。详细限制见 [统一上传扩展说明](../../platform-base/docs/resource-upload-extension.md)。

```yaml
upload:
  scenes:
    oo:
      image:
        size: "102x102" # 前端提交scene=oo时要求此宽高。
        max_size_kb: 200 # 文件KiB上限；0使用默认32768。
```

未设置专用路径的 `oo` 进入 `public/operator/oo/站点编码/日期/随机文件名`；总站使用独立的 `public/platform/oo/日期/随机文件名`。站点由 OSS 从 Token 获取，同名场景复用目录；旧公共图片路径继续兼容，不搬迁对象。未配置图片规则的自定义场景默认32 MiB、最大宽高4096、总像素最多16777216；图片必须完整，不自动缩放或转码。

VIP 使用 `vipicon/站点编码/日期/随机文件名`，不再按等级分目录；`OP_` 站点 Logo 继续使用 `logo/站点编码/日期/随机文件名`。分站头像和头像框分别使用 `avatar-resource/avatars/站点编码/随机文件名` 和 `avatar-resource/avatar-frames/站点编码/随机文件名`。旧等级目录和已上传的站点前缀路径仍可解析。等级组、网站设置和数据库引用继续由原保存接口处理，上传不自动保存或删除旧图。

VIP 修改 API 调用 CRM 保存前，用原 `OssApiBaseURL` 向 OSS 的 `GET /p9/oss/url/detail` 提交 `scene=vipicon` 和原 Key/URL，核对本站归属或总站公共默认图。需具备该 OSS 查询权限；OSS 不可用或拒绝时不保存。CRM 保留业务身份、等级范围、地址转换和原数据库写入，不再要求图片目录包含等级。旧 VIP 外部永久 URL 保留原兼容语义，不请求外部地址。

分站 Token 必须由分站 OSS 对应的 Core 验证；不修改共享总站 Core 配置接通分站令牌。没有新增启动依赖或配置项。

修改 `desc/resource.api` 后运行原 `make api`，构建运行 `make build-linux`。公共包继续使用仓库原有依赖方式，不修改 `go.mod` 或依赖版本。
