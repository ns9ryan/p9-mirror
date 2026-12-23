package config

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"oa.98ent.com/p9/common/i18n"
	"oa.98ent.com/p9/oss/common/oss"
)

var (
	ErrInvalidScene = errors.New("invalid scene")
	sceneNameRe     = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)
)

const (
	defaultMaxUploadSizeMB   = 32
	defaultMultipartMemoryMB = 32
	defaultPresignMaxSizeMB  = 2048
	defaultPresignTTLSeconds = 600
	// MaxRequestOverhead multipart 字段等额外开销，叠在文件上限上给 MaxBytesReader。
	MaxRequestOverhead int64 = 1 << 20
)

// AppConfig 是本地 YAML 或 etcd `{KEY}/service` 的整份配置：HTTP、上传业务、存储连接、可选 core / 本服务 RPC。
type AppConfig struct {
	Port            string         `mapstructure:"port"`
	I18n            i18n.Config    `mapstructure:"i18n"`
	CROSConf        CORSConfig     `mapstructure:"cros_conf"`
	Upload          UploadConfig   `mapstructure:"upload"`
	OSS             oss.Config     `mapstructure:"oss"`
	Database        DatabaseConfig `mapstructure:"database"`
	CoreRPC         CoreRPCConfig  `mapstructure:"core_rpc"`
	OperatorCoreRPC CoreRPCConfig  `mapstructure:"operator_core_rpc"`
	RPC             RPCConfig      `mapstructure:"rpc"`
	OssRPC          OssRPCConfig   `mapstructure:"oss_rpc"`
}

// CORSConfig 对应 yaml cros_conf.address，给 rest.WithCors。旧 key CROSConf 仍能解析。
type CORSConfig struct {
	Address string `mapstructure:"address"`
}

// DatabaseConfig 可选。配了才落文件档案、才能用服务商管理。
type DatabaseConfig struct {
	DSN string `mapstructure:"dsn"`
}

// UploadConfig 上传业务规则。单位用 MB，方便在 yaml 里改。
type UploadConfig struct {
	ImageLimits       ImageLimitsConfig    `mapstructure:"image_limits"` // 图片共享频率与每日额度。
	MaxSizeMB         int                  `mapstructure:"max_size_mb"`
	MultipartMemoryMB int                  `mapstructure:"multipart_memory_mb"`
	AllowedExtensions []string             `mapstructure:"allowed_extensions"` // 空或不配：允许全部后缀
	PresignMaxSizeMB  int                  `mapstructure:"presign_max_size_mb"`
	PresignTTL        int                  `mapstructure:"presign_ttl"`
	DefaultScene      string               `mapstructure:"default_scene"`
	Scenes            map[string]SceneYAML `mapstructure:"scenes"` // 场景的可见性和可选图片规则，桶仍按mode对齐。
}

// SceneYAML 声明公开或私有及图片限制，不接受客户端指定桶名。
type SceneYAML struct {
	Visibility string     `mapstructure:"visibility"`
	Image      *ImageRule `mapstructure:"image"` // 有此配置时校验图片；未登记场景使用通用图片限制。
}

// ImageRule 为所有图片场景共用的上传限制，在请求中校验，不增加启动依赖。
type ImageRule struct {
	Size      string `mapstructure:"size"`        // 宽x高，例如120x120；any或空值不要求固定宽高。
	MaxSizeKB int64  `mapstructure:"max_size_kb"` // 单文件KiB上限，0使用默认32768，最大32768。
	MaxWidth  int    `mapstructure:"max_width"`   // 最大宽度像素，0使用4096，最大8192。
	MaxHeight int    `mapstructure:"max_height"`  // 最大高度像素，0使用4096，最大8192；总像素最多16777216。
}

// Settings 启动后使用的运行时配置（已填默认值，大小已换成字节）。
type Settings struct {
	Port        string
	Upload      UploadSettings
	OSS         oss.Config
	DatabaseDSN string
}

