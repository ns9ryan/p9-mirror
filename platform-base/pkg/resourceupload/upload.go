package resourceupload

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/logx"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/i18n"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/platform-base/pkg/resourceurl"
)

// Result 是OSS返回的素材信息，不代表业务配置已保存。
type Result struct {
	Url          string `json:"url"`            // 完整公开地址，可预览或提交保存。
	Key          string `json:"key"`            // 桶内对象路径，不含域名及桶前缀。
	Scene        string `json:"scene"`          // 实际上传场景。
	Visibility   string `json:"visibility"`     // 只允许 public。
	UrlExpiresIn int64  `json:"url_expires_in"` // 固定为 0，表示永久公开地址。
}

// Upload 转发已登录后台的图片请求；OSS校验身份、图片和路径，不在此写库或重试。
func Upload(ctx context.Context, baseURL string, form *Form, logger logx.Logger) (*Result, error) {
	// 按传输上限读取一次文件，不在调用端解码图片或判断业务目录。
	content, err := readImage(form)
	if err != nil {
		return nil, err
	}
	// 组装multipart及认证请求头，此时尚未向OSS发送文件。
	request, err := uploadRequest(ctx, baseURL, form, content)
	if err != nil {
		return nil, err
	}
	client := &http.Client{
		Timeout: 30 * time.Second, // 所有图片上传使用统一超时，仍受上层请求取消约束。
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			// 不跟随重定向，避免把登录Token和上传内容转发到其他地址。
			return http.ErrUseLastResponse
		},
	}
	// 这里实际调用OSS的POST /p9/oss/file/upload；不自动重试，避免重复创建对象。
	response, err := client.Do(request)
	if err != nil {
		logger.Errorw("后台图片调用 OSS 失败", logx.Field("scene", form.Scene), logx.Field("error", err.Error()))
		return nil, xerr.Err(http.StatusBadGateway, "resource.uploadFailed")
	}
	defer response.Body.Close()
	// 检查HTTP和业务响应，再核对场景、Key与URL是否对应；不在这里重做图片归属规则。
	result, err := decodeReply(response)
	if err != nil {
		logger.Errorw("后台图片 OSS 响应失败", logx.Field("scene", form.Scene),
			logx.Field("http_status", response.StatusCode))
		return nil, err
	}
	if !validResult(result, form.Scene) {
		logger.Errorw("后台图片 OSS 返回素材不匹配", logx.Field("scene", form.Scene),
			logx.Field("error", "invalid upload result"))
		return nil, xerr.Err(http.StatusBadGateway, "resource.uploadFailed")
	}
	return result, nil
}

// readImage 在站点校验后按32MiB传输上限读取，场景尺寸及文件规则只在OSS配置和校验。
func readImage(form *Form) ([]byte, error) {
	if form == nil || form.File == nil {
		return nil, xerr.BadRequest("common.validation_error")
	}
	if form.File.Size <= 0 || form.File.Size > UploadLimit {
		return nil, xerr.BadRequest("resource.invalidFile")
	}
	file, err := form.File.Open()
	if err != nil {
		return nil, xerr.BadRequest("resource.invalidFile")
	}
	defer file.Close()
	// 最多读上限加1字节，以真实读取量检查超限，避免只相信表单申报大小。
	content, err := io.ReadAll(io.LimitReader(file, UploadLimit+1))
	if err != nil || len(content) == 0 || int64(len(content)) > UploadLimit {
		return nil, xerr.BadRequest("resource.invalidFile")
	}
	return content, nil
}

// uploadRequest 仅使用服务端配置的 OSS 地址，透传认证链确认的令牌、IP 和语言。
func uploadRequest(ctx context.Context, baseURL string, form *Form, content []byte) (*http.Request, error) {
	endpoint, err := resourceurl.PublicURL(strings.TrimSpace(baseURL))
	if err != nil {
		return nil, xerr.Err(http.StatusServiceUnavailable, "common.service_unavailable")
	}
	endpoint.Path = strings.TrimRight(endpoint.Path, "/") + "/p9/oss/file/upload" // 根地址只取服务端配置。
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", filepath.Base(form.File.Filename))
	if err != nil {
		return nil, xerr.InternalServerError("common.internal_error")
	}
	if _, err := part.Write(content); err != nil {
		return nil, xerr.InternalServerError("common.internal_error")
	}
	if err := writer.WriteField("scene", form.Scene); err != nil {
		return nil, xerr.InternalServerError("common.internal_error")
	}
	if err := writer.Close(); err != nil {
		return nil, xerr.InternalServerError("common.internal_error")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), &body)
	if err != nil {
		return nil, xerr.InternalServerError("common.internal_error")
	}
	request.Header.Set("Content-Type", writer.FormDataContentType())
	request.Header.Set("X-Upload-Type", "image")                                // 即使scene复用了旧普通文件场景，OSS仍必须按图片检查。
	request.Header.Set("Authorization", "Bearer "+ctxdata.RawTokenFromCtx(ctx)) // 原登录Token交给对应OSS继续认证。
	// 仅已认证的分站访问身份选择分站Core；总站继续使用OSS原默认认证链。
	setAuthScope(ctx, request)
	if ip := ctxdata.ClientIPFromCtx(ctx); ip != "" {
		request.Header.Set("X-Forwarded-For", ip)
	}
	request.Header.Set("X-Lang", i18n.Lang(ctx, nil)) // 沿用调用方的提示语言，不改变图片场景。
	return request, nil
}

