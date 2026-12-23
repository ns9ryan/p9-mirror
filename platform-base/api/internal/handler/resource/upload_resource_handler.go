package resource

import (
	"net/http"

	"github.com/zeromicro/go-zero/rest/httpx"

	"oa.98ent.com/p9/platform-base/api/internal/logic/resource"
	"oa.98ent.com/p9/platform-base/api/internal/svc"
	"oa.98ent.com/p9/platform-base/pkg/resourceupload"
)

// UploadResourceHandler 解析统一表单，Logic核对身份及OSS返回值，图片尺寸由OSS统一校验。
func UploadResourceHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		form, err := resourceupload.ReadForm(w, r, resourceupload.UploadLimit+resourceupload.FormOverhead)
		// 无论校验或上传是否成功，都只清理本次 multipart 临时文件。
		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll()
		}
		if err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
			return
		}
		l := resource.NewUploadResourceLogic(r.Context(), svcCtx)
		resp, err := l.UploadResource(form)
		if err != nil {
			resourceupload.SetRetryAfter(w, err) // 保留OSS图片限流的等待秒数。
			httpx.ErrorCtx(r.Context(), w, err)
		} else {
			httpx.OkJsonCtx(r.Context(), w, resp)
		}
	}
}