// UploadSettings HTTP 层使用的上传限制（由 UploadConfig 换算，大小为字节）。
type UploadSettings struct {
	ImageLimits       ImageLimitsConfig        `mapstructure:"image_limits"` // 图片共享频率与每日额度。
	MaxSize           int64                    // POST /file/upload 中转上限
	MultipartMemory   int64                    // multipart 内存阈值，超出落临时文件
	AllowedExtensions []string                 // 空=全部允许；配了则只允许列表中的后缀
	PresignMaxSize    int64                    // 预签名直传上限（/upload/presign、complete）
	PresignTTL        time.Duration            // 预签名 PUT 有效期（putUrl 过期时间）
	DefaultScene      string                   // 请求未带 scene 时使用
	Scenes            map[string]SceneSettings // 当前配置的场景、可见性和可选图片规则。
	PublicBucket      string                   // 自定义图片场景固定使用公开桶，随当前服务商重新绑定。
	sceneErr          error                    // 保留场景配置解析错误，交由原配置检查入口处理。
}

// SceneSettings 运行时的 scene：visibility 来自 yaml，Bucket 按 oss.buckets.mode 对齐。
type SceneSettings struct {
	Visibility string     // public公开访问或private私有签名访问。
	Bucket     string     // 由当前服务商中相同可见性的桶绑定，不由上传表单指定。
	Image      *ImageRule // 来自当前OSS的YAML或Etcd，服务商切换不改变图片规则。
}

// ImageRule 返回独立图片规则；已配置且无image的普通文件场景保留原语义，未知场景使用通用限制。
func (u UploadSettings) ImageRule(scene string) *ImageRule {
	rule := ImageRule{
		Size:      "any", // 通用图片和Logo不要求固定宽高。
		MaxSizeKB: 32768, // 默认32MiB，仍受全局max_size_mb限制。
		MaxWidth:  4096,  // 先限制解码范围，再读取完整图片。
		MaxHeight: 4096,  // 默认最多4096x4096。
	}
	cfg, exists := u.Scenes[scene]
	// 已登记且没有image配置的旧场景继续处理普通文件；后台图片转发会另行强制验图。
	if exists && cfg.Image == nil {
		return nil
	}
	if custom := cfg.Image; custom != nil {
		// 非零字段覆盖通用默认值；返回副本，不修改正在生效的配置对象。
		if custom.Size != "" {
			rule.Size = custom.Size // 请求时解析宽高，非法配置只拒绝该场景上传。
		}
		if custom.MaxSizeKB != 0 {
			rule.MaxSizeKB = custom.MaxSizeKB // 单文件KiB上限，具体范围在上传请求中检查。
		}
		if custom.MaxWidth != 0 {
			rule.MaxWidth = custom.MaxWidth // 上传时允许解码的最大宽度，单位像素。
		}
		if custom.MaxHeight != 0 {
			rule.MaxHeight = custom.MaxHeight // 上传时允许解码的最大高度，单位像素。
		}
	}
	return &rule
}

// applyDefaults 补 OSS driver/region 以及 upload 数值默认值。
func (d *AppConfig) applyDefaults() {
	if d == nil {
		return
	}
	d.Upload.applyDefaults()
	if d.OSS.Driver == "" {
		d.OSS.Driver = "s3"
	}
	if d.OSS.Region == "" {
		d.OSS.Region = "default"
	}
}

// applyDefaults 补上传大小与 presign TTL 的缺省值（MB / 秒）。
func (u *UploadConfig) applyDefaults() {
	if u == nil {
		return
	}
	if u.MaxSizeMB <= 0 {
		u.MaxSizeMB = defaultMaxUploadSizeMB
	}
	if u.MultipartMemoryMB <= 0 {
		u.MultipartMemoryMB = defaultMultipartMemoryMB
	}
	if u.PresignMaxSizeMB <= 0 {
		u.PresignMaxSizeMB = defaultPresignMaxSizeMB
	}
	if u.PresignTTL <= 0 {
		u.PresignTTL = defaultPresignTTLSeconds
	}
}

// Settings 换成运行时配置：大小变字节，scenes 按 visibility 对齐到桶。
func (d *AppConfig) Settings() Settings {
	d.applyDefaults()
	s := Settings{
		Port:        d.Port,
		Upload:      d.Upload.settings(),
		OSS:         d.OSS,
		DatabaseDSN: strings.TrimSpace(d.Database.DSN),
	}
	s.applyEnv()
	s.applySceneDefaults()
	return s
}

func (s *Settings) applyEnv() {
	if env := strings.TrimSpace(os.Getenv("POSTGRES_DSN")); env != "" {
		s.DatabaseDSN = env
	}
	if env := strings.TrimSpace(os.Getenv("OSS_ENDPOINT")); env != "" {
		s.OSS.Endpoint = env
	}
	if env := strings.TrimSpace(os.Getenv("OSS_FILE_URL")); env != "" {
		s.OSS.FileURL = env
	}
}

