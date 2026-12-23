package upload

import (
	"errors"
	"fmt"
	"mime"
	"path/filepath"
	"strings"

	"oa.98ent.com/p9/oss/api/internal/types"
	"oa.98ent.com/p9/oss/common/object"
	"oa.98ent.com/p9/oss/common/oss"
	"oa.98ent.com/p9/oss/rpc/ossclient"

	"oa.98ent.com/p9/common/xerr"
)

// Presign 为原普通文件流程生成限时PUT地址，不上传文件，也不登记上传完成档案。
func (l *Logic) Presign(req *types.PresignRequest) (*types.PresignData, error) {
	if req == nil {
		req = &types.PresignRequest{}
	}
	cli, up, err := l.svcCtx.Store(l.ctx)
	if err != nil {
		return nil, err
	}
	scene, bucket, err := resolveBucket(up, cli, req.Scene)
	if err != nil {
		return nil, err
	}
	// 配有图片规则的场景必须中转解码，防止预签名直传绕过尺寸及格式检查。
	if up.ImageRule(scene) != nil {
		return nil, xerr.BadRequest("image resources must use multipart upload")
	}
	if strings.TrimSpace(req.Filename) == "" {
		return nil, xerr.BadRequest("filename is required")
	}
	if req.Size <= 0 {
		return nil, xerr.BadRequest("size is required")
	}
	if req.Size > up.PresignMaxSize {
		return nil, xerr.BadRequest("file too large")
	}
	ext, err := checkExt(up, req.Filename)
	if err != nil {
		return nil, err
	}
	if isImageExtension(ext) {
		return nil, xerr.BadRequest("image resources must use multipart upload")
	}
	// 复用普通文件目录规划；图片场景已在上方拒绝，不能通过直传绕过解码检查。
	key, err := object.PlanObjectKey(scene, ext, operatorCode(l.ctx))
	if err != nil {
		return nil, xerr.InternalServerError(fmt.Sprintf("Failed to plan key: %v", err))
	}
	contentType := mime.TypeByExtension(ext)
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	// 生成客户端后续直传所需的地址和请求头；此时对象尚未写入。
	signed, err := cli.PresignPut(l.ctx, oss.PresignPutInput{
		Bucket:        bucket,        // 场景配置对应的桶。
		Key:           key,           // 本次服务器生成的对象路径。
		ContentType:   contentType,   // 直传时需使用的内容类型。
		ContentLength: req.Size,      // 本次申报的文件字节数，完成时仍读取实际对象大小。
		TTL:           up.PresignTTL, // PUT签名有效时长，超过后不能继续用此地址上传。
	})
	if err != nil {
		return nil, xerr.InternalServerError(fmt.Sprintf("presign failed: %v", err))
	}
	accessURL, err := cli.URL(l.ctx, bucket, key)
	if err != nil {
		return nil, xerr.InternalServerError(fmt.Sprintf("url failed: %v", err))
	}
	out := &types.PresignData{
		PutURL:    signed.URL,                   // 客户端直传使用的限时地址。
		Method:    signed.Method,                // 存储要求的HTTP方法。
		Headers:   signed.Headers,               // 直传必须一并提交的请求头。
		Key:       key,                          // 完成确认时原样提交的对象Key。
		URL:       accessURL,                    // 按桶配置生成的访问地址，不表示上传已完成。
		ExpiresIn: int(up.PresignTTL.Seconds()), // PUT签名有效秒数，不是私有访问链接有效期。
		Scene:     scene,                        // 实际选定的普通文件场景。
	}
	vis := fileView(cli, scene, bucket, key, accessURL)
	out.Visibility, out.URLExpiresIn = vis.Visibility, vis.URLExpiresIn
	return out, nil
}

// Complete 检查直传对象的实际大小，再尝试登记档案；不重新上传或保存业务配置。
func (l *Logic) Complete(req *types.CompleteRequest) (*types.FileData, error) {
	if req == nil {
		req = &types.CompleteRequest{}
	}
	cli, up, err := l.svcCtx.Store(l.ctx)
	if err != nil {
		return nil, err
	}
	key := strings.TrimPrefix(strings.TrimSpace(req.Key), "/")
	if key == "" {
		return nil, xerr.BadRequest("key is required")
	}
	loc, err := resolveFromKey(up, cli, key, req.Scene)
	if err != nil {
		return nil, err
	}
	if up.ImageRule(loc.Scene) != nil || isImageExtension(loc.Ext) {
		return nil, xerr.BadRequest("image resources must use multipart upload")
	}
	if loc.Ext != "" {
		if _, err := checkExt(up, "file"+loc.Ext); err != nil {
			return nil, err
		}
	}
	// 向对象存储查询文件头信息，未完成PUT或对象不存在时拒绝完成确认。
	head, err := cli.Head(l.ctx, loc.Bucket, key)
	if err != nil {
		if errors.Is(err, oss.ErrNotFound) {
			return nil, xerr.BadRequest("object not found: PUT put_url first, then complete")
		}
		return nil, xerr.InternalServerError(fmt.Sprintf("head object: %v", err))
	}
	if head.Size > up.PresignMaxSize {
		// 沿用原流程尝试删除超限对象；删除失败不掩盖本次大小校验错误。
		_ = cli.Delete(l.ctx, loc.Bucket, key)
		return nil, xerr.BadRequest("file too large")
	}
	accessURL, err := cli.URL(l.ctx, loc.Bucket, key)
	if err != nil {
		return nil, xerr.InternalServerError(fmt.Sprintf("url failed: %v", err))
	}
	name := filepath.Base(key)
	// 对象已通过大小检查；仅在配置档案RPC时登记文件，不修改调用方业务表。
	l.svcCtx.Remember(l.ctx, &ossclient.FileRecordReq{
		Key:         key,              // 已经完成直传的对象Key。
		Scene:       loc.Scene,        // 与Key一致的普通文件场景。
		Bucket:      loc.Bucket,       // 当前服务商中的对象存储桶。
		Name:        name,             // 从对象Key取出的文件名。
		ContentType: head.ContentType, // 存储端返回的内容类型。
		Size:        head.Size,        // 对象实际字节数，不使用客户端申报值。
	})
	return fileView(cli, loc.Scene, loc.Bucket, key, accessURL), nil
}
