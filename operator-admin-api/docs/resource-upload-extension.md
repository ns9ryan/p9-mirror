# 分站图片上传后端扩展说明

分站 `POST /resource/upload` 只接收唯一 `file` 和可选 `scene`，省略场景使用 `image`。站点来自已验证的 Token，不再提交 `min_level`、站点编码或对象目录。

## 接入位置

- `internal/handler/resource/upload_resource_handler.go` 解析表单并清理本次临时文件。
- `internal/logic/resource/upload_resource_logic.go` 校验分站后台身份并调用公共上传包，不维护场景白名单。
- `platform-base/pkg/resourceupload` 仅处理表单、HTTP 转发和响应协议；转发 Token、IP、语言及 `X-Upload-Type: image`。
- OSS 的 `api/internal/logic/upload/image.go` 统一检查 PNG/JPEG 的真实格式、完整性、宽高和文件大小。
- OSS 的 `common/object/object.go` 统一规划目录并识别历史图片 Key。

## 1. 只新增普通场景

例如增加`event_banner`，上传调用使用`scene=event_banner`即可，不需要在分站或总站加场景常量，也不需要修改OSS名单。默认生成`public/operator/event_banner/分站编码/日期/随机文件名.png`，分站编码取自已验证Token。

## 2. 限制图片尺寸和大小

修改`oss/api/etc/oss.yaml`，将以下场景合并到已有`upload.scenes`，不要覆盖其他配置。示例要求`event_banner`为102×102、最多200 KiB：

```yaml
upload:
  scenes:
    event_banner:
      visibility: public # 使用当前存储配置中的公开桶。
      image:
        size: "102x102" # 精确宽x高；any表示不要求固定宽高。
        max_size_kb: 200 # 文件KiB上限；0使用默认32768。
        max_width: 4096 # 解码宽度上限像素；0使用4096。
        max_height: 4096 # 解码高度上限像素；0使用4096。
```

此配置只改规格，目录仍为`public/operator/event_banner/分站编码/...`。未配置图片规则的自定义场景默认32 MiB、最大边长4096、总像素16777216；图片必须完整，不缩放、不转码。文件上限可配1～32768 KiB，最大边长可配1～8192，总像素保护仍有效。

部署时改OSS实际挂载YAML并重启对应OSS，不是改CRM RPC的资源访问前缀。Etcd部署修改实际生效键；保留其他场景、后缀和私有桶。

## 3. 指定专用顶层目录

修改`oss/common/object/object.go`的`siteImageScenes`，保留现有项并增加一行：

```go
var siteImageScenes = map[string]bool{
	"logo":         true, // 现有Logo场景。
	"vipicon":      true, // 现有VIP场景。
	"oo":           true, // 现有自定义场景。
	"event_banner": true, // 新增活动图片专用目录。
}
```

重新编译部署OSS API后，`PlanImageKey`查询名单并调用现有`planSiteImageKey`，生成：

```text
分站：event_banner-operator/分站编码/日期/随机文件名.png
总站：event_banner-platform/日期/随机文件名.png
```

沿用此格式不需要增加解析正则或修改分站上传Logic。只改map不限制尺寸，需要规格时另加第2节；只改YAML不改变目录，只重启旧镜像不会包含新名单。

当前`logo`、`vipicon`、`oo`已经登记，分别进入`logo-operator`、`vipicon-operator`、`oo-operator`。分站头像和头像框保持`avatar-resource/avatars/分站编码/随机名`和`avatar-resource/avatar-frames/分站编码/随机名`。历史Key继续兼容，不搬迁文件、不重写数据库引用。

## 4. 图片保存和分站认证

VIP 修改 API 调用 CRM 保存前，用原 `OssApiBaseURL` 向 OSS 的 `GET /p9/oss/url/detail` 提交 `scene=vipicon` 和原 Key/URL，核对本站归属或总站公共默认图。需具备该 OSS 查询权限；OSS 不可用或拒绝时不保存。CRM 保留业务身份、等级范围、地址转换和原数据库写入，不再要求图片目录包含等级。旧 VIP 外部永久 URL 保留原兼容语义，不请求外部地址。

`platform-base/pkg/resourceupload/helper.go`根据认证上下文为图片上传和VIP保存前的校验自动添加`X-OSS-Auth-Scope: operator`。共用原OSS时保留其`core_rpc`，由已配置的`operator_core_rpc`校验分站Token；不把总站Core地址改成分站地址。OSS仅允许分站上传及带`scene`的图片引用校验，校验接口继续检查图片类型和站点归属。OSS原启动登记增加该GET接口目录项，失败仍按原流程退出；分站角色需有上传及图片校验权限。

## 5. 需要更新哪个服务

| 本次修改 | 生效步骤 |
| --- | --- |
| 仅图片规格YAML | 修改实际配置并重启对应OSS，不重新编译分站管理API |
| 仅`siteImageScenes`名单 | 在OSS根目录按原`make build-linux`编译，构建部署OSS API；分站管理API不用改 |
| 公共HTTP转发代码 | 重新编译部署分站`operator-admin-api`，同时核对其他公共包调用方 |
| 分站业务保存代码 | 更新实际修改的API/RPC；上传不会代替业务保存 |

分站管理API构建使用自身仓库原`make build-linux`；只有改`desc/resource.api`等源定义时才实际执行对应生成命令。测试图片上传、VIP保存和CSV导出，不能只根据容器启动判断成功。详细字段和完整目录对照见[统一后端扩展说明](../../platform-base/docs/resource-upload-extension.md)。
