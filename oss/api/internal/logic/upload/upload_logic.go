package upload

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/oss/api/internal/pkg/body"
	"oa.98ent.com/p9/oss/api/internal/pkg/sniff"
	"oa.98ent.com/p9/oss/api/internal/svc"
	"oa.98ent.com/p9/oss/api/internal/types"
	"oa.98ent.com/p9/oss/api/internal/uploadlimit"
	shared "oa.98ent.com/p9/oss/common/config"
	"oa.98ent.com/p9/oss/common/object"
	"oa.98ent.com/p9/oss/common/oss"
	"oa.98ent.com/p9/oss/rpc/ossclient"

	"oa.98ent.com/p9/common/xerr"

	"github.com/zeromicro/go-zero/core/logx"
)

// Logic 处理OSS上传、访问地址和预签名请求，共用当前请求身份及生效配置。
type Logic struct {
	logx.Logger
	ctx     context.Context
	svcCtx  *svc.ServiceContext
	checked *uploadlimit.Limit // 仅供当前请求复用已通过的频率检查，日额度仍在写入前核对。
}

// NewLogic 绑定本次请求的日志和上下文，不在构造时上传、写库或调用其他服务。
func NewLogic(ctx context.Context, svcCtx *svc.ServiceContext) *Logic {
	return &Logic{
		Logger: logx.WithContext(ctx), // 日志关联本次上传或素材查询请求。
		ctx:    ctx,                   // 认证身份及请求取消信号。
		svcCtx: svcCtx,                // 当前生效的OSS配置和存储客户端。
	}
}

// CheckUploadRate 已标记图片或只允许图片的入口不读请求体，混合上传先识别文件名。
func (l *Logic) CheckUploadRate(request *http.Request, imageOnly bool) error {
	up := l.svcCtx.Upload
	if !up.ImageLimits.Enabled || !imageOnly && !imageRequest(request, up.AllowedExtensions) {
		return nil
	}
	// 先复用站点身份校验，再按已认证账号计数，预览和匿名请求不占用额度。
	if _, err := l.imageOperator(); err != nil {
		return err
	}
	limit := l.imageLimit(up, true)
	if err := limit.Attempt(l.ctx); err != nil {
		return err
	}
	l.checked = limit
	return nil
}

// imageRequest 混合文件入口最多预读64KiB表单前缀，原样放回供标准表单解析，保留原Body的关闭行为。
func imageRequest(request *http.Request, allowed []string) bool {
	imagesOnly := len(allowed) > 0
	for _, ext := range allowed {
		if !isImageExtension(ext) {
			imagesOnly = false
			break
		}
	}
	if imagesOnly {
		return true
	}
	mediaType, params, err := mime.ParseMediaType(request.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/form-data" || params["boundary"] == "" {
		return false // 交给原表单解析返回格式错误。
	}
	var prefix bytes.Buffer
	original := request.Body
	reader := multipart.NewReader(io.TeeReader(io.LimitReader(original, 64<<10), &prefix), params["boundary"])
	defer func() {
		request.Body = struct {
			io.Reader
			io.Closer
		}{
			Reader: io.MultiReader(&prefix, original), // 补回解析器预读的字节。
			Closer: original,                          // 由原HTTP请求统一关闭。
		}
	}()
	for {
		part, err := reader.NextPart()
		if err != nil {
			return false // 前缀不足时，解析后仍在Upload检查实际文件和场景。
		}
		if part.FormName() == "file" && part.FileName() != "" {
			return isImageExtension(strings.ToLower(filepath.Ext(strings.TrimSpace(part.FileName()))))
		}
	}
}

