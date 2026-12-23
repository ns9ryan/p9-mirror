package upload

import (
	"bytes"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"strconv"
	"strings"

	"oa.98ent.com/p9/common/xerr"
	shared "oa.98ent.com/p9/oss/common/config"
)

// validateImage 按当前OSS配置统一校验大小、真实格式和宽高，完整解码后才允许写对象。
func validateImage(extension string, content []byte, rule *shared.ImageRule) error {
	if rule == nil {
		return nil // 原有非图片场景仍由后缀及文件头规则处理。
	}
	if !validImageRule(rule) {
		return xerr.BadRequest("image rule size limits are invalid")
	}
	// 配置使用KiB，换算成字节与原文件长度比较；超限时不进入解码。
	if len(content) == 0 || int64(len(content)) > rule.MaxSizeKB<<10 {
		return xerr.BadRequest("image exceeds the scene file size limit")
	}
	// 先读取宽高和实际格式，限制解码内存后才读取完整像素。
	config, format, err := image.DecodeConfig(bytes.NewReader(content))
	if err != nil || !validImageFormat(extension, format) {
		return xerr.BadRequest("image content does not match the supported extension")
	}
	if !validImageBounds(config, rule) {
		return xerr.BadRequest("image dimensions exceed the scene limit")
	}
	// 固定宽高必须完全一致；any只跳过这一项，仍受文件、边长和总像素上限约束。
	if !matchesImageSize(rule.Size, config.Width, config.Height) {
		return xerr.BadRequest("image dimensions do not match the scene size")
	}
	// 解码完整文件，拒绝只有合法文件头的伪造或截断图片；原图不裁剪、不缩放。
	_, decodedFormat, err := image.Decode(bytes.NewReader(content))
	if err != nil || decodedFormat != format {
		return xerr.BadRequest("image must be a complete PNG or JPEG file")
	}
	return nil
}

// validImageRule 在上传时检查文件上限为1至32768KiB、边长上限为1至8192像素，不改变启动流程。
func validImageRule(rule *shared.ImageRule) bool {
	return rule.MaxSizeKB > 0 && rule.MaxSizeKB <= 32768 && rule.MaxWidth > 0 && rule.MaxWidth <= 8192 &&
		rule.MaxHeight > 0 && rule.MaxHeight <= 8192
}

// validImageBounds 要求宽高为正数且不超配置边长，总像素最多16777216，避免解码占用过大。
func validImageBounds(config image.Config, rule *shared.ImageRule) bool {
	return config.Width > 0 && config.Height > 0 && config.Width <= rule.MaxWidth &&
		config.Height <= rule.MaxHeight && int64(config.Width)*int64(config.Height) <= 16777216
}

// validImageFormat 所有图片共用PNG和JPEG校验，文件后缀必须与实际格式一致。
func validImageFormat(extension, format string) bool {
	switch strings.ToLower(extension) {
	case ".png":
		return format == "png"
	case ".jpg", ".jpeg":
		return format == "jpeg"
	default:
		return false
	}
}

// matchesImageSize 使用宽x高配置；any只取消固定尺寸，仍执行最大边长及总像素限制。
func matchesImageSize(size string, width, height int) bool {
	size = strings.ToLower(strings.TrimSpace(size)) // 接受x或X分隔的宽高，配置原文保持不变。
	if size == "any" {
		return true
	}
	parts := strings.Split(size, "x")
	if len(parts) != 2 {
		return false
	}
	// 固定尺寸两边均须为正整数；配置不合法时仅拒绝本次图片，不自动修正或裁剪。
	expectedWidth, widthErr := strconv.Atoi(strings.TrimSpace(parts[0]))
	expectedHeight, heightErr := strconv.Atoi(strings.TrimSpace(parts[1]))
	return widthErr == nil && heightErr == nil && expectedWidth > 0 && expectedHeight > 0 &&
		width == expectedWidth && height == expectedHeight
}
