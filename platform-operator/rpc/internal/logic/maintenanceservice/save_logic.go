package maintenanceservicelogic

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"oa.98ent.com/p9/common/audit"
	"oa.98ent.com/p9/common/ctxdata"
	notice "oa.98ent.com/p9/platform-operator/pkg/maintenance"
	"oa.98ent.com/p9/platform-operator/rpc/ent"
	"oa.98ent.com/p9/platform-operator/rpc/ent/maintenancelog"
	"oa.98ent.com/p9/platform-operator/rpc/ent/operatormaintenance"
	"oa.98ent.com/p9/platform-operator/rpc/internal/svc"
	message "oa.98ent.com/p9/platform-operator/rpc/pb/platformoperatorrpc/maintenancepb"
)

type SaveLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewSaveLogic 关联当前总站操作，构造时不查询数据库。
func NewSaveLogic(ctx context.Context, svcCtx *svc.ServiceContext) *SaveLogic {
	return &SaveLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// Save 对整批做版本校验，日志、计划和下发指令同事务提交，不部分成功。
func (l *SaveLogic) Save(in *message.MaintenanceSaveRequest) (result *message.MaintenanceSaveResponse, err error) {
	changes := maintenanceAudit{}
	// 保存入口记录管理员本次操作；下游调度、改盐和回执不重复记成管理员操作。
	actionKey := maintenanceAuditAction(in.GetAction()) // 合法动作分别归类，无效参数走保存失败动作。
	defer audit.Change(l.ctx, l.svcCtx.LogCenterRpc, actionKey, &err, func(businessErr error) audit.Operation {
		return changes.operation(in, result, businessErr)
	})()
	defer func() {
		if err == nil && result != nil {
			l.svcCtx.WakeMaintenance()
		} // 成功提交或确认原结果后才提醒发送。
	}()
	// 读取API已核实的总站管理员身份，不接受请求体自报操作人。
	if err := maintenanceIdentity(l.ctx); err != nil {
		return nil, err
	}
	prepared, hash, err := prepareSave(in) // 复制、校验并规范请求，计算重试用的内容校验值。
	if err != nil {
		return nil, err
	}
	result, err = savedResult(l.ctx, l.svcCtx.DB, prepared.RequestNo, hash) // 同一管理员同编号重试返回首次结果，不重复增加版本。
	if err != nil || result != nil {
		return result, maintenanceError(l.Logger, err)
	}
	now := time.Now().UTC().Truncate(time.Millisecond) // 整批UTC毫秒，立即时间只在首次保存展开。
	if err := validateMaintenanceSchedule(prepared, now); err != nil {
		return nil, err
	}
	tx, err := l.svcCtx.DB.Tx(l.ctx) // 此处开启同库事务，不在事务内调用其他RPC。
	if err != nil {
		return nil, maintenanceError(l.Logger, err)
	}
	defer tx.Rollback() // 任一分站冲突或写入失败回滚整批。
	result = &message.MaintenanceSaveResponse{Results: make([]*message.MaintenanceResult, 0, len(prepared.Targets))}
	for _, target := range prepared.Targets {
		item, saveErr := l.saveTarget(tx, prepared, target, now, &changes) // 逐站保存计划和指令，任一分站失败就回滚整批。
		if saveErr != nil {
			return nil, maintenanceError(l.Logger, saveErr)
		}
		result.Results = append(result.Results, item)
	}
	// 操作日志保存原目标和返回结果，与整批计划、下发指令一起提交。
	original, logErr := l.saveMaintenanceLog(tx, prepared, hash, result.Results, now)
	if logErr != nil || original != nil {
		return original, logErr
	}
	if err = tx.Commit(); err != nil {
		return nil, maintenanceError(l.Logger, err)
	}
	return result, nil // 只表示设置保存，不代表分站执行。
}

// prepareSave 复制排序，编码只由API核实，不参与原始业务请求摘要。
func prepareSave(in *message.MaintenanceSaveRequest) (*message.MaintenanceSaveRequest, string, error) {
	if err := validateMaintenanceSave(in); err != nil {
		return nil, "", err
	}
	result := proto.Clone(in).(*message.MaintenanceSaveRequest) // 修改副本，保留调用方原始请求。
	// 按分站ID固定处理顺序，减小并发锁冲突，也让重试摘要稳定。
	slices.SortFunc(result.Targets, func(left, right *message.MaintenanceTarget) int {
		if left.GetOperatorId() < right.GetOperatorId() {
			return -1
		}
		if left.GetOperatorId() > right.GetOperatorId() {
			return 1
		}
		return 0
	})
	if err := normalizeMaintenanceMessages(result.Messages); err != nil {
		return nil, "", err
	}
	if result.Action == "open" && len(result.Messages) > 0 {
		return nil, "", status.Error(codes.InvalidArgument, "恢复开放不接受新文案")
	}
	previous := int64(0)
	for _, target := range result.Targets {
		if target.GetOperatorId() <= previous || target.GetExpectedRevision() < 0 ||
			target.GetExpectedRevision() == math.MaxInt64 {
			return nil, "", status.Error(codes.InvalidArgument, "分站ID重复或版本无效")
		}
		previous = target.OperatorId
	}
	canonical := proto.Clone(result).(*message.MaintenanceSaveRequest) // 另建摘要副本，不改实际用于下发的目标。
	for _, target := range canonical.Targets {
		target.OperatorCode = "" // 编码由API查资料得出；摘要按前端提交的ID和版本计算。
	} // 仅修改摘要副本，保留原接收范围。
	encoded, err := proto.MarshalOptions{Deterministic: true}.Marshal(canonical)
	if err != nil {
		return nil, "", err
	}
	digest := sha256.Sum256(encoded)
	return result, hex.EncodeToString(digest[:]), nil
}

// savedResult 重试返回首次结果，不重算立即时间或操作新分站。
func savedResult(ctx context.Context, db *ent.Client, no, hash string) (*message.MaintenanceSaveResponse, error) {
	row, err := db.MaintenanceLog.Query().
		Where(maintenancelog.SenderIDEQ(ctxdata.ClaimsFromCtx(ctx).UserID), maintenancelog.RequestNoEQ(no)).
		Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if row.RequestHash != hash {
		return nil, status.Error(codes.AlreadyExists, "维护请求编号已用于其他内容")
	}
	result := &message.MaintenanceSaveResponse{IsDuplicate: true}
	if err = json.Unmarshal(row.Results, &result.Results); err != nil {
		return nil, err
	}
	return result, nil
}

// saveLog 将各分站原结果和目标快照写入当前事务，提交由外层统一完成。
func (l *SaveLogic) saveLog(tx *ent.Tx, in *message.MaintenanceSaveRequest, hash string, results []*message.MaintenanceResult, now time.Time) error {
	encoded, err := json.Marshal(results) // 保存首次各分站的版本和指令编号，重试时原样返回。
	if err != nil {
		return err
	}
	targets, err := json.Marshal(in.Targets) // 保存本次目标快照，日志可按分站筛选。
	if err != nil {
		return err
	}
	texts, err := json.Marshal(in.Messages) // 本次请求独立快照，后续计划修改不覆盖。
	if err != nil {
		return err
	}
	return tx.MaintenanceLog.Create().
		SetMessages(texts).                               // 原请求的多语言文字，与日志同事务提交。
		SetRequestNo(in.RequestNo).                       // 本次请求编号，重复请求按此查重。
		SetRequestHash(hash).                             // 对应请求内容的SHA-256。
		SetSenderID(ctxdata.ClaimsFromCtx(l.ctx).UserID). // 从认证上下文取得总站管理员ID。
		SetAction(in.Action).                             // 记录设置维护、恢复开放或踢人。
		SetTargets(targets).                              // 操作时核实的目标分站快照。
		SetResults(encoded).                              // 首次保存结果，不表示分站已执行。
		SetCreatedAt(now).                                // 本次首次保存的UTC时间。
		Exec(l.ctx)
}

// saveTarget 按ID顺序原子比较版本取得行锁，旧页面操作不能覆盖新计划。
func (l *SaveLogic) saveTarget(tx *ent.Tx, in *message.MaintenanceSaveRequest, target *message.MaintenanceTarget, now time.Time, changes *maintenanceAudit) (*message.MaintenanceResult, error) {
	if !notice.MaintenanceRequestPattern.MatchString(target.GetOperatorCode()) {
		return nil, status.Error(codes.InvalidArgument, "分站编码未核实")
	}
	// 首次设置时建立分站计划，已有记录保留原值，随后比较版本。
	err := tx.OperatorMaintenance.Create().
		SetOperatorID(target.OperatorId).     // 资料服务核实的分站ID。
		SetOperatorCode(target.OperatorCode). // 资料服务核实的分站编码。
		OnConflictColumns(operatormaintenance.FieldOperatorID).
		Ignore(). // 冲突时保留原计划并返回主键，随后仍须校验版本，不能覆盖旧字段。
		Exec(l.ctx)
	if err != nil {
		return nil, err
	}
	// 只更新页面提交版本仍匹配的记录，避免旧页面覆盖别人的新设置。
	count, err := tx.OperatorMaintenance.Update().
		Where(operatormaintenance.OperatorIDEQ(target.OperatorId),
									operatormaintenance.OperatorCodeEQ(target.OperatorCode),
									operatormaintenance.RevisionEQ(target.ExpectedRevision)).
		SetRevision(target.ExpectedRevision + 1).         // 只有旧版匹配时才递增版本。
		SetSenderID(ctxdata.ClaimsFromCtx(l.ctx).UserID). // 从认证上下文取得总站管理员ID。
		SetUpdatedAt(now).                                // 本次记录更新时间。
		Save(l.ctx)
	if err != nil {
		return nil, err
	}
	if count == 0 {
		return nil, status.Error(codes.Aborted, "分站维护设置已变化，请刷新后重试")
	}
	row, err := tx.OperatorMaintenance.Query().
		Where(operatormaintenance.OperatorIDEQ(target.OperatorId)).
		Only(l.ctx)
	if err != nil {
		return nil, err
	}
	encoded, update, err := prepareMaintenanceCommand(row, in, now, tx)
	if err != nil {
		return nil, err
	}
	noticeID, err := l.saveInstruction(tx, target, encoded, now) // 保存到维护投递表，不在这里直接连接agent。
	if err != nil {
		return nil, err
	}
	// 把当前计划关联到本次指令，列表可据此查询下发状态。
	if err = update.SetNoticeID(noticeID).
		Exec(l.ctx); err != nil {
		return nil, err
	}
	if l.svcCtx.LogCenterRpc != nil {
		// 原行锁内数据与已执行的更新器组成快照，不额外读库；外层提交失败时不对外上报快照。
		changes.record(row, target.ExpectedRevision, update.Mutation())
	}
	return &message.MaintenanceResult{
		OperatorId: target.OperatorId, // 本次目标分站ID。
		Revision:   row.Revision,      // 本次保存的新维护版本。
		NoticeId:   noticeID,          // 下发指令ID，不代表分站已经执行。
	}, nil
}

// saveInstruction 维护任务在当前事务保存，提交后交独立后台经di原任务WS下发。
func (l *SaveLogic) saveInstruction(tx *ent.Tx, target *message.MaintenanceTarget, payload json.RawMessage, now time.Time) (int64, error) {
	delivery := &ent.MaintenanceDelivery{
		DeliveryNo:   rand.Text(),                         // 本次投递的固定编号。
		OperatorCode: target.OperatorCode,                 // 经总站核实的分站编码。
		SenderID:     ctxdata.ClaimsFromCtx(l.ctx).UserID, // 当前总站操作人。
		Payload:      payload,                             // 包含实际下发文案的指令快照。
	}
	// 复用下发编码校验每站完整任务，任一超限由外层事务回滚整批计划和投递。
	if _, err := svc.MaintenanceTaskParams(delivery); err != nil {
		return 0, err
	}
	row, err := tx.MaintenanceDelivery.Create().
		SetDeliveryNo(delivery.DeliveryNo).     // 与校验使用同一编号，重试不变。
		SetOperatorID(target.OperatorId).       // 经API核实的分站资料ID。
		SetOperatorCode(delivery.OperatorCode). // 调度按现有关系定位节点。
		SetSenderID(delivery.SenderID).         // 原总站操作人。
		SetPayload(delivery.Payload).           // 保存已校验的维护快照。
		SetNextAttemptAt(now).                  // 提交后可立即下发。
		SetCreatedAt(now).                      // 首次保存时刻。
		Save(l.ctx)
	if err != nil {
		return 0, err
	}
	return row.ID, nil
}

var maintenanceLanguagePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,63}$`)

// normalizeMaintenanceMessages 校验并排序克隆后的文案，调整语言顺序不改变重试摘要。
func normalizeMaintenanceMessages(messages []*message.MaintenanceText) error {
	if len(messages) > 20 {
		return status.Error(codes.InvalidArgument, "维护文案最多20种语言")
	}
	seen := make(map[string]bool, len(messages))
	for _, item := range messages {
		if item == nil {
			return status.Error(codes.InvalidArgument, "维护文案不能为空")
		}
		item.LanguageCode = strings.TrimSpace(item.LanguageCode)
		language := strings.ToLower(item.LanguageCode) // 只用于去重，不改变展示的语言编码。
		if !maintenanceLanguagePattern.MatchString(item.LanguageCode) || seen[language] ||
			!utf8.ValidString(item.Text) || strings.TrimSpace(item.Text) == "" || utf8.RuneCountInString(item.Text) > 20000 {
			return status.Error(codes.InvalidArgument, "维护语言重复或格式无效，正文须为1～20000字")
		}
		seen[language] = true
	}
	slices.SortFunc(messages, func(left, right *message.MaintenanceText) int {
		return strings.Compare(strings.ToLower(left.LanguageCode), strings.ToLower(right.LanguageCode))
	})
	return nil
}

// hasMaintenancePlan 手动计划须明确开放，自动计划到期后禁止踢线重放旧时段。
func hasMaintenancePlan(row *ent.OperatorMaintenance, now time.Time) bool {
	return row.StartsAt != nil && row.EndsAt != nil && !maintenanceExpired(row, now)
}

// validateMaintenanceStart 新预约保留一分钟时钟容差，编辑同一计划允许沿用原开始时间。
func validateMaintenanceStart(row *ent.OperatorMaintenance, in *message.MaintenanceSaveRequest, now time.Time) error {
	if in.Action != "apply" || in.StartsAt == 0 || in.StartsAt >= now.Add(-time.Minute).UnixMilli() {
		return nil
	}
	if hasMaintenancePlan(row, now) && row.StartsAt.UnixMilli() == in.StartsAt {
		return nil
	}
	return status.Error(codes.InvalidArgument, "新维护开始时间不能早于当前超过1分钟")
}

// prepareMaintenanceCommand 保留原计划文字或保存新文字，并为本次投递生成固定快照；不执行SQL。
func prepareMaintenanceCommand(row *ent.OperatorMaintenance, in *message.MaintenanceSaveRequest, now time.Time, tx *ent.Tx) ([]byte, *ent.OperatorMaintenanceUpdateOne, error) {
	// 锁定分站后才允许沿用该站有效计划的历史开始时间，避免把过期计划当作新预约。
	if err := validateMaintenanceStart(row, in, now); err != nil {
		return nil, nil, err
	}
	var err error
	texts := row.Messages // 未填写的踢线或恢复开放继续携带原计划文案。
	if in.Action == "apply" || len(in.Messages) > 0 {
		texts, err = json.Marshal(in.Messages)
		if err != nil {
			return nil, nil, err
		}
	}
	command := notice.OperatorMaintenanceCommand{
		Revision:  row.Revision,    // 本次保存的新维护版本。
		Action:    in.Action,       // 本次操作：apply、open或kick。
		CreatedAt: now.UnixMilli(), // 指令首次签发Unix毫秒，重试不改变。
	}
	if len(texts) > 0 {
		if err := json.Unmarshal(texts, &command.Messages); err != nil {
			return nil, nil, err
		}
	}
	update := tx.OperatorMaintenance.UpdateOne(row).
		SetMessages(texts) // 当前计划保存完整文案，历史投递保持原快照。
	if in.Action == "apply" {
		start := time.UnixMilli(in.StartsAt).UTC()
		if in.StartsAt == 0 {
			start = now // 前端传0表示立即开始，只在首次保存时取当前时间。
		}
		end := time.UnixMilli(in.EndsAt).UTC()
		update.
			SetStartsAt(start).              // 保存展开后的维护开始时间。
			SetEndsAt(end).                  // 保存维护结束时间。
			SetAutoOpen(in.AutoOpen).        // 保存本次选择的结束方式。
			SetNotifyBefore(in.NotifyBefore) // 保存是否提前提醒。
		command.StartsAt = start.UnixMilli()   // 固化首次开始时间。
		command.EndsAt = end.UnixMilli()       // 固化预计结束时间。
		command.AutoOpen = in.AutoOpen         // 指令和总站计划使用同一结束方式。
		command.NotifyBefore = in.NotifyBefore // 固化本次提醒选项。
	} else if in.Action == "open" {
		update.
			SetAutoOpen(false).    // 恢复开放后清除自动结束设置。
			ClearStartsAt().       // 恢复开放，清除总站计划开始时间。
			ClearEndsAt().         // 清除总站计划结束时间。
			SetNotifyBefore(false) // 取消这份计划的提前提醒。
	} else if hasMaintenancePlan(row, now) {
		// 踢人附带现有计划，防止分站乱序接收时只收到踢人却丢失时段。
		command.StartsAt = row.StartsAt.UnixMilli() // 踢线继承现有计划。
		command.EndsAt = row.EndsAt.UnixMilli()     // 继承计划截止时间。
		command.AutoOpen = row.AutoOpen             // 踢线不得改变原结束方式。
		command.NotifyBefore = row.NotifyBefore     // 沿用原提醒选项。
	} else if row.StartsAt == nil && row.EndsAt == nil || maintenanceExpired(row, now) {
		// 踢线先于上一版开放到达时，分站也能凭本次快照结束旧维护或预约。
		command.SyncOpen = true
	}
	encoded, err := json.Marshal(command) // 序列化独立维护数据，供独立维护任务下发。
	if err != nil {
		return nil, nil, err
	}
	return encoded, update, nil
}

// saveMaintenanceLog 唯一编号冲突时先回滚事务，再核对首次结果；不把其他约束错误当成功。
func (l *SaveLogic) saveMaintenanceLog(tx *ent.Tx, in *message.MaintenanceSaveRequest, hash string, results []*message.MaintenanceResult, now time.Time) (*message.MaintenanceSaveResponse, error) {
	if err := l.saveLog(tx, in, hash, results, now); err != nil {
		_ = tx.Rollback() // 并发编号冲突必须先回滚再查询首次结果。
		if ent.IsConstraintError(err) {
			original, lookupErr := savedResult(l.ctx, l.svcCtx.DB, in.RequestNo, hash)
			if original != nil || lookupErr != nil {
				return original, maintenanceError(l.Logger, lookupErr)
			}
		}
		return nil, maintenanceError(l.Logger, err)
	}
	return nil, nil
}

// validateMaintenanceSave 核对原始请求形状和时段，排序与规范化只在后续克隆副本上进行。
func validateMaintenanceSave(in *message.MaintenanceSaveRequest) error {
	if in == nil || !notice.MaintenanceRequestPattern.MatchString(in.GetRequestNo()) || len(in.GetTargets()) == 0 ||
		len(in.Targets) > 100 {
		return status.Error(codes.InvalidArgument, "请求编号或分站数量无效，最多100个")
	}
	if in.Action != "apply" && in.Action != "open" && in.Action != "kick" {
		return status.Error(codes.InvalidArgument, "维护操作无效")
	}
	if in.StartsAt < 0 || in.EndsAt < 0 || in.EndsAt > 253402300799999 {
		return status.Error(codes.InvalidArgument, "维护时间无效")
	}
	if in.Action != "apply" && (in.StartsAt != 0 || in.EndsAt != 0 || in.NotifyBefore || in.AutoOpen) {
		return status.Error(codes.InvalidArgument, "开放和踢线不接收时段或自动开放设置")
	}
	return nil
}

// validateMaintenanceSchedule 首次保存才核对当前时间；重复编号已在此前返回原结果。
func validateMaintenanceSchedule(in *message.MaintenanceSaveRequest, now time.Time) error {
	if in.Action != "apply" {
		return nil
	}
	if in.EndsAt <= 0 {
		return status.Error(codes.InvalidArgument, "请设置维护结束时间")
	}
	if in.EndsAt <= now.UnixMilli() {
		return status.Error(codes.InvalidArgument, "原定维护结束时间已到，请重新选择晚于当前时间的结束时间")
	}
	if in.EndsAt <= in.StartsAt {
		return status.Error(codes.InvalidArgument, "维护结束时间须晚于开始时间")
	}
	return nil
}

// maintenanceAuditPlan 只保存计划摘要；不复制语言正文、服务凭据或管理员会话摘要。
type maintenanceAuditPlan struct {
	OperatorID   int64  `json:"operatorId"`   // 事务核实的目标分站ID。
	OperatorCode string `json:"operatorCode"` // 事务核实的目标分站编码。
	Revision     int64  `json:"revision"`     // 保存前或保存后的计划版本。
	StartsAt     int64  `json:"startsAt"`     // Unix毫秒，0表示没有维护时段。
	EndsAt       int64  `json:"endsAt"`       // Unix毫秒，0表示没有维护时段。
	NotifyBefore bool   `json:"notifyBefore"` // 是否开启提前提醒。
	AutoOpen     bool   `json:"autoOpen"`     // 是否到结束时间自动开放。
}

// maintenanceAudit 沿用RPC原事务收集状态，提交失败、回滚或幂等返回时不伪造变更。
type maintenanceAudit struct {
	before          []maintenanceAuditPlan // 原计划摘要，顺序与事务处理的目标一致。
	after           []maintenanceAuditPlan // 本次实际UPDATE对应的新摘要。
	messagesChanged bool                   // 文案是否变化，只记标记，不复制可能超长的正文。
}

// maintenanceAuditAction 三种合法操作分别登记；参数错误使用通用保存动作记录失败。
func maintenanceAuditAction(action string) string {
	switch action {
	case "apply", "open", "kick":
		return "operator.maintenance." + action
	default:
		return "operator.maintenance.save"
	}
}

// record 读取已经取得行锁的旧记录及同一UPDATE的字段值，不发送SQL或RPC。
func (changes *maintenanceAudit) record(row *ent.OperatorMaintenance, revision int64, mutation *ent.OperatorMaintenanceMutation) {
	before := maintenanceAuditPlan{
		OperatorID:   row.OperatorID,   // 与原事务核实结果相同。
		OperatorCode: row.OperatorCode, // 目标站点，不改操作人的总站归属。
		Revision:     revision,         // 行锁已递增版本，用原比较版本还原变更前值。
		NotifyBefore: row.NotifyBefore, // 旧提醒开关。
		AutoOpen:     row.AutoOpen,     // 旧结束方式。
	}
	if row.StartsAt != nil {
		before.StartsAt = row.StartsAt.UnixMilli() // 旧开始Unix毫秒。
	}
	if row.EndsAt != nil {
		before.EndsAt = row.EndsAt.UnixMilli() // 旧结束Unix毫秒。
	}
	after := before // 未更新字段保留原值，踢线不得伪造一份新维护计划。
	after.Revision = row.Revision
	if value, ok := mutation.StartsAt(); ok {
		after.StartsAt = value.UnixMilli() // 立即维护使用原事务已展开的实际开始时间。
	} else if mutation.StartsAtCleared() {
		after.StartsAt = 0
	}
	if value, ok := mutation.EndsAt(); ok {
		after.EndsAt = value.UnixMilli()
	} else if mutation.EndsAtCleared() {
		after.EndsAt = 0
	}
	if value, ok := mutation.AutoOpen(); ok {
		after.AutoOpen = value
	}
	if value, ok := mutation.NotifyBefore(); ok {
		after.NotifyBefore = value
	}
	if texts, ok := mutation.Messages(); ok && !bytes.Equal(texts, row.Messages) {
		changes.messagesChanged = true // 只说明文案变化，不把通知正文写进统一审计。
	}
	changes.before = append(changes.before, before)
	changes.after = append(changes.after, after)
}

// operation 只有事务提交成功才附前后状态；批量操作不伪装成单个目标。
func (changes *maintenanceAudit) operation(in *message.MaintenanceSaveRequest, result *message.MaintenanceSaveResponse, businessErr error) audit.Operation {
	operation := audit.Operation{}
	if len(changes.before) == 1 {
		operation.TargetType = "operator"
		operation.TargetID = changes.before[0].OperatorCode // 已由当前事务核实的站点编码。
	}
	if businessErr != nil || result == nil {
		return operation // 失败只保留已核实目标，不附未提交数据。
	}
	count := len(result.Results)
	if result.IsDuplicate {
		count = 0 // 首次保存的结果被查询返回，不算再次修改所有分站。
	} else {
		operation.Before = map[string]any{"plans": changes.before}
	}
	after := map[string]any{
		"requestNo":       in.GetRequestNo(),       // 管理员原操作编号。
		"action":          in.GetAction(),          // apply设置、open开放或kick踢线。
		"affectedCount":   count,                   // 本次保存目标数，幂等重试为0。
		"isDuplicate":     result.IsDuplicate,      // 是否返回原操作结果。
		"messagesChanged": changes.messagesChanged, // 仅记录文案变更标记。
	}
	if !result.IsDuplicate {
		after["plans"] = changes.after // 已提交的实际时间与设置。
	}
	operation.After = after
	return operation
}
