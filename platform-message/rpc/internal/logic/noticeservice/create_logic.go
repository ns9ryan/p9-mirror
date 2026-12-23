package noticeservicelogic

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/platform-message/pkg/notice"
	"oa.98ent.com/p9/platform-message/rpc/ent"
	entnotice "oa.98ent.com/p9/platform-message/rpc/ent/notice"
	"oa.98ent.com/p9/platform-message/rpc/internal/svc"
	"oa.98ent.com/p9/platform-message/rpc/pb/message"

	"github.com/zeromicro/go-zero/core/logx"
)

type CreateLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewCreateLogic 保存当前请求上下文和数据库客户端，并初始化请求日志；此时不查询或写库。
func NewCreateLogic(ctx context.Context, svcCtx *svc.ServiceContext) *CreateLogic {
	return &CreateLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// Create 保存官方通知和待发送记录，不连接 WS，也不在此处执行发送。
func (l *CreateLogic) Create(in *message.CreateNoticeRequest) (result *message.CreateNoticeResponse, err error) {
	// 照CRM在RPC业务入口只上报一次；正文保存成功不代表WS、MQTT或接收人已确认。
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, "notice.create", &err, func(businessErr error) audit.Operation {
		return createNoticeAudit(in, result, businessErr)
	})()
	defer func() {
		if err == nil && result != nil {
			l.svcCtx.WakeNotices()
		} // 成功提交或确认原结果后才提醒发送。
	}()
	// 复用输入校验：读取内部总站身份，规范化接收范围和多语言内容，并计算请求摘要。
	req, hash, err := createInput(l.ctx, in)
	if err != nil {
		return nil, err
	}
	// 查询当前管理员同一请求编号的通知；内容相同直接复用，内容不同返回冲突，不重复写库。
	result, err = existingCreate(l.ctx, l.svcCtx.DB, req, hash)
	if err != nil || result != nil {
		return result, l.createError(err)
	}
	now := time.Now().UTC().Truncate(time.Millisecond) // 取当前UTC时间并截到毫秒，统一校验和创建时间。
	// 仅新请求核对计划时间和有效期，已存在请求不会因时间过去而失去幂等查询能力。
	if err = notice.ValidateCreateTime(req, now); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	// 核对API提供的分站ID、编码及实际接收范围；RPC本层不再跨服务查询分站。
	if err = validateTargets(req, in.Targets); err != nil {
		return nil, err
	}
	// 调用事务保存：同时写通知正文和全部分站投递记录；提交成功后才返回新通知ID。
	result, err = l.saveCreate(req, in.Targets, hash, now)
	if err == nil {
		return result, nil
	}
	// 并发请求可能已先提交；回滚后重新查询，内容一致则返回原结果。
	if ent.IsConstraintError(err) {
		result, lookupErr := existingCreate(l.ctx, l.svcCtx.DB, req, hash)
		if lookupErr != nil || result != nil {
			return result, l.createError(lookupErr)
		}
	}
	return nil, l.createError(err)
}

// validateTargets 核对 API 查询的分站，指定发送须与原始 ID 完全一致。
func validateTargets(req *notice.CreateRequest, targets []*message.NoticeTarget) error {
	if len(targets) == 0 || len(targets) > notice.MaxReceivers {
		return status.Error(codes.InvalidArgument, "实际接收分站数量须为 1～10000")
	}
	ids := make([]int64, 0, len(targets))            // 收集实际接收ID，后续与规范化的请求范围比较。
	codesSeen := make(map[string]bool, len(targets)) // 同一次创建不允许两个接收项使用相同分站编码。
	for _, target := range targets {
		code := target.GetOperatorCode()
		if !validTarget(target) {
			return status.Error(codes.InvalidArgument, "接收分站 ID 或编码无效")
		}
		if codesSeen[code] {
			return status.Error(codes.InvalidArgument, "接收分站编码无效或重复")
		}
		codesSeen[code] = true
		ids = append(ids, target.OperatorId)
	}
	slices.Sort(ids) // 只排序校验用副本，不改变投递记录的输入顺序。
	if len(slices.Compact(slices.Clone(ids))) != len(ids) {
		return status.Error(codes.InvalidArgument, "接收分站 ID 不能重复")
	}
	if !req.Receivers.IsAll && !slices.Equal(ids, req.Receivers.OperatorIDs) {
		return status.Error(codes.InvalidArgument, "接收分站与请求范围不一致")
	}
	return nil
}

