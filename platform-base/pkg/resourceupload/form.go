// Package resourceupload 共用后台图片表单和OSS请求转发；图片、身份和路径规则由OSS处理。
package resourceupload

import (
	"mime/multipart"
	"net/http"
	"strings"

	"oa.98ent.com/p9/common/xerr"
)

const (
	UploadLimit  int64 = 32 << 20 // 两个后台的文件传输上限，场景更小的上限在OSS统一检查。
	FormOverhead int64 = 64 << 10 // 单文件及场景参数的multipart额外空间。
)

// Form 只保留允许的表单参数，不接受客户端指定站点、对象目录或对象文件名。
type Form struct {
	Scene string                // 场景只作为安全名称传给OSS。
	File  *multipart.FileHeader // 唯一文件，调用方负责清理 multipart 临时文件。
}

// ReadForm 限制请求总量，仅解析一个文件及场景参数，不解码图片或上传对象。
func ReadForm(w http.ResponseWriter, r *http.Request, maxBytes int64) (*Form, error) {
	// 请求总量包含文件和multipart字段；内存阈值为1MiB，超出部分由HTTP组件存入临时文件。
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		return nil, xerr.BadRequest("common.validation_error")
	}
	form := r.MultipartForm
	// 只允许唯一file和至多一个scene；不接受多个文件或重复的场景参数。
	if form == nil || len(form.File) != 1 || len(form.File["file"]) != 1 || len(form.Value["scene"]) > 1 {
		return nil, xerr.BadRequest("common.validation_error")
	}
	result := &Form{
		Scene: "image",              // 未提交场景时使用通用图片。
		File:  form.File["file"][0], // 只接收一个名为 file 的文件。
	}
	if len(form.Value["scene"]) == 1 {
		result.Scene = strings.ToLower(strings.TrimSpace(form.Value["scene"][0])) // 名称合法性由OSS统一检查。
		if result.Scene == "" {
			result.Scene = "image" // 空场景与未提交一致，使用后台通用图片场景。
		}
	}
	// scene存在时只允许这一项文本字段，未提交时不允许额外文本字段，包括旧min_level。
	if len(form.Value) != len(form.Value["scene"]) {
		return nil, xerr.BadRequest("common.validation_error")
	}
	return result, nil
}