// applySceneDefaults 未配 default_scene 时用 public；未配 scenes 时挂 public。再按桶 mode 对齐。
func (s *Settings) applySceneDefaults() {
	if s.Upload.DefaultScene == "" {
		s.Upload.DefaultScene = "public"
	}
	if s.Upload.sceneErr == nil && len(s.Upload.Scenes) == 0 {
		s.Upload.Scenes = map[string]SceneSettings{
			"public": {Visibility: oss.ModePublic},
		}
	}
	s.bindScenes()
}

// bindScenes 把每个 scene 的 visibility 对齐到排序后第一个同 mode 的桶。
func (s *Settings) bindScenes() {
	if s == nil || len(s.Upload.Scenes) == 0 {
		return
	}
	s.Upload.PublicBucket = s.OSS.BucketByMode(oss.ModePublic)
	next := make(map[string]SceneSettings, len(s.Upload.Scenes))
	for name, sc := range s.Upload.Scenes {
		vis := strings.ToLower(strings.TrimSpace(sc.Visibility))
		if vis == "" {
			vis = oss.ModePublic
		}
		sc.Visibility = vis
		sc.Bucket = s.OSS.BucketByMode(vis)
		next[name] = sc
	}
	s.Upload.Scenes = next
}

// ValidateUpload 只校验 scene 目录，不要求 oss.buckets。
func (s Settings) ValidateUpload() error {
	if s.Upload.sceneErr != nil {
		return s.Upload.sceneErr
	}
	if len(s.Upload.Scenes) == 0 {
		return errors.New("upload.scenes is empty")
	}
	if !validSceneName(s.Upload.DefaultScene) {
		return fmt.Errorf("upload.default_scene %q is invalid", s.Upload.DefaultScene)
	}
	if _, ok := s.Upload.Scenes[s.Upload.DefaultScene]; !ok {
		return fmt.Errorf("upload.default_scene %q is not listed in upload.scenes", s.Upload.DefaultScene)
	}
	for name, p := range s.Upload.Scenes {
		if !validSceneName(name) {
			return fmt.Errorf("scene %q is invalid (use 1-64 lowercase letters, digits, underscores or hyphens)", name)
		}
		vis := strings.ToLower(strings.TrimSpace(p.Visibility))
		if vis != oss.ModePublic && vis != oss.ModePrivate {
			return fmt.Errorf("upload.scenes[%s].visibility is required (public or private)", name)
		}
	}
	return nil
}

// Validate 在 ValidateUpload 之上再校验桶 mode，以及每个 scene 都能对齐到同 mode 的桶。
func (s Settings) Validate() error {
	if err := s.ValidateUpload(); err != nil {
		return err
	}
	if len(s.OSS.BucketNames()) == 0 {
		return errors.New("buckets is empty")
	}
	allowed := make(map[string]struct{}, len(s.OSS.Buckets))
	for _, b := range s.OSS.BucketNames() {
		allowed[b] = struct{}{}
	}
	for name, p := range s.Upload.Scenes {
		if err := validateSceneBinding(name, p, allowed); err != nil {
			return err
		}
	}
	for name, b := range s.OSS.Buckets {
		mode := strings.ToLower(strings.TrimSpace(b.Mode))
		if mode != oss.ModePublic && mode != oss.ModePrivate {
			return fmt.Errorf("oss.buckets[%s].mode is required (public or private)", name)
		}
	}
	return nil
}

func validateSceneBinding(name string, p SceneSettings, buckets map[string]struct{}) error {
	if !validSceneName(name) {
		return fmt.Errorf("scene %q is invalid (use 1-64 lowercase letters, digits, underscores or hyphens)", name)
	}
	if _, isBucket := buckets[name]; isBucket {
		return fmt.Errorf("scene %q must not be a bucket name", name)
	}
	vis := strings.ToLower(strings.TrimSpace(p.Visibility))
	if vis != oss.ModePublic && vis != oss.ModePrivate {
		return fmt.Errorf("upload.scenes[%s].visibility is required (public or private)", name)
	}
	if p.Bucket == "" {
		return fmt.Errorf("scene %q needs a bucket with mode %s", name, vis)
	}
	if _, ok := buckets[p.Bucket]; !ok {
		return fmt.Errorf("scene %q bucket %q is not in oss.buckets", name, p.Bucket)
	}
	return nil
}