// Upload 校验文件后写入对象；imageOnly表示后台要求强制验图，不受旧普通文件场景影响。
// 对象上传成功后按原配置登记档案，不保存VIP等级、头像选择或网站设置。
func (l *Logic) Upload(scene, filename string, content []byte, imageOnly bool) (*types.FileData, error) {
	if len(content) == 0 {
		return nil, xerr.BadRequest("no file provided")
	}
	// 取得当前存储客户端和上传规则；配置了档案RPC时，Store可能通过RPC读取生效服务商。
	cli, up, err := l.svcCtx.Store(l.ctx)
	if err != nil {
		return nil, err
	}
	if int64(len(content)) > up.MaxSize {
		return nil, xerr.BadRequest("file too large")
	}
	// 规范化场景并选择桶；缺少公开桶或场景非法时不继续上传。
	scene, bucket, err := resolveBucket(up, cli, scene)
	if err != nil {
		return nil, err
	}
	filename = strings.TrimSpace(filename)
	if filename == "" {
		return nil, xerr.BadRequest("filename is required")
	}
	ext, err := checkExt(up, filename)
	if err != nil {
		return nil, err
	}
	rule := up.ImageRule(scene) // 返回独立规则；旧非图片场景没有图片规则时为nil。
	if (imageOnly || isImageExtension(ext)) && rule == nil {
		rule = shared.UploadSettings{}.ImageRule(scene) // 后台图片入口不能借public等旧文件场景跳过图片校验。
	}
	// 先验证Token并规划站点目录，身份不合法时不解码或写入图片。
	key, err := l.planUploadObject(scene, ext, rule != nil)
	if err != nil {
		return nil, err
	}
	// 未能从表单前缀确定类型或内部直接调用时补查频率，前置已通过的同一请求不重复扣次。
	limit := l.checked
	l.checked = nil
	if limit == nil {
		limit = l.imageLimit(up, rule != nil)
		if err := limit.Attempt(l.ctx); err != nil {
			return nil, err
		}
	}
	// 先核对文件头与后缀，再对图片做尺寸和完整解码检查，不只信任文件名。
	if err := sniffContent(content, ext); err != nil {
		return nil, err
	}
	// 总站和分站都在OSS按同一份YAML规则校验；原非图片场景不增加尺寸限制。
	if err := validateImage(ext, content, rule); err != nil {
		return nil, err
	}
	return l.putLimited(limit, putArgs{
		cli:         cli,                       // 当前生效对象存储客户端。
		bucket:      bucket,                    // 场景配置选择的桶。
		scene:       scene,                     // 规范化后的场景。
		key:         key,                       // 服务端生成且已核对身份的对象路径。
		name:        filename,                  // 原文件名仅用于档案。
		contentType: mime.TypeByExtension(ext), // 已与文件实际格式核对。
		content:     content,                   // 原始文件，不缩放或转码。
	})
}

// planUploadObject 图片必须有后台身份；原非图片上传沿用既有目录规划。
func (l *Logic) planUploadObject(scene, extension string, isImage bool) (string, error) {
	if !isImage {
		// 复用普通文件的旧目录规划，不额外要求图片后台身份或图片后缀。
		return object.PlanObjectKey(scene, extension, operatorCode(l.ctx))
	}
	operator, err := l.imageOperator()
	if err != nil {
		return "", err
	}
	// 统一调用OSS的图片路径规则，得到桶内Key，不在此写对象或数据库。
	key, err := object.PlanImageKey(scene, extension, operator)
	if err != nil {
		return "", xerr.BadRequest("invalid image scene or extension")
	}
	return key, nil
}

// imageOperator 图片所属站点只从认证上下文获取；总站返回空编码，预览身份不能上传。
func (l *Logic) imageOperator() (string, error) {
	claims := ctxdata.ClaimsFromCtx(l.ctx)
	if claims == nil || claims.UserID <= 0 || claims.TokenType == ctxdata.TokenTypePreview {
		return "", xerr.Forbidden("login user is required to upload images")
	}
	operator := ""
	if !claims.IsPlatform {
		if !claims.UserType.IsOperator() {
			return "", xerr.Forbidden("login operator is required to upload images")
		}
		operator = object.SanitizeOperatorCode(claims.OperatorCode)
		if operator == "" {
			return "", xerr.Forbidden("login operator is required to upload images")
		}
	}
	return operator, nil
}

// putArgs 是完成文件检查后准备上传的内容，路径与桶均由OSS端决定。
type putArgs struct {
	cli         *oss.Client // 当前生效存储客户端。
	bucket      string      // 已核对的场景存储桶。
	scene       string      // 规范化场景，用于响应及档案。
	key         string      // 服务器规划的对象Key。
	name        string      // 上传原文件名，仅写入档案。
	contentType string      // 从已检查后缀得到的内容类型。
	content     []byte      // 已检查的原始文件，不缩放或转码。
}

// putBytes 上传对象后尝试登记档案；档案登记失败沿用原日志处理，不回滚已经上传的对象。
func (l *Logic) putBytes(in putArgs) (*types.FileData, error) {
	// 这里才真正请求对象存储写入文件；失败时不会继续登记档案或返回成功素材。
	accessURL, err := in.cli.Put(l.ctx, oss.PutInput{
		Bucket:        in.bucket,                   // 当前场景对应的桶。
		Key:           in.key,                      // OSS生成的对象路径。
		Body:          bytes.NewReader(in.content), // 原始文件内容。
		ContentLength: int64(len(in.content)),      // 实际文件字节数。
		ContentType:   in.contentType,              // 已核对的文件类型。
	})
	if err != nil {
		return nil, xerr.InternalServerError(fmt.Sprintf("upload failed: %v", err))
	}
	// 配置了档案RPC时登记文件信息；未配置时Remember不写档案，不影响业务保存接口。
	l.svcCtx.Remember(l.ctx, &ossclient.FileRecordReq{
		Key:         in.key,                 // 保存对象路径供后续查找。
		Scene:       in.scene,               // 记录前端提交的规范化场景。
		Bucket:      in.bucket,              // 当前对象所在桶。
		Name:        in.name,                // 原文件名仅作档案信息。
		ContentType: in.contentType,         // 实际核对的文件类型。
		Size:        int64(len(in.content)), // 文件字节数。
	})
	return fileView(in.cli, in.scene, in.bucket, in.key, accessURL), nil
}

