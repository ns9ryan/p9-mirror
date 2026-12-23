# 图片上传后端扩展说明

总站与分站共用 `pkg/resourceupload` 转发图片，由OSS统一校验和规划对象Key。新增普通场景、限制图片规格、配置专用目录是三个独立操作；上传不会自动保存业务配置。

## 代码职责

- `pkg/resourceupload/form.go`：解析唯一文件和可选场景，限制 multipart 请求总量。
- `pkg/resourceupload/upload.go`：转发文件、Token、IP 和语言，核对响应协议；不维护场景常量、图片尺寸、站点正则或专用路径。
- `api/internal/logic/resource/upload_resource_logic.go`：校验总站后台入口身份，不使用场景白名单。
- `oss/api/internal/logic/upload/upload_logic.go`：验证 Token 身份、读取图片规则并上传对象。
- `oss/api/internal/logic/upload/image.go`：检查完整 PNG/JPEG、文件字节数和宽高，不缩放或转码。
- `oss/common/object/object.go`：统一登记图片路径和识别新旧 Key。

转发固定带 `X-Upload-Type: image`，所以即使场景与旧普通文件场景同名，后台入口也不能绕过图片检查。原直接上传普通文件、CSV 和预签名上传保留原协议。

共用同一个 OSS API 时，`pkg/resourceupload/helper.go`根据已认证上下文为分站图片上传和图片引用校验自动添加`X-OSS-Auth-Scope: operator`。OSS使用`operator_core_rpc`校验分站Token和接口权限；总站请求保持原`core_rpc`认证链。分站只开放`POST /p9/oss/file/upload`和明确传入`scene`的`GET /p9/oss/url/detail`，后者检查图片类型及站点归属，不开放文件管理或服务商接口。

OSS 原启动登记会向分站 Core 登记上传和图片引用校验两个接口；登记不自动给角色授权，失败仍按原启动流程退出。共用部署保留原 `core_rpc`，并在主 YAML 中配置 `operator_core_rpc` 指向对应分站 Core。更新 OSS 与调用公共包的管理 API 后，再将管理 API 的 `OssApiBaseURL` 指向同一个 OSS 根地址。

## 改哪里可以完成什么

下表路径相对于integration工作区。

| 目的 | 修改位置 | 添加内容 | 结果与生效方式 |
| --- | --- | --- | --- |
| 新增普通用途 `event_banner` | 不需要改后台场景名单 | 上传调用使用 `scene=event_banner` | 默认规则、`public`目录；已有统一上传代码时不用重新编译 |
| 限制宽高、文件大小 | `oss/api/etc/oss.yaml` 的 `upload.scenes.<scene>.image` | `size`、`max_size_kb`等 | 只改变图片校验；修改实际挂载YAML后重启对应OSS |
| 使用场景顶层专用目录 | `oss/common/object/object.go` 的 `siteImageScenes` | `"场景名": true` | 生成`场景-platform`、`场景-operator`目录；重新编译部署OSS |
| 使用另一种目录格式 | 同文件的规划函数和解析函数 | 调整规划与Key/URL识别 | 属于代码变更，需验证历史路径兼容 |
| 上传后保存业务资料 | 对应业务保存Logic/RPC | 保存返回的图片引用 | 上传不代替活动、等级或网站设置的数据库保存 |

## 1. 新增普通场景：不改代码和配置

例如 `event_banner` 不要求专用目录或固定尺寸，上传调用使用此场景即可，生成：

```text
总站：public/platform/event_banner/日期/随机文件名.png
分站：public/operator/event_banner/分站编码/日期/随机文件名.png
```

场景以小写字母开头，最长64字符，允许数字、下划线和短横线；公共表单解析去除首尾空白并转小写。分站编码来自已验证Token，不通过场景指定。

默认支持完整PNG/JPG/JPEG，不要求固定宽高，不缩放、不转码。默认文件上限32 MiB、边长4096、总像素16777216，同时受全局`upload.max_size_mb`和传输链路上限约束。

## 2. 限制图片规格：在OSS YAML增加image规则

修改 `oss/api/etc/oss.yaml`，合并到已有 `upload.scenes`，不要覆盖其他场景或重复创建顶层配置。下面让 `event_banner` 必须为102×102、最多200 KiB：

```yaml
upload:
  scenes:
    event_banner:
      visibility: public # 按可见性匹配当前存储配置的公开桶。
      image:
        size: "102x102" # 固定宽x高；any表示不要求固定宽高。
        max_size_kb: 200 # 文件KiB上限，0使用默认32768。
        max_width: 4096 # 最大宽度像素，0使用4096。
        max_height: 4096 # 最大高度像素，0使用4096。
```

`max_size_kb`单位是KiB，200代表200×1024字节，范围1～32768，未配或0使用32768。最大边长配置范围1～8192，未配或0使用4096，总像素仍不超过16777216。固定尺寸支持`x`和`X`；`any`只取消固定宽高要求，不取消其他保护。只写`image`时可见性默认公开，示例显式填写方便核对。