// validTarget 限制站点编码格式，避免数据库保存失败。
func validTarget(target *message.NoticeTarget) bool {
	code := target.GetOperatorCode()
	return target.GetOperatorId() > 0 && code != "" && strings.TrimSpace(code) == code &&
		utf8.ValidString(code) && utf8.RuneCountInString(code) <= 64 && !strings.ContainsRune(code, 0)
}

// saveCreate 同一事务保存正文和分站投递记录；提交前任一步失败均回滚。
func (l *CreateLogic) saveCreate(req *notice.CreateRequest, targets []*message.NoticeTarget, hash string, now time.Time) (*message.CreateNoticeResponse, error) {
	// 此处实际开启数据库事务；后续正文和投递记录必须通过同一个tx写入。
	tx, err := l.svcCtx.DB.Tx(l.ctx)
	if err != nil {
		return nil, err
	}
	// 提交前任一步返回错误都会回滚；已提交或已结束事务产生的ErrTxDone无需重复报错。
	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			l.Errorf("结束通知事务失败: %v", rollbackErr)
		}
	}()
	// 先在事务中保存一份通知内容，此时尚未提交，对外不能宣告创建成功。
	row, err := l.insertNotice(tx, req, hash, now)
	if err != nil {
		return nil, err
	}
	// 再为每个接收分站保存一条待投递记录；任一批失败连同正文一起回滚。
	if err = l.insertDeliveries(tx, row.ID, targets, req.ScheduledAt, now); err != nil {
		return nil, err
	}
	// 实际提交事务，正文和所有接收分站记录同时生效；提交报错按失败处理。
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return &message.CreateNoticeResponse{
		MessageId:     row.ID,              // 已提交的通知 ID。
		ReceiverCount: int64(len(targets)), // 已提交的分站投递记录数。
		IsDuplicate:   false,               // 本次新建。
	}, nil
}

// insertNotice 保存请求摘要和多语言正文，创建人取认证上下文。
func (l *CreateLogic) insertNotice(tx *ent.Tx, req *notice.CreateRequest, hash string, now time.Time) (*ent.Notice, error) {
	// 将标题和正文分别编码为JSON；编码失败时由调用方结束并回滚整个创建事务。
	titles, err := json.Marshal(req.Titles)
	if err != nil {
		return nil, err
	}
	contents, err := json.Marshal(req.Contents)
	if err != nil {
		return nil, err
	}
	// 通过事务客户端执行INSERT，不使用普通DB客户端，以保证与投递记录共同提交。
	return tx.Notice.Create().
		SetRequestNo(req.RequestNo).                           // 创建编号。
		SetRequestHash(hash).                                  // 原始请求摘要。
		SetType(entnotice.TypeOfficial).                       // 手动官方通知。
		SetTitles(titles).                                     // 多语言标题。
		SetContents(contents).                                 // 多语言正文。
		SetIsAll(req.Receivers.IsAll).                         // 保留全部选项。
		SetSenderID(ctxdata.UserIDFromCtx(l.ctx)).             // 总站登录管理员。
		SetNillableScheduledAt(nullableTime(req.ScheduledAt)). // 0 保存为 NULL。
		SetNillableExpiresAt(nullableTime(req.ExpiresAt)).     // 0 保存为永久有效。
		SetCreatedAt(now).                                     // 与投递记录使用同一创建时间。
		SetUpdatedAt(now).                                     // 初始更新时间。
		Save(l.ctx)
}

