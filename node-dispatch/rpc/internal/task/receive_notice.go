package task

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"oa.98ent.com/p9/node-dispatch/rpc/ent"
	"oa.98ent.com/p9/node-dispatch/rpc/ent/noticetask"
	"oa.98ent.com/p9/node-dispatch/rpc/internal/protocol"
)

var noticeDeliveryPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
var noticeLanguagePattern = regexp.MustCompile(`^[A-Za-z]{2,8}(-[A-Za-z0-9]{1,8})*$`)

// ReceiveNotice 保存独立通知任务；分站离线也可接收，由通知后台下发，不查询 Agent 节点。
func (s *Service) ReceiveNotice(ctx context.Context, in protocol.NoticeSubmitData) (*SubmitResponse, error) {
	// 复用通知字段校验，拒绝非法身份标识、时间及多语言正文，不接收维护操作。
	if err := validateNotice(in); err != nil {
		return nil, err
	}
	// 通知使用独立表和投递唯一索引，不占用原运维请求编号。
	row, err := s.findNotice(ctx, in)
	if err != nil || row != nil {
		return row, err
	}
	if in.ExpiresAt > 0 && in.ExpiresAt <= time.Now().UnixMilli() {
		return nil, status.Error(codes.InvalidArgument, "通知已过期")
	}
	params, err := json.Marshal(in) // 将第一次提交的完整通知编码为快照，后续下发不重新拼接正文。
	if err != nil {
		return nil, err
	}
	if len(params) > 4<<20 {
		return nil, status.Error(codes.InvalidArgument, "通知正文超过4 MiB")
	}
	var expiresAt *time.Time
	if in.ExpiresAt > 0 {
		value := time.UnixMilli(in.ExpiresAt).UTC() // 正数毫秒时间戳转为UTC，0保持NULL表示永久有效。
		expiresAt = &value
	}
	// 单条INSERT原子保存调度任务，不开启显式多语句事务，也不在受理阶段发送给agent。
	data, err := s.db.NoticeTask.Create().
		SetTaskNo(uuid.NewString()).      // 独立通知任务编号，不进入 Agent 任务表。
		SetDeliveryNo(in.DeliveryNo).     // 总站原投递编号，唯一约束用于并发去重。
		SetMessageID(in.MessageID).       // 原通知ID。
		SetOperatorCode(in.OperatorCode). // 目标分站，后续按此找通知连接。
		SetPayload(params).               // 保存首次提交快照，重试不覆盖。
		SetNillableExpiresAt(expiresAt).  // 0表示永久有效，保存为NULL。
		Save(ctx)
	if err != nil {
		// 唯一索引处理并发创建；冲突后重新核对内容，不能直接当成成功。
		if ent.IsConstraintError(err) {
			row, lookupErr := s.findNotice(ctx, in)
			if lookupErr != nil || row != nil {
				return row, lookupErr
			}
		}
		return nil, err
	}
	s.WakeNotices() // INSERT成功后才唤醒；信号丢失仍可从数据库恢复。
	return &SubmitResponse{
		TaskNo: data.TaskNo, // 仅表示调度任务已持久化。
	}, nil
}

// findNotice 比较同一投递的快照；只忽略提交时间，编号相同但内容不同则拒绝。
func (s *Service) findNotice(ctx context.Context, in protocol.NoticeSubmitData) (*SubmitResponse, error) {
	// 实际按总站投递编号查询通知任务；未命中不补写，命中后继续比较正文快照。
	row, err := s.db.NoticeTask.Query().
		Where(noticetask.DeliveryNoEQ(in.DeliveryNo)).
		Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var stored protocol.NoticeSubmitData
	if err = json.Unmarshal(row.Payload, &stored); err != nil {
		return nil, err
	}
	stored.SentAt = in.SentAt // 仅忽略每次提交会变化的时间。
	left, err := json.Marshal(stored)
	if err != nil {
		return nil, err
	}
	right, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	same, err := equalJSON(left, right) // 复用JSON内容比较，排除对象字段排列造成的字节差异。
	if err != nil {
		return nil, err
	}
	if !same {
		return nil, status.Error(codes.AlreadyExists, "投递编号已用于其他通知内容")
	}
	s.WakeNotices() // 重复提交只提醒检查，不重置任务状态、次数或重试时间。
	return &SubmitResponse{
		TaskNo: row.TaskNo, // 重复提交返回原任务，不再次保存。
	}, nil
}

// validateNotice 校验目标和时间，只接收官方通知，维护指令走原业务任务WS。
func validateNotice(in protocol.NoticeSubmitData) error {
	if err := validateNoticeReceiver(in); err != nil {
		return err
	}
	if in.Type != "official" || len(in.Maintenance) != 0 || in.OperatorMaintenance != nil {
		return status.Error(codes.InvalidArgument, "当前只接收手动官方通知")
	}
	if in.SentAt <= 0 || in.SentAt > 253402300799999 ||
		in.ExpiresAt < 0 || in.ExpiresAt > 253402300799999 {
		return status.Error(codes.InvalidArgument, "通知时间无效")
	}
	return validateNoticeTexts(in.Titles, in.Contents)
}

// validateNoticeReceiver 核对通知、投递及接收分站标识，不使用分站 ID 查询调度本地节点。
func validateNoticeReceiver(in protocol.NoticeSubmitData) error {
	if in.MessageID <= 0 || in.OperatorID <= 0 || in.SenderID <= 0 ||
		!noticeDeliveryPattern.MatchString(in.DeliveryNo) {
		return status.Error(codes.InvalidArgument, "通知 ID、投递编号或创建人无效")
	}
	if strings.TrimSpace(in.OperatorCode) != in.OperatorCode || in.OperatorCode == "" ||
		!utf8.ValidString(in.OperatorCode) || utf8.RuneCountInString(in.OperatorCode) > 64 ||
		strings.ContainsRune(in.OperatorCode, 0) {
		return status.Error(codes.InvalidArgument, "分站编码无效")
	}
	return nil
}

// validateNoticeTexts 限制 1～20 种语言，标题 200 字、正文 20000 字，语言不能重复或缺失。
func validateNoticeTexts(titles, contents []protocol.NoticeText) error {
	if len(titles) == 0 || len(titles) > 20 || len(titles) != len(contents) {
		return status.Error(codes.InvalidArgument, "通知标题和正文语言不完整")
	}
	seen := make(map[string]bool, len(titles))
	for i, title := range titles {
		key := strings.ToLower(title.LanguageCode)
		if title.LanguageCode != contents[i].LanguageCode || seen[key] || len(key) > 35 ||
			!noticeLanguagePattern.MatchString(title.LanguageCode) {
			return status.Error(codes.InvalidArgument, "通知语言无效或重复")
		}
		if !validNoticeText(title.Text, 200) || !validNoticeText(contents[i].Text, 20000) {
			return status.Error(codes.InvalidArgument, "通知标题或正文无效或超长")
		}
		seen[key] = true
	}
	return nil
}

// validNoticeText 拒绝空白、无效编码和零字符；保留正文原文。
func validNoticeText(text string, limit int) bool {
	return strings.TrimSpace(text) != "" && utf8.ValidString(text) &&
		!strings.ContainsRune(text, 0) && utf8.RuneCountInString(text) <= limit
}