// decodeReply 同时核对 HTTP 状态、显式成功业务码和响应上限；隐藏下游内部错误。
func decodeReply(response *http.Response) (*Result, error) {
	if response.StatusCode == http.StatusServiceUnavailable {
		return nil, xerr.Err(http.StatusServiceUnavailable, "common.service_unavailable")
	}
	if response.StatusCode == http.StatusTooManyRequests {
		return nil, limitReply(response)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		code := response.StatusCode
		if code < 400 || code >= 500 {
			code = http.StatusBadGateway
		}
		return nil, xerr.Err(code, "resource.uploadFailed")
	}
	content, err := io.ReadAll(io.LimitReader(response.Body, (1<<20)+1)) // 响应最多1MiB，防止异常响应占用内存。
	if err != nil || len(content) > 1<<20 {
		return nil, xerr.Err(http.StatusBadGateway, "resource.uploadFailed")
	}
	var reply struct {
		Code *int    `json:"code"` // 缺失业务码不能视为成功。
		Data *Result `json:"data"` // 缺失素材或归属不符均拒绝返回。
	}
	if err := json.Unmarshal(content, &reply); err != nil {
		return nil, xerr.Err(http.StatusBadGateway, "resource.uploadFailed")
	}
	if reply.Code != nil && *reply.Code >= 400 && *reply.Code < 500 {
		// 保留参数、认证等4xx状态，不把下游原始错误文字直接返回给前端。
		return nil, xerr.Err(*reply.Code, "common.validation_error")
	}
	if reply.Code == nil || *reply.Code != 0 || reply.Data == nil {
		// 缺少显式成功码、素材数据或下游内部失败均作为异常响应，不误报上传成功。
		return nil, xerr.Err(http.StatusBadGateway, "resource.uploadFailed")
	}
	return reply.Data, nil
}

// validResult 核对响应的场景和永久公开地址，不重复解析OSS的对象目录规则。
func validResult(result *Result, scene string) bool {
	if result == nil || result.Key == "" || len(result.Url) > 1024 || result.Scene != scene ||
		result.Visibility != "public" || result.UrlExpiresIn != 0 {
		return false
	}
	locator, err := resourceurl.PublicURL(result.Url)
	return err == nil && strings.HasSuffix(locator.Path, "/"+result.Key)
}

// Verify 保存配置前请OSS核对素材场景和登录站点；只校验，不上传或修改对象。
func Verify(ctx context.Context, baseURL, scene, value string, logger logx.Logger) error {
	// 只向配置中的OSS发请求，前端提交的图片URL仅作为查询参数，不作为网络请求目标。
	endpoint, err := resourceurl.PublicURL(strings.TrimSpace(baseURL))
	if err != nil {
		return xerr.Err(http.StatusServiceUnavailable, "common.service_unavailable")
	}
	endpoint.Path = strings.TrimRight(endpoint.Path, "/") + "/p9/oss/url/detail"
	query := endpoint.Query()
	query.Set("key", value)   // 保留提交的Key或永久URL，由OSS解析新旧目录。
	query.Set("scene", scene) // 保存接口期望的素材类型，交给OSS核对。
	endpoint.RawQuery = query.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return xerr.InternalServerError("common.internal_error")
	}
	request.Header.Set("Authorization", "Bearer "+ctxdata.RawTokenFromCtx(ctx))
	// 图片保存前的归属校验与上传使用同一分站Core，不能把分站Token交给总站验证。
	setAuthScope(ctx, request)
	request.Header.Set("X-Lang", i18n.Lang(ctx, nil))
	if ip := ctxdata.ClientIPFromCtx(ctx); ip != "" {
		request.Header.Set("X-Forwarded-For", ip)
	}
	client := &http.Client{
		Timeout: 10 * time.Second, // 校验最多等待10秒，并遵循当前请求的取消信号。
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	// 实际调用OSS的GET /p9/oss/url/detail，不请求图片URL本身，也不执行本地业务保存。
	response, err := client.Do(request)
	if err != nil {
		logger.Errorw("保存图片配置前调用OSS校验失败", logx.Field("scene", scene), logx.Field("error", err.Error()))
		return xerr.Err(http.StatusBadGateway, "common.service_unavailable")
	}
	defer response.Body.Close()
	result, err := decodeReply(response)
	if err != nil {
		return err
	}
	if !validResult(result, scene) {
		return xerr.BadRequest("common.validation_error")
	}
	return nil
}
