package upload

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	ulogic "oa.98ent.com/p9/oss/api/internal/logic/upload"
	"oa.98ent.com/p9/oss/api/internal/svc"
	"oa.98ent.com/p9/oss/api/internal/uploadlimit"

	"github.com/zeromicro/go-zero/rest/httpx"
)

// UploadHandler 中转上传。
// @Tags 上传
// @Summary 上传
// @Accept multipart/form-data
// @Produce json
// @Param file formData file true "文件"
// @Param scene formData string false "图片场景；不传则使用 default_scene，合法场景可按需配置"
// @Success 200 {object} types.FileReply
// @Router /file/upload [post]
func UploadHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		up := svcCtx.Upload
		logic := ulogic.NewLogic(r.Context(), svcCtx)
		imageOnly := strings.EqualFold(r.Header.Get("X-Upload-Type"), "image")
		// 在解析完整表单之前校验图片请求频率，拒绝时不读取文件内容。
		if err := logic.CheckUploadRate(r, imageOnly); err != nil {
			writeUploadError(w, r, err)
			return
		}
		name, content, err := ulogic.ReadMultipart(r, w, up.MaxSize, up.MultipartMemory)
		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll()
		}
		if err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
			return
		}
		scene := ulogic.FormScene(r)
		// 后台转发标记image时强制验图；未标记的旧普通文件上传仍沿用原协议。
		resp, err := logic.Upload(scene, name, content, imageOnly)
		if err != nil {
			writeUploadError(w, r, err)
		} else {
			httpx.OkJsonCtx(r.Context(), w, resp)
		}
	}
}

// writeUploadError 前置频率检查和写入前额度检查共用原有错误格式和等待秒数。
func writeUploadError(w http.ResponseWriter, r *http.Request, err error) {
	var rejected *uploadlimit.Rejection
	if errors.As(err, &rejected) {
		w.Header().Set("Retry-After", strconv.FormatInt(rejected.RetryAfter, 10))
		w.Header().Add("Access-Control-Expose-Headers", "Retry-After") // 浏览器可读取等待秒数。
	}
	httpx.ErrorCtx(r.Context(), w, err)
}
