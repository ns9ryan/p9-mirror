package object

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// 本文件：对象 key 规划与从 url 还原 key。

// ErrInvalidKey 表示对象路径或用于生成路径的参数不符合规则。
var ErrInvalidKey = errors.New("invalid key")

// siteImageScenes 登记专用图片场景；Logo、VIP保留原目录，其他场景使用场景-operator或场景-platform目录。
var siteImageScenes = map[string]bool{
	"logo":    true, // 网站Logo，沿用原路径。
	"vipicon": true, // VIP图标，沿用原路径。
	"oo":      true, // 已登记的自定义图片场景。
}

// 有厅：普通文件为{operator_code}/{scene}/{yyyyMMdd}/{32hex}{.ext}；VIP和OP_站点Logo先按场景、再按站点分组。
// 无厅：{scene}/{yyyyMMdd}/{32hex}{.ext}；总站VIP单独放在vipicon/platform下。

var (
	// 识别旧总站头像：兼容32位随机文件名和首次导入的avatar1至avatar8文件名，仅PNG。
	plannedAvatarKeyRe = regexp.MustCompile(
		`^avatar-resource/avatars/(?:[0-9a-f]{32}|avatar[1-8]-[0-9a-f]{16})\.png$`,
	)
	// 识别旧总站头像框：兼容随机文件名和首次导入的frames1至frames6文件名，仅PNG。
	plannedAvatarFrameKeyRe = regexp.MustCompile(
		`^avatar-resource/avatar-frames/(?:[0-9a-f]{32}|frames[1-6]-[0-9a-f]{16})\.png$`,
	)
	// 专用图片顶层目录标明场景及站点类型，依次捕获场景、可选分站编码、日期和后缀。
	plannedSceneRootKeyRe = regexp.MustCompile(
		`^([a-z][a-z0-9_-]{0,63})-(?:platform|operator/([a-zA-Z0-9][a-zA-Z0-9_-]{0,63}))/` +
			`([0-9]{8})/[0-9a-f]{32}(\.(?:png|jpg|jpeg))$`,
	)
	// 公共图片先按总站或分站、再按场景分组；捕获总站场景、分站场景、站点、日期和后缀。
	plannedPublicSceneKeyRe = regexp.MustCompile(
		`^public/(?:platform/([a-z][a-z0-9_-]{0,63})|` +
			`operator/([a-z][a-z0-9_-]{0,63})/([a-zA-Z0-9][a-zA-Z0-9_-]{0,63}))/` +
			`([0-9]{8})/[0-9a-f]{32}(\.(?:png|jpg|jpeg))$`,
	)
	// 兼容之前站点在场景前面的公共图片目录，依次捕获可选站点、场景、日期和后缀。
	plannedPublicImageKeyRe = regexp.MustCompile(
		`^public/(?:platform|operator/([a-zA-Z0-9][a-zA-Z0-9_-]{0,63}))/image/` +
			`(?:([a-z][a-z0-9_-]{0,63})/)?([0-9]{8})/[0-9a-f]{32}(\.(?:png|jpg|jpeg))$`,
	)
	// 兼容原公共图片目录，依次取出可选分站编码、scene、日期、随机文件名和图片后缀。
	plannedImageKeyRe = regexp.MustCompile(
		`^(?:([a-zA-Z0-9][a-zA-Z0-9_-]{0,63})/)?image/([a-z][a-z0-9_-]{0,63})/` +
			`([0-9]{8})/([0-9a-f]{32})(\.(?:png|jpg|jpeg))$`,
	)
	// 识别新版头像目录，取出可选分站编码、头像或头像框目录和PNG/JPEG后缀。
	plannedImageAvatarKeyRe = regexp.MustCompile(
		`^(?:([a-zA-Z0-9][a-zA-Z0-9_-]{0,63})/)?avatar-resource/(avatars|avatar-frames)/` +
			`[0-9a-f]{32}(\.(?:png|jpg|jpeg))$`,
	)
	// 分站头像和头像框统一置于avatar-resource下，依次捕获素材目录、站点编码和图片后缀。
	plannedSiteAvatarKeyRe = regexp.MustCompile(
		`^avatar-resource/(avatars|avatar-frames)/([a-zA-Z0-9][a-zA-Z0-9_-]{0,63})/` +
			`[0-9a-f]{32}(\.(?:png|jpg|jpeg))$`,
	)
	// VIP先进入vipicon，第二层platform表示总站，其他值为分站编码，之后按日期分组。
	plannedSiteVipKeyRe = regexp.MustCompile(
		`^vipicon/([a-zA-Z0-9][a-zA-Z0-9_-]{0,63})/([0-9]{8})/` +
			`[0-9a-f]{32}(\.(?:png|jpg|jpeg))$`,
	)
	// 识别旧总站VIP等级目录，范围固定为0-9至90-99；新上传不再生成等级目录。
	plannedVipIconKeyRe = regexp.MustCompile(
		`^vipicon/(0-9|10-19|20-29|30-39|40-49|50-59|60-69|70-79|80-89|90-99)/([0-9a-f]{32})(\.png)$`,
	)
	// 识别旧分站VIP等级目录，取出分站编码和等级范围，供旧图片继续查询或保存。
	plannedOperatorVipIconKeyRe = regexp.MustCompile(
		`^vipicon/([a-zA-Z0-9][a-zA-Z0-9_-]{0,63})/` +
			`(0-9|10-19|20-29|30-39|40-49|50-59|60-69|70-79|80-89|90-99)/[0-9a-f]{32}\.png$`,
	)
	// 站点 Logo 固定在 logo 目录下，依次捕获站点编码、日期、随机文件名和后缀。
	plannedSiteLogoKeyRe = regexp.MustCompile(
		`^logo/(OP_[a-zA-Z0-9_-]{1,61})/([0-9]{8})/([0-9a-f]{32})(\.[a-z0-9]+)?$`,
	)
	// 识别分站编码/scene/日期/随机文件名，后缀可省略；日期是否有效由解析函数检查。
	plannedKeyWithOpRe = regexp.MustCompile(
		`^([a-zA-Z0-9][a-zA-Z0-9_-]{0,63})/([a-z][a-z0-9_-]{0,63})/([0-9]{8})/([0-9a-f]{32})(\.[a-z0-9]+)?$`,
	)
	// 识别不带分站编码的scene/日期/随机文件名，兼容普通文件和总站VIP等日期目录。
	plannedKeyNoOpRe = regexp.MustCompile(
		`^([a-z][a-z0-9_-]{0,63})/([0-9]{8})/([0-9a-f]{32})(\.[a-z0-9]+)?$`,
	)
	// 旧调用未提供桶配置时，从带公开前缀的URL路径中查找历史对象Key，不核对登录归属。
	plannedKeyFindRe = regexp.MustCompile(
		`(?:^|/)(` +
			`avatar-resource/(?:` +
			`avatars/(?:[0-9a-f]{32}|avatar[1-8]-[0-9a-f]{16})|` +
			`avatar-frames/(?:[0-9a-f]{32}|frames[1-6]-[0-9a-f]{16}))\.png|` +
			`vipicon/(?:[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}/)?` +
			`(?:0-9|10-19|20-29|30-39|40-49|50-59|60-69|70-79|80-89|90-99)/[0-9a-f]{32}\.png|` +
			`(?:(?:[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}/)?[a-z][a-z0-9_-]{0,63}|logo/OP_[a-zA-Z0-9_-]{1,61})/` +
			`[0-9]{8}/[0-9a-f]{32}(?:\.[a-z0-9]+)?)`,
	)
	operatorCodeRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`) // 分站目录段，最长64字符。
	imageSceneRe   = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)          // scene以小写字母开头，最长64字符。
)

// randomObjectName 生成32位十六进制随机文件名并保留后缀，不使用原文件名或内容摘要。
func randomObjectName(ext string) (string, error) {
	var b [16]byte
	// 每次读取16字节随机数；失败则中止路径生成，不使用可能重复的备用文件名。
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]) + ext, nil
}

// SanitizeOperatorCode 去掉分站编码首尾空白；含路径分隔符或不符合目录字符规则时返回空串。
func SanitizeOperatorCode(code string) string {
	code = strings.TrimSpace(code)
	if code == "" || !operatorCodeRe.MatchString(code) {
		return ""
	}
	return code
}

// PlanObjectKey 规划对象路径。VIP和OP_站点Logo先按场景、再按站点分组，其他路径沿用原规则。
func PlanObjectKey(scene, ext, operatorCode string) (string, error) {
	// 生成新文件名，避免替换配置时覆盖旧图片；这里只返回路径，不上传对象。
	name, err := randomObjectName(ext)
	if err != nil {
		return "", err
	}
	day := time.Now().Format("20060102") // 按服务器本地日期分目录，格式为年月日八位数字。
	base := scene + "/" + day + "/" + name
	// platform是总站VIP专用目录，不允许同名分站写入，避免两种身份的对象混在一起。
	if scene == "vipicon" {
		if operatorCode == "platform" {
			return "", ErrInvalidKey
		}
		if operatorCode == "" {
			return "vipicon/platform/" + day + "/" + name, nil
		}
	}
	if op := SanitizeOperatorCode(operatorCode); op != "" {
		// 分站VIP保留顶层vipicon目录；等级由业务数据库保存，不参与上传路径。
		if scene == "vipicon" {
			return "vipicon/" + op + "/" + day + "/" + name, nil
		}
		// OP_ 站点使用 logo/站点/日期/文件名，其他场景或编码继续沿用原目录规则。
		if scene == "logo" && strings.HasPrefix(op, "OP_") && len(op) > 3 {
			return "logo/" + op + "/" + day + "/" + name, nil
		}
		return op + "/" + base, nil
	}
	return base, nil
}

// PlanImageKey 规划图片目录；Logo、VIP保留原路径，其他登记场景使用站点类型后缀。
func PlanImageKey(scene, ext, operatorCode string) (string, error) {
	// 场景不能含斜杠等路径字符，图片仅接受PNG、JPG和JPEG后缀。
	if !imageSceneRe.MatchString(scene) ||
		(ext != ".png" && ext != ".jpg" && ext != ".jpeg") {
		return "", ErrInvalidKey
	}
	// 分站编码由上层从Token取得，此处只检查能否作为完整目录段使用。
	if operatorCode != "" && SanitizeOperatorCode(operatorCode) != operatorCode {
		return "", ErrInvalidKey
	}
	// 名单内场景使用顶层专用目录；未登记场景继续走下面的默认或头像目录。
	if siteImageScenes[scene] {
		return planSiteImageKey(scene, ext, operatorCode)
	}
	directory, special := map[string]string{
		"default_avatar":       "avatar-resource/avatars",       // 默认头像专用目录。
		"default_avatar_frame": "avatar-resource/avatar-frames", // 默认头像框专用目录。
	}[scene]
	// 未登记的普通场景保留原public目录；YAML图片尺寸配置不会改变存储位置。
	if !special {
		directory = "public/platform/" + scene // 总站默认目录。
		if operatorCode != "" {
			directory = "public/operator/" + scene + "/" + operatorCode // 分站默认目录，按认证站点隔离。
		}
		directory += "/" + time.Now().Format("20060102") // 按上传当天分目录。
	}
	// 专用目录与默认目录都使用随机文件名，不覆盖已有对象。
	name, err := randomObjectName(ext)
	if err != nil {
		return "", err
	}
	if special && operatorCode != "" {
		directory += "/" + operatorCode // 专用头像站点位于avatars或avatar-frames目录内。
	}
	return directory + "/" + name, nil
}

// planSiteImageKey 为已登记场景生成路径；Logo、VIP复用原规则，其余按总站、分站区分目录。
func planSiteImageKey(scene, ext, operatorCode string) (string, error) {
	// 复用既有目录及VIP站点编码限制；只规划本次上传，不移动或删除历史对象。
	if scene == "logo" || scene == "vipicon" {
		return PlanObjectKey(scene, ext, operatorCode)
	}
	directory := scene + "-platform" // 总站使用场景-platform顶层目录。
	if operatorCode != "" {
		directory = scene + "-operator/" + operatorCode // 分站在专用目录下按认证站点分组。
	}
	name, err := randomObjectName(ext) // 随机文件名不覆盖历史图片，失败时中止上传规划。
	if err != nil {
		return "", err
	}
	day := time.Now().Format("20060102") // 沿用服务器本地日期，按上传当天分目录。
	return directory + "/" + day + "/" + name, nil
}

// ExtAllowed 空白名单表示允许任意后缀。
func ExtAllowed(allowed []string, ext string) bool {
	if len(allowed) == 0 {
		return true
	}
	ext = strings.ToLower(ext)
	for _, a := range allowed {
		if a == ext {
			return true
		}
	}
	return false
}

// ParsePlannedKey 校验并拆出 key 的 scene 与后缀。
func ParsePlannedKey(key string) (scene, ext string, ok bool) {
	_, scene, ext, ok = ParsePlannedKeyParts(key)
	return scene, ext, ok
}

// ParsePlannedKeyParts 依次识别新图片、历史头像、旧VIP和日期目录，返回分站编码、scene及后缀。
// 不带分站编码时返回空串；只检查路径格式，不检查对象存在、业务等级或登录权限。
func ParsePlannedKeyParts(key string) (operatorCode, scene, ext string, ok bool) {
	key = strings.TrimPrefix(strings.TrimSpace(key), "/")
	// 先识别带站点类型后缀的新目录，完整还原原场景；日期非法时直接拒绝，不再按普通文件解释。
	if matches := plannedSceneRootKeyRe.FindStringSubmatch(key); len(matches) == 5 {
		return matches[2], matches[1], matches[4], validObjectDate(matches[3])
	}
	// 公共目录必须先还原完整身份，不能把public或platform当成分站编码。
	if owner, scene, extension, ok := parsePublicImageKey(key); ok {
		return owner, scene, extension, true
	}
	// 先识别场景在前的分站目录，不能把vipicon或avatar-resource误认为站点编码。
	if matches := plannedSiteVipKeyRe.FindStringSubmatch(key); len(matches) == 4 {
		if matches[1] == "platform" {
			return "", "vipicon", matches[3], validObjectDate(matches[2]) // 总站VIP归属为空，不作为分站编码。
		}
		return matches[1], "vipicon", matches[3], validObjectDate(matches[2])
	}
	if matches := plannedSiteAvatarKeyRe.FindStringSubmatch(key); len(matches) == 4 {
		return matches[2], avatarScene(matches[1]), matches[3], true
	}
	if matches := plannedImageKeyRe.FindStringSubmatch(key); len(matches) == 6 {
		_, err := time.Parse("20060102", matches[3]) // 自定义图片目录中的日期必须有效。
		return matches[1], matches[2], matches[5], err == nil
	}
	// 目录名映射回业务scene，头像和头像框不能混成同一种素材。
	if matches := plannedImageAvatarKeyRe.FindStringSubmatch(key); len(matches) == 4 {
		return matches[1], avatarScene(matches[2]), matches[3], true
	}
	// 首次导入的旧头像文件名不符合新版随机命名，仍按原scene识别。
	if plannedAvatarKeyRe.MatchString(key) {
		return "", "default_avatar", ".png", true
	}
	if plannedAvatarFrameKeyRe.MatchString(key) {
		return "", "default_avatar_frame", ".png", true
	}
	// 兼容旧VIP等级目录及后面的站点前缀日期目录；只还原归属，不要求迁移已有对象。
	if matches := plannedOperatorVipIconKeyRe.FindStringSubmatch(key); len(matches) == 3 {
		return matches[1], "vipicon", ".png", true
	}
	if plannedVipIconKeyRe.MatchString(key) {
		return "", "vipicon", ".png", true
	}
	// 从 Logo 专用目录还原站点身份及场景，供上传结果与素材归属校验复用。
	if matches := plannedSiteLogoKeyRe.FindStringSubmatch(key); len(matches) >= 5 {
		return matches[1], "logo", strings.ToLower(matches[4]), validObjectDate(matches[2])
	}
	if m := plannedKeyWithOpRe.FindStringSubmatch(key); len(m) >= 6 {
		return m[1], m[2], strings.ToLower(m[5]), validObjectDate(m[3])
	}
	if m := plannedKeyNoOpRe.FindStringSubmatch(key); len(m) >= 5 {
		return "", m[1], strings.ToLower(m[4]), validObjectDate(m[2])
	}
	return "", "", "", false
}

// parsePublicImageKey 兼容场景在前和站点在前的公共目录，不改变旧对象位置。
func parsePublicImageKey(key string) (operatorCode, scene, extension string, ok bool) {
	if matches := plannedPublicSceneKeyRe.FindStringSubmatch(key); len(matches) == 6 {
		imageScene := matches[1]
		if imageScene == "" {
			imageScene = matches[2] // 分站场景位于站点编码前面。
		}
		return matches[3], imageScene, matches[5], validObjectDate(matches[4])
	}
	if matches := plannedPublicImageKeyRe.FindStringSubmatch(key); len(matches) == 5 {
		imageScene := matches[2]
		if imageScene == "" {
			imageScene = "image" // 旧公共目录缺省场景为image。
		}
		return matches[1], imageScene, matches[4], validObjectDate(matches[3])
	}
	return "", "", "", false
}

// avatarScene 将新旧头像目录映射回同一业务场景，不影响路径和站点编码。
func avatarScene(directory string) string {
	if directory == "avatar-frames" {
		return "default_avatar_frame"
	}
	return "default_avatar"
}

// validObjectDate 检查对象日期目录，不接受仅满足八位数字但并不存在的日期。
func validObjectDate(day string) bool {
	_, err := time.Parse("20060102", day)
	return err == nil
}

// PlannedKeyMatchesScene 检查 key 是否属于指定 scene。
func PlannedKeyMatchesScene(key, scene string) (ext string, ok bool) {
	// 复用同一套新旧路径解析，返回的后缀交给调用方继续核对文件规则。
	got, ext, ok := ParsePlannedKey(key)
	if !ok || got != scene {
		return "", false
	}
	return ext, true
}

// PersistURL 将已配置的公开前缀与Key拼接；不额外补桶名、检查对象或发送网络请求。
func PersistURL(base, key string) string {
	key = strings.TrimPrefix(strings.TrimSpace(key), "/")
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if key == "" {
		return ""
	}
	if base == "" {
		return key
	}
	return base + "/" + key
}

// parseExactKey 按旧兼容规则尝试整段Key和去掉首段的Key，不代表已确认桶名或站点归属。
func parseExactKey(s string) string {
	s = strings.TrimPrefix(strings.TrimSpace(s), "/")
	if s == "" {
		return ""
	}
	best := ""
	if _, _, ok := ParsePlannedKey(s); ok {
		best = s
	}
	if best != "" && plannedSceneRootKeyRe.MatchString(best) {
		return best // 新目录中的短横线是站点类型标记，不能据此将首段误当桶名裁掉。
	}
	if best != "" && (plannedPublicSceneKeyRe.MatchString(best) || plannedPublicImageKeyRe.MatchString(best)) {
		return best // 总站、分站公共图片均保留完整public前缀，避免裁掉身份目录。
	}
	if best != "" && (plannedImageKeyRe.MatchString(best) || plannedImageAvatarKeyRe.MatchString(best)) {
		return best // 新图片路径优先保留完整站点编码，不能把带短横线的站点当桶名裁掉。
	}
	if i := strings.IndexByte(s, '/'); i > 0 {
		rest := s[i+1:]
		if _, _, ok := ParsePlannedKey(rest); ok {
			// path-style：{bucket}/{key}；桶名含 - 时优先 rest，避免误把桶当厅。
			if best == "" || strings.Contains(s[:i], "-") {
				return rest
			}
			// 否则保留更长的有厅 key（如 demo/public/... 不要剥成 public/...）
			if len(rest) > len(best) {
				return rest
			}
		}
	}
	return best
}

// findPlannedKey 从旧URL路径中查找可识别的对象Key；返回空串表示没有匹配路径。
func findPlannedKey(s string) string {
	s = strings.TrimPrefix(strings.TrimSpace(s), "/")
	if s == "" {
		return ""
	}
	if key := parseExactKey(s); key != "" {
		return key
	}
	// 逐段检查新增图片目录，也兼容公开URL携带的桶和资源前缀。
	for remaining := s; strings.Contains(remaining, "/"); {
		remaining = remaining[strings.IndexByte(remaining, '/')+1:]
		// 公共及专用图片目录整体还原，不能裁掉根目录后误判站点归属。
		for _, pattern := range []*regexp.Regexp{
			plannedSceneRootKeyRe,
			plannedPublicSceneKeyRe,
			plannedPublicImageKeyRe,
			plannedSiteVipKeyRe,
			plannedSiteAvatarKeyRe,
			plannedImageKeyRe,
			plannedImageAvatarKeyRe,
		} {
			if pattern.MatchString(remaining) {
				if _, _, ok := ParsePlannedKey(remaining); ok {
					return remaining
				}
			}
		}
	}
	// 兼容旧目录的额外资源前缀，多个匹配时保留较长的对象路径。
	best := ""
	for _, g := range plannedKeyFindRe.FindAllStringSubmatch("/"+s, -1) {
		if len(g) < 2 {
			continue
		}
		if _, _, ok := ParsePlannedKey(g[1]); ok && len(g[1]) >= len(best) {
			best = g[1]
		}
	}
	return best
}

// KeyFromLocator 从URL或裸Key还原路径；提供桶名时精确去前缀，否则沿用旧URL查找规则。
func KeyFromLocator(raw, fileBase string, buckets ...string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if len(buckets) > 0 {
		// 实际调用应优先提供当前配置的桶名，避免把分站目录误当作桶前缀。
		return configuredKey(raw, fileBase, buckets)
	}
	if !strings.Contains(raw, "://") {
		return findPlannedKey(raw)
	}

	path := ""
	if u, err := url.Parse(raw); err == nil && u.Scheme != "" && u.Host != "" {
		path = strings.TrimPrefix(u.Path, "/")
	}
	return legacyLocatorKey(raw, path, fileBase)
}

// legacyLocatorKey 兼容未提供桶配置的旧调用，按原规则识别历史公开地址中的Key。
func legacyLocatorKey(raw, path, fileBase string) string {
	fileBase = strings.TrimRight(strings.TrimSpace(fileBase), "/")
	if fileBase != "" {
		if bu, err := url.Parse(fileBase); err == nil && bu.Scheme != "" && bu.Host != "" {
			fbPath := strings.Trim(bu.Path, "/")
			if fbPath != "" && path != "" && strings.HasPrefix(path, fbPath+"/") {
				if key := findPlannedKey(strings.TrimPrefix(path, fbPath+"/")); key != "" {
					return key
				}
			}
		}
		// 同时兼容完整URL和已取出的路径，命中公开前缀后再解析对象Key。
		for _, c := range []string{raw, path} {
			if c != "" && strings.HasPrefix(c, fileBase+"/") {
				if key := findPlannedKey(strings.TrimPrefix(c, fileBase+"/")); key != "" {
					return key
				}
			}
		}
	}
	return findPlannedKey(path)
}

// configuredKey 根据实际公开前缀和桶名还原Key，不能通过短横线猜测桶名而裁掉站点。
func configuredKey(raw, fileBase string, buckets []string) string {
	key := raw
	if strings.Contains(raw, "://") {
		locator, err := url.Parse(raw)
		if err != nil {
			return ""
		}
		key = strings.TrimPrefix(locator.Path, "/") // 这里只提取路径，URL安全和站点权限由调用入口校验。
		if base, err := url.Parse(fileBase); err == nil {
			prefix := strings.Trim(base.Path, "/")
			if prefix != "" {
				key = strings.TrimPrefix(key, prefix+"/")
			}
		}
		// 仅移除配置中真实存在的桶名，不推断其他首段的业务含义。
		for _, bucket := range buckets {
			if strings.HasPrefix(key, bucket+"/") {
				key = strings.TrimPrefix(key, bucket+"/")
				break
			}
		}
	}
	// 去前缀后的完整Key必须仍可识别，不再从任意后续片段猜测路径。
	if _, _, ok := ParsePlannedKey(key); !ok {
		return ""
	}
	return key
}
