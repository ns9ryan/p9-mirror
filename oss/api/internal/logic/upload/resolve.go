package upload

import (
	"fmt"
	"net/url"
	"path"
	"strings"

	"oa.98ent.com/p9/oss/api/internal/types"
	"oa.98ent.com/p9/oss/common/object"
	"oa.98ent.com/p9/oss/common/oss"

	"oa.98ent.com/p9/common/xerr"
)

// Resolve 换取当前访问地址；传入场景时额外核对素材类型和Token所属站点，不写对象或业务库。
func (l *Logic) Resolve(keyOrURL, requestedScene string) (*types.FileData, error) {
	if strings.TrimSpace(keyOrURL) == "" {
		return nil, xerr.BadRequest("url or key is required")
	}
	// 读取当前服务商和上传配置，可能通过现有档案RPC查询生效服务商，不写配置。
	cli, up, err := l.svcCtx.Store(l.ctx)
	if err != nil {
		return nil, err
	}
	// 使用真实桶名去除URL前缀，复用统一的新旧路径识别，不下载图片或判断对象存在。
	key := object.KeyFromLocator(keyOrURL, fileBase(cli), cli.Config().BucketNames()...)
	if requestedScene != "" {
		// 旧VIP配置允许外部永久URL，继续原值兼容；不把这种外链宣称为已存在的OSS对象。
		if legacy := l.legacyIconURL(keyOrURL, requestedScene); legacy != nil {
			return legacy, nil
		}
		key, err = l.verifyImageLocator(keyOrURL, requestedScene, cli)
		if err != nil {
			return nil, err
		}
	}
	if key == "" {
		return nil, xerr.BadRequest("invalid key")
	}
	// 将识别出的场景对齐到当前桶，再由存储客户端生成公开地址或私有签名地址。
	loc, err := resolveFromKey(up, cli, key, requestedScene)
	if err != nil {
		return nil, err
	}
	accessURL, err := cli.URL(l.ctx, loc.Bucket, key)
	if err != nil {
		return nil, xerr.InternalServerError(fmt.Sprintf("url failed: %v", err))
	}
	return fileView(cli, loc.Scene, loc.Bucket, key, accessURL), nil
}

// legacyIconURL 仅兼容旧VIP外链；带已知对象目录的URL仍必须经过完整场景和站点检查。
func (l *Logic) legacyIconURL(raw, scene string) *types.FileData {
	// 旧VIP外链仍要求有效后台身份；该兼容入口不用于头像、Logo或其他场景。
	_, err := l.imageOperator()
	if err != nil || scene != "vipicon" {
		return nil
	}
	// 已知对象目录必须交回正常归属校验；仅兼容不含签名及相对路径的旧外部URL。
	locator, err := url.ParseRequestURI(raw)
	if err != nil || !permanentImageURL(locator, raw) || len(raw) > 1024 ||
		strings.Contains(locator.Path, "/vipicon/") || object.KeyFromLocator(raw, "") != "" {
		return nil
	}
	key := strings.TrimPrefix(locator.Path, "/")
	if key == "" {
		return nil
	}
	return &types.FileData{
		URL:        raw,            // 保留原有外部永久地址，不请求或迁移外部对象。
		Key:        key,            // 仅用于响应路径一致性检查，不表示属于OSS桶。
		Scene:      scene,          // 延续旧VIP配置允许外链的保存语义。
		Visibility: oss.ModePublic, // 无签名的公开URL。
	}
}

// verifyImageLocator 历史目录和新目录统一从OSS解析，调用方不再复制正则或等级目录规则。
func (l *Logic) verifyImageLocator(raw, scene string, cli *oss.Client) (string, error) {
	operator, err := l.imageOperator()
	if err != nil {
		return "", err
	}
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 1024 {
		return "", xerr.BadRequest("invalid image locator")
	}
	key := raw
	if strings.Contains(raw, "://") {
		locator, err := url.ParseRequestURI(raw)
		if err != nil || !permanentImageURL(locator, raw) {
			return "", xerr.BadRequest("invalid permanent image URL")
		}
		// 复用OSS按已配置桶名还原Key，不能猜测或裁掉站点编码。
		key = object.KeyFromLocator(raw, fileBase(cli), cli.Config().BucketNames()...)
	}
	// 同一解析器还原素材类型、站点及后缀，不能把普通文件Key作为图片引用保存。
	owner, actualScene, extension, ok := object.ParsePlannedKeyParts(key)
	switch extension {
	case ".png", ".jpg", ".jpeg":
	default:
		return "", xerr.BadRequest("image extension does not match")
	}
	// 本站可以引用总站公共VIP默认图；其他素材必须属于当前站点，总站不能引用分站图。
	allowedOwner := owner == operator || (scene == "vipicon" && owner == "" && operator != "")
	if !ok || actualScene != scene || !allowedOwner || strings.HasPrefix(key, "/") {
		return "", xerr.BadRequest("image scene or owner does not match")
	}
	return key, nil
}

// permanentImageURL 不接收签名、转义或相对路径，避免解析到与提交值不同的对象。
func permanentImageURL(locator *url.URL, raw string) bool {
	return locator != nil && (locator.Scheme == "http" || locator.Scheme == "https") &&
		locator.Hostname() != "" && locator.User == nil && locator.Opaque == "" &&
		locator.RawQuery == "" && !locator.ForceQuery && locator.Fragment == "" &&
		locator.RawPath == "" && !strings.ContainsAny(raw, "%#\\") &&
		!strings.Contains(locator.Path, "//") && path.Clean(locator.Path) == locator.Path
}

// fileBase 返回当前公开资源前缀；未单独配置file_url时沿用存储端点，不发送网络请求。
func fileBase(cli *oss.Client) string {
	if cli == nil {
		return ""
	}
	cfg := cli.Config()
	base := strings.TrimRight(strings.TrimSpace(cfg.FileURL), "/")
	if base == "" {
		base = strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
	}
	return base
}