// insertDeliveries 每批 200 条控制 SQL 参数数量；各批仍在同一事务中。
func (l *CreateLogic) insertDeliveries(tx *ent.Tx, messageID int64, targets []*message.NoticeTarget, scheduledAt int64, now time.Time) error {
	due := now // 立即通知从本次创建时间起可被后台领取。
	if scheduledAt > 0 {
		due = time.UnixMilli(scheduledAt).UTC() // 毫秒时间戳转为UTC时间，后台在到期后才领取。
	}
	// 分批只限制单条SQL的参数数量，不拆分事务，也不在这里发送通知。
	for batch := range slices.Chunk(targets, 200) {
		builders := make([]*ent.NoticeDeliveryCreate, 0, len(batch))
		for _, target := range batch {
			builder := tx.NoticeDelivery.Create().
				SetNoticeID(messageID).               // 关联通知。
				SetDeliveryNo(rand.Text()).           // 每个分站独立的投递编号。
				SetOperatorID(target.OperatorId).     // 分站 ID。
				SetOperatorCode(target.OperatorCode). // 分站编码快照。
				SetStatus(0).                         // 待发送。
				SetAttemptCount(0).                   // 尚未发送。
				SetNextAttemptAt(due).                // 立即或计划发送时间。
				SetCreatedAt(now).                    // 统一创建时间。
				SetUpdatedAt(now)                     // 初始更新时间。
			builders = append(builders, builder)
		}
		// 批量执行本批投递记录INSERT；执行成功仍需外层Commit后才算最终保存。
		if err := tx.NoticeDelivery.CreateBulk(builders...).
			Exec(l.ctx); err != nil {
			return err
		}
	}
	return nil
}

// nullableTime 将接口的 0 转为数据库 NULL，其他值保留毫秒精度。
func nullableTime(value int64) *time.Time {
	if value == 0 {
		return nil
	}
	result := time.UnixMilli(value).UTC()
	return &result
}

// createError 保留业务错误，数据库错误只写内部日志。
func (l *CreateLogic) createError(err error) error {
	if err == nil {
		return nil
	}
	if status.Code(err) == codes.AlreadyExists {
		return err
	}
	if l.ctx.Err() != nil {
		return status.FromContextError(l.ctx.Err()).Err()
	}
	l.Errorf("创建总站通知失败: %v", err)
	return status.Error(codes.Internal, "创建通知失败，请稍后重试")
}

// createNoticeAudit 只记录已提交通知编号、接收数量和调度时间，不复制正文或会员名单。
func createNoticeAudit(in *message.CreateNoticeRequest, result *message.CreateNoticeResponse, businessErr error) audit.Operation {
	if businessErr != nil || result.GetMessageId() <= 0 {
		return audit.Operation{} // 保存失败或结果未知时，不把请求内容伪装成已保存快照。
	}
	operation := audit.Resource("notice", result.GetMessageId())
	changed := 1
	if result.GetIsDuplicate() {
		changed = 0 // 网络重试取得原结果，不算再次创建通知。
	}
	operation.After = map[string]any{
		"noticeId":      result.GetMessageId(),     // 本服务已提交的通知ID。
		"requestNo":     in.GetRequestNo(),         // 原操作编号，便于关联网络重试。
		"receiverCount": result.GetReceiverCount(), // 原接收范围数量，不代表已发送或已读。
		"scheduledAt":   in.GetScheduledAt(),       // Unix毫秒，0表示立即。
		"expiresAt":     in.GetExpiresAt(),         // Unix毫秒，0表示不过期。
		"isDuplicate":   result.GetIsDuplicate(),   // 是否返回首次创建结果。
		"affectedCount": changed,                   // 本次新建数，幂等重试为0。
	}
	return operation
}
