package upload

import (
	"context"
	"path/filepath"
	"strings"

	"oa.98ent.com/p9/oss/api/internal/types"
	shared "oa.98ent.com/p9/oss/common/config"
	"oa.98ent.com/p9/oss/common/object"
	"oa.98ent.com/p9/oss/common/oss"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
)

// keyLoc 是从Key及当前配置还原的存储位置，不代表对象已经存在。
type keyLoc struct {
	Scene  string // 对象所属场景，与请求指定场景核对后返回。
	Bucket string // 当前生效服务商中该场景对应的桶。
	Ext    string // Key中的文件后缀，供调用方检查上传规则。
}

// resolveBucket 按当前配置选择场景和桶，未知合法图片场景使用默认公开桶，不发送存储请求。
func resolveBucket(up shared.UploadSettings, cli *oss.Client, raw string) (scene, bucket string, err error) {
	scene, bucket, err = up.ResolveScene(raw)
	if err != nil {
		return "", "", xerr.BadRequest(err.Error())
	}
	if cli == nil {
		return "", "", xerr.BadRequest("scene bucket is not in oss.buckets")
	}
	// 场景映射和对象存储必须使用同一份桶配置，缺少目标桶时拒绝当前请求。
	cfg := cli.Config()
	if !cfg.AllowBucket(bucket) {
		return "", "", xerr.BadRequest("scene bucket is not in oss.buckets")
	}
	return scene, bucket, nil
}

// resolveFromKey 识别新旧Key并核对期望场景，再按当前服务商配置定位桶，不查对象或数据库。
func resolveFromKey(up shared.UploadSettings, cli *oss.Client, key, requestedScene string) (keyLoc, error) {
	got, ext, ok := object.ParsePlannedKey(key)
	if !ok {
		return keyLoc{}, xerr.BadRequest(object.ErrInvalidKey.Error())
	}
	// 未指定期望场景时使用Key中的场景；指定时不能把其他类型的素材当成本类保存。
	raw := requestedScene
	if strings.TrimSpace(raw) == "" {
		raw = got
	}
	scene, bucket, err := resolveBucket(up, cli, raw)
	if err != nil {
		return keyLoc{}, err
	}
	if scene != got {
		return keyLoc{}, xerr.BadRequest(object.ErrInvalidKey.Error())
	}
	return keyLoc{
		Scene:  scene,  // 与Key一致的实际场景。
		Bucket: bucket, // 当前场景对应的存储桶。
		Ext:    ext,    // 从Key还原的后缀。
	}, nil
}

// fileView 组装素材响应；公开地址不设有效期，私有地址返回配置中的签名有效秒数。
func fileView(cli *oss.Client, scene, bucket, key, url string) *types.FileData {
	d := &types.FileData{
		URL:        url,            // 存储客户端生成的访问地址。
		Key:        key,            // 不带桶名的对象路径。
		Scene:      scene,          // 实际上传或解析出的场景。
		Visibility: oss.ModePublic, // 默认为公开桶，私有桶在下面覆盖。
	}
	if cli != nil && cli.Config().IsPrivate(bucket) {
		d.Visibility = oss.ModePrivate
		d.URLExpiresIn = int(cli.Config().AccessTTL(bucket).Seconds()) // 私有访问有效期，单位秒；公开默认为0。
	}
	return d
}

// checkExt 将文件后缀转为小写并检查全局后缀配置；图片真实格式仍由后续解码检查。
func checkExt(up shared.UploadSettings, filename string) (string, error) {
	ext := strings.ToLower(filepath.Ext(filename))
	if !object.ExtAllowed(up.AllowedExtensions, ext) {
		return "", xerr.BadRequest("file extension not allowed")
	}
	return ext, nil
}

// operatorCode 为旧普通文件流程读取认证上下文中的分站编码，不使用客户端表单参数。
func operatorCode(ctx context.Context) string {
	if c := ctxdata.ClaimsFromCtx(ctx); c != nil {
		return c.OperatorCode
	}
	return ""
}

// isImageExtension 图片不能用public普通文件场景或预签名绕过额度；CSV等文件仍沿用旧流程。
func isImageExtension(ext string) bool {
	switch ext {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".bmp", ".svg", ".avif", ".ico", ".tif", ".tiff", ".heic":
		return true
	default:
		return false
	}
}