只增加此配置，目录仍是 `public/platform/event_banner/...` 或 `public/operator/event_banner/分站编码/...`，不会变成专用顶层目录。

部署时修改OSS实际挂载的YAML并重启对应OSS；只改仓库副本不会自动更新服务器。Etcd部署修改实际生效键，并按原加载方式验证。上传规则不由服务商数据库覆盖，但当前默认服务商会覆盖存储连接和桶列表，场景按`visibility`重新匹配桶。

## 3. 指定专用目录：在siteImageScenes增加一项

修改 `oss/common/object/object.go` 的包级变量 `siteImageScenes`，保留已有项并增加 `"event_banner": true`：

```go
var siteImageScenes = map[string]bool{
	"logo":         true, // 现有Logo场景。
	"vipicon":      true, // 现有VIP场景。
	"oo":           true, // 现有自定义场景。
	"event_banner": true, // 新增活动图片专用目录。
}
```

`PlanImageKey`通过`if siteImageScenes[scene]`查询名单，再调用现有`planSiteImageKey`，新上传生成：

```text
总站：event_banner-platform/日期/随机文件名.png
分站：event_banner-operator/分站编码/日期/随机文件名.png
```

沿用这套格式时，已有解析器自动识别新场景，不需要额外增加正则、改上传Logic或新增YAML路径字段。修改map必须重新编译部署OSS API；只重启旧镜像不会包含新名单。

只改map不增加固定尺寸限制；同时需要102×102、200 KiB时，再增加第2节YAML。只改YAML不改变目录。`default_avatar`、`default_avatar_frame`仍由头像目录映射处理，新增普通场景不需改该映射。

如果要另一种目录结构，才修改规划和解析函数，并验证新旧Key兼容；这不属于只登记名单。

## 4. 当前目录与历史兼容

| 场景 | 总站新Key | 分站新Key |
| --- | --- | --- |
| `logo` | `logo-platform/日期/随机名.png` | `logo-operator/分站编码/日期/随机名.png` |
| `vipicon` | `vipicon-platform/日期/随机名.png` | `vipicon-operator/分站编码/日期/随机名.png` |
| `oo` | `oo-platform/日期/随机名.png` | `oo-operator/分站编码/日期/随机名.png` |
| 未登记的`event_banner` | `public/platform/event_banner/日期/随机名.png` | `public/operator/event_banner/分站编码/日期/随机名.png` |
| `default_avatar` | `avatar-resource/avatars/随机名.png` | `avatar-resource/avatars/分站编码/随机名.png` |
| `default_avatar_frame` | `avatar-resource/avatar-frames/随机名.png` | `avatar-resource/avatar-frames/分站编码/随机名.png` |

日期为服务器上传当天`yyyyMMdd`，文件名为32位随机十六进制字符，后缀按真实图片格式生成。登记新场景只影响后续上传，不搬迁对象、不改历史数据库引用、不删除旧图。

已配置但不含 `image` 的旧文件场景保留原语义；后台转发仍强制检查图片。主 YAML 中 VIP 为 115x165、头像为 200x200、头像框为 145x145，三类上限均为 200 KiB；这些数字由 YAML 提供。头像框不再附加透明图案检查。

## 保存与兼容

默认头像、头像框和 VIP 保存 API 使用原 `OssApiBaseURL` 调用 `GET /p9/oss/url/detail`，传 `scene` 和原 Key/URL 校验素材类型与站点，再调用原业务 RPC。需具备该 OSS 查询权限；OSS 离线或拒绝时不保存，不增加启动依赖。

RPC 保留登录身份、主键、等级组、地址安全检查和原数据库事务，不再将等级绑定到图片目录。查询、保存的 HTTP 路径和 JSON 字段保持原样。旧头像、头像框、Logo、VIP 等级目录继续由 OSS 识别；旧 VIP 外部永久 URL 保留原兼容行为，不请求外部地址。不会批量修改历史记录或删除旧对象。素材校验只检查引用规则，不表示已经检查对象存在或重新解码历史文件。

总站和分站使用同一配置的 OSS 时，规则变化影响双方后续上传；分别部署时分别调整生效配置。YAML 和 Etcd 沿用原加载流程，不改变启动条件。

## 生成、构建与生效范围

| 改了什么 | 需要做什么 |
| --- | --- |
| 只改图片规格YAML | 合并到实际生效配置，文件配置重启对应OSS；不重新编译后台 |
| 只改`siteImageScenes` | 在OSS根目录使用原`make build-linux`验证，构建更新OSS API镜像；不用更新后台或迁移存储 |
| 改公共HTTP转发包 | 重新编译部署使用新版包的API，包含总站`platform-base`和分站`operator-admin-api` |
| 改API/Proto源定义 | 先用各仓库原生成命令生成，再构建验证；YAML和map扩展不涉及代码生成 |

上线核对总站、分站的规格拒绝、专用/默认目录、旧Key解析和越站拒绝；共用OSS时同时验证既有CSV导出。配置合并保留其他场景、后缀和私有桶，容器启动成功不代表业务验证完成。