// sniffContent 读取文件头并调用已有格式识别组件核对后缀，不替代图片的完整解码。
func sniffContent(content []byte, ext string) error {
	header, err := sniff.PeekHeader(bytes.NewReader(content), sniff.HeaderSize)
	if err != nil {
		return xerr.InternalServerError(fmt.Sprintf("Failed to read file: %v", err))
	}
	if err := sniff.HeaderMatchesExt(ext, header); err != nil {
		return xerr.BadRequest(err.Error())
	}
	return nil
}

// FormScene 从已解析表单读取场景，空值由后续配置解析选择默认场景。
func FormScene(r *http.Request) string {
	if r == nil {
		return ""
	}
	return strings.TrimSpace(r.FormValue("scene"))
}

// ReadMultipart 限制请求字节数并读取file文件；memory以上的表单内容可落临时文件。
// 这里只解析和读取数据，图片检查在Upload执行，表单临时文件由Handler在请求结束时清理。
func ReadMultipart(r *http.Request, w http.ResponseWriter, maxSize, memory int64) (string, []byte, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxSize+shared.MaxRequestOverhead)
	if err := body.ParseForm(r, memory); err != nil {
		if body.IsTooLarge(err) {
			return "", nil, xerr.BadRequest("file too large")
		}
		return "", nil, xerr.BadRequest(err.Error())
	}
	src, file, err := body.File(r, "file")
	if err != nil {
		return "", nil, xerr.BadRequest(err.Error())
	}
	defer src.Close()
	// 复用上传体组件按真实读取量检查文件大小，处理后释放本次准备的文件资源。
	prepared, err := body.Prepare(src, file.Size, maxSize)
	defer prepared.Close()
	if err != nil {
		if body.IsTooLarge(err) {
			return "", nil, xerr.BadRequest("file too large")
		}
		return "", nil, xerr.InternalServerError(err.Error())
	}
	raw, err := io.ReadAll(prepared.Body)
	if err != nil {
		return "", nil, xerr.InternalServerError(err.Error())
	}
	return filepath.Base(file.Filename), raw, nil
}

// imageLimit 额度身份只取认证上下文；非图片请求关闭检查且不创建Redis客户端。
func (l *Logic) imageLimit(up shared.UploadSettings, image bool) *uploadlimit.Limit {
	limit := &uploadlimit.Limit{}
	if !image || !up.ImageLimits.Enabled {
		return limit
	}
	claims := ctxdata.ClaimsFromCtx(l.ctx) // 调用前已复用imageOperator校验后台身份。
	scope := "operator:" + object.SanitizeOperatorCode(claims.OperatorCode)
	if claims.IsPlatform {
		scope = "platform" // 总站与分站即使账号ID相同，也不共用额度。
	}
	limit.Client = l.svcCtx.ImageLimitRedis()                            // 首次图片请求才创建连接池。
	limit.Local = &l.svcCtx.ImageFallback                                // Redis执行失败时复用本实例的限流窗口。
	limit.Config = up.ImageLimits                                        // 当前额度配置，不受存储服务商切换影响。
	limit.Operator = scope                                               // 分站总额度或总站独立额度空间。
	limit.Account = fmt.Sprintf("%s:%d", claims.UserType, claims.UserID) // 已认证后台账号。
	return limit
}

// putLimited 图片写入前预占额度；存储确认未写入时退回，成功或状态不确定时保守计入。
func (l *Logic) putLimited(limit *uploadlimit.Limit, in putArgs) (*types.FileData, error) {
	reservation, err := limit.Reserve(l.ctx, int64(len(in.content)))
	if err != nil {
		return nil, err
	}
	result, err := l.putBytes(in)
	if err != nil && reservation != nil {
		// Put可能已写对象但生成URL或读取响应失败；不能仅凭上传错误退额度，被重复重试绕过。
		ctx, cancel := context.WithTimeout(context.WithoutCancel(l.ctx), 2*time.Second)
		defer cancel()
		exists, checkErr := in.cli.Exists(ctx, in.bucket, in.key)
		if checkErr == nil && !exists {
			reservation.Release() // 仅确认没有写入时退回；失败尝试的分钟频率不退。
		} else {
			l.Errorw("图片上传失败但对象已存在或状态不确定，保留当日额度", logx.Field("key", in.key))
		}
	}
	return result, err
}