// validSceneName 场景以小写字母开头，允许数字、下划线和短横线，最长64字符。
func validSceneName(s string) bool {
	return sceneNameRe.MatchString(s)
}

// ResolveScene 已配置场景沿用桶绑定；未知合法场景使用公开桶，保留原场景名。
func (u UploadSettings) ResolveScene(raw string) (scene, bucket string, err error) {
	p := strings.ToLower(strings.TrimSpace(raw))
	if p == "" {
		p = u.DefaultScene
	}
	if !validSceneName(p) {
		return "", "", ErrInvalidScene
	}
	cfg, ok := u.Scenes[p]
	if !ok {
		// 未登记场景可以使用公开桶，但不能用桶名冒充业务scene。
		for _, candidate := range u.Scenes {
			if candidate.Bucket == p {
				return "", "", ErrInvalidScene
			}
		}
		bucket = u.PublicBucket // 优先使用按当前服务商绑定的公开桶。
		if bucket == "" {
			// 兼容未填写PublicBucket的旧运行时配置，从已有公开场景寻找绑定桶。
			for _, candidate := range u.Scenes {
				if candidate.Visibility == oss.ModePublic {
					bucket = candidate.Bucket
					break
				}
			}
		}
		if bucket == "" {
			return "", "", ErrInvalidScene
		}
		return p, bucket, nil
	}
	if cfg.Bucket == "" {
		return "", "", fmt.Errorf("scene %q has empty bucket", p)
	}
	return p, cfg.Bucket, nil
}

// settings 把 YAML 里的 MB/秒换成字节和 Duration，并解析 scene 目录。
func (u UploadConfig) settings() UploadSettings {
	exts := make([]string, 0, len(u.AllowedExtensions))
	seen := make(map[string]struct{}, len(u.AllowedExtensions))
	for _, raw := range u.AllowedExtensions {
		ext := normalizeExt(raw)
		if ext == "" {
			continue
		}
		if _, ok := seen[ext]; ok {
			continue
		}
		seen[ext] = struct{}{}
		exts = append(exts, ext)
	}
	scenes, parseErr := parseSceneCatalog(u.Scenes)
	return UploadSettings{
		ImageLimits:       u.ImageLimits,                                      // 保留图片额度；切换存储服务商不改变计数规则。
		MaxSize:           int64(u.MaxSizeMB) << 20,                           // 中转文件上限，由MiB换算为字节。
		MultipartMemory:   int64(u.MultipartMemoryMB) << 20,                   // 表单内存阈值，由MiB换算为字节。
		AllowedExtensions: exts,                                               // 已统一后缀格式并去重，不改原配置列表。
		PresignMaxSize:    int64(u.PresignMaxSizeMB) << 20,                    // 直传文件上限，单位字节。
		PresignTTL:        time.Duration(u.PresignTTL) * time.Second,          // PUT签名时长，原配置单位为秒。
		DefaultScene:      strings.ToLower(strings.TrimSpace(u.DefaultScene)), // 未指定场景时使用的规范化名称。
		Scenes:            scenes,                                             // 场景目录和可选图片规则。
		sceneErr:          parseErr,                                           // 交由原配置校验处理的解析错误。
	}
}

// parseSceneCatalog 读取场景可见性及图片规则，桶仍由bindScenes按mode选择。
func parseSceneCatalog(raw map[string]SceneYAML) (map[string]SceneSettings, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	out := make(map[string]SceneSettings, len(raw))
	for rawName, spec := range raw {
		name := strings.ToLower(strings.TrimSpace(rawName))
		if name == "" {
			return nil, errors.New("upload.scenes has an empty scene name")
		}
		vis := strings.ToLower(strings.TrimSpace(spec.Visibility))
		if vis == "" && spec.Image != nil {
			vis = oss.ModePublic // 只添加图片尺寸规则时默认使用公开桶。
		}
		if vis != oss.ModePublic && vis != oss.ModePrivate {
			return nil, fmt.Errorf("upload.scenes[%s].visibility is required (public or private)", name)
		}
		out[name] = SceneSettings{
			Visibility: vis,        // 场景可见性，桶仍由bindScenes选择。
			Image:      spec.Image, // 保留图片规则，不在此处增加启动校验或联网依赖。
		}
	}
	return out, nil
}

// normalizeExt 统一成小写且带点，如 jpg → .jpg。
func normalizeExt(ext string) string {
	ext = strings.ToLower(strings.TrimSpace(ext))
	if ext == "" {
		return ""
	}
	if !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	return ext
}
