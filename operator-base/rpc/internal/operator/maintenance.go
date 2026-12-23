package operator

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/operator-base/rpc/ent"
	"oa.98ent.com/p9/operator-base/rpc/ent/maintenancecommand"
	"oa.98ent.com/p9/operator-base/rpc/ent/maintenanceevent"
	"oa.98ent.com/p9/operator-base/rpc/ent/operatormaintenance"
	maintenance "oa.98ent.com/p9/operator-base/rpc/pb/operatorbaserpc/operatorpb"
)

var maintenanceCode = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`) // 分站编码和投递编号限1～64位，首位为字母或数字。

// AuthorizeMaintenance 核对agent独立服务凭据；缺配置拒绝维护请求，不影响原服务启动。
func (d *Service) AuthorizeMaintenance(ctx context.Context) error {
	values := metadata.ValueFromIncomingContext(ctx, "x-maintenance-key") // 读取agent服务密钥，不使用管理员登录Token。
	if len(values) != 1 || len(values[0]) < 32 || len(values[0]) > 256 {
		return status.Error(codes.Unauthenticated, "维护服务凭据无效")
	}
	expected, err := hex.DecodeString(d.config.MaintenanceSecretHash) // 把配置中的密钥哈希转为字节，供后面比较。
	actual := sha256.Sum256([]byte(values[0]))                        // 不记录密钥，配置保存SHA-256。
	// 使用固定时间比较密钥哈希，避免按字符比较泄露匹配情况。
	if err != nil || len(expected) != sha256.Size || subtle.ConstantTimeCompare(expected, actual[:]) != 1 {
		return status.Error(codes.Unauthenticated, "维护服务凭据无效")
	}
	return nil
}

// ValidateMaintenance 只校验独立维护契约，apply允许过期计划用于断线后校准，不重放过期踢线。
func ValidateMaintenance(in *maintenance.ApplyMaintenanceReq) error {
	if err := validateMaintenanceIdentity(in); err != nil {
		return err
	}
	if err := validateMaintenanceTimes(in); err != nil {
		return err
	}
	return validateMaintenanceMessages(in.Messages)
}

// validateMaintenanceIdentity 只验证指令身份和动作，不读库或修改调用方请求。
func validateMaintenanceIdentity(in *maintenance.ApplyMaintenanceReq) error {
	if in == nil || !maintenanceCode.MatchString(in.GetOperatorCode()) ||
		!maintenanceCode.MatchString(in.GetDeliveryNo()) || in.GetRevision() <= 0 || in.GetSenderId() <= 0 ||
		in.GetCreatedAt() <= 0 || in.GetCreatedAt() > 253402300799999 {
		return status.Error(codes.InvalidArgument, "维护身份、版本或编号无效")
	}
	if in.Action != "apply" && in.Action != "open" && in.Action != "kick" {
		return status.Error(codes.InvalidArgument, "维护操作无效")
	}
	return nil
}

// validateMaintenanceTimes 允许过期计划校准状态；过期踢线是否执行由后续事件时效检查决定。
func validateMaintenanceTimes(in *maintenance.ApplyMaintenanceReq) error {
	if in.AutoOpen && (in.Action == "open" || in.StartsAt <= 0 || in.EndsAt <= in.StartsAt) {
		return status.Error(codes.InvalidArgument, "自动开放必须指定有效维护时段")
	}
	if in.SyncOpen && (in.Action != "kick" || in.StartsAt != 0 || in.EndsAt != 0 || in.NotifyBefore) {
		return status.Error(codes.InvalidArgument, "仅无维护时段和提醒的踢线可同步开放")
	}
	invalidPeriod := in.StartsAt <= 0 || in.EndsAt <= in.StartsAt || in.EndsAt > 253402300799999
	if in.Action == "apply" && invalidPeriod {
		return status.Error(codes.InvalidArgument, "维护结束时间须晚于开始时间")
	}
	if in.Action == "kick" && (in.StartsAt != 0 || in.EndsAt != 0) && invalidPeriod {
		return status.Error(codes.InvalidArgument, "踢线附带计划无效")
	}
	if in.Action == "open" && (in.StartsAt != 0 || in.EndsAt != 0 || in.NotifyBefore) {
		return status.Error(codes.InvalidArgument, "开放操作不接收维护时段")
	}
	return nil
}

// ApplyMaintenance 同一事务保存当前版本、去重记录及即时开放或踢线事件；失败整体回滚。
func (d *Service) ApplyMaintenance(ctx context.Context, in *maintenance.ApplyMaintenanceReq) (*maintenance.ApplyMaintenanceResp, error) {
	// 先验证agent身份，再检查指令；任何一项失败都不写库。
	if err := d.AuthorizeMaintenance(ctx); err != nil {
		return nil, err
	}
	if err := ValidateMaintenance(in); err != nil {
		return nil, err
	}
	encoded, err := proto.MarshalOptions{Deterministic: true}.Marshal(in) // 摘要保留全部业务字段，重试不能改站点或动作。
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(encoded)      // 计算整条指令的内容校验值。
	hash := hex.EncodeToString(digest[:]) // 转为字符串，保存后用于比较重复指令。
	// 同编号同内容返回首次结果；编号相同但内容不同则报错。
	if result, err := d.savedMaintenance(ctx, in.DeliveryNo, hash); err != nil || result != nil {
		return result, err
	}
	ctx = ctxdata.SkipTenant(ctx) // 服务凭据已验证；所有状态查询仍显式限制目标分站。
	// 复用base已有分站资料，只允许操作当前节点已初始化的分站。
	_, exists, err := d.getOperatorByCode(ctx, in.OperatorCode)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, status.Error(codes.NotFound, "分站不属于当前base")
	}
	tx, err := d.db.Tx(ctx) // 开启本站base数据库事务。
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() // 未提交时回滚计划、去重记录和事件；提交后原驱动不再写入。
	// 在同一事务内处理计划；立即踢人只保存执行事件，Salt由agent后续调用Core修改。
	result, err := d.applyMaintenanceTx(ctx, tx, in)
	if err != nil {
		return nil, err
	}
	resultBytes, err := json.Marshal(result) // 保存首次返回结果，重试时直接复用，不重复执行。
	if err != nil {
		return nil, err
	}
	// 写入maintenance_command去重记录，和本次状态修改一起提交。
	err = tx.MaintenanceCommand.Create().
		SetDeliveryNo(in.DeliveryNo).                       // 同一次投递重试保持不变。
		SetRequestHash(hash).                               // 指令内容校验值，防止同编号换内容。
		SetOperatorCode(in.OperatorCode).                   // 本次维护的目标分站编码。
		SetResult(resultBytes).                             // 首次处理结果，供重复请求直接返回。
		SetCreatedAt(time.UnixMilli(result.SavedAt).UTC()). // 首次保存结果使用的UTC时间。
		Exec(ctx)
	if err != nil {
		_ = tx.Rollback() // 唯一编号冲突必须回滚后重新查询原结果，不把内容冲突当成功。
		if ent.IsConstraintError(err) {
			return d.savedMaintenance(ctx, in.DeliveryNo, hash)
		}
		return nil, err
	}
	// 只有事务提交成功，agent才能返回“分站已保存”回执。
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return result, nil
}

// savedMaintenance 只读返回首次提交结果，旧指令重试不会重新踢线。
func (d *Service) savedMaintenance(ctx context.Context, no, hash string) (*maintenance.ApplyMaintenanceResp, error) {
	// 按投递编号查询首次处理记录，不重新执行维护动作。
	row, err := d.db.MaintenanceCommand.Query().
		Where(maintenancecommand.DeliveryNoEQ(no)).
		Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if row.RequestHash != hash { // 同编号只能代表同一份指令内容。
		return nil, status.Error(codes.AlreadyExists, "投递编号内容冲突")
	}
	result := &maintenance.ApplyMaintenanceResp{}
	if err = json.Unmarshal(row.Result, result); err != nil { // 还原第一次保存的回执，保持原保存时间。
		return nil, err
	}
	return result, nil
}

// applyMaintenanceTx 先按分站条件更新版本取得行锁，再处理最新操作，不跨服务持有事务。
func (d *Service) applyMaintenanceTx(ctx context.Context, tx *ent.Tx, in *maintenance.ApplyMaintenanceReq) (*maintenance.ApplyMaintenanceResp, error) {
	now := time.Now().UTC().Truncate(time.Millisecond) // 保存和即时事件共用UTC毫秒。
	// 首次收到该分站指令时建立初始记录，已有计划不覆盖。
	err := tx.OperatorMaintenance.Create().
		SetOperatorCode(in.OperatorCode). // 本次维护的目标分站编码。
		SetRevision(0).                   // 初始占位版本，随后在同一事务保存真实版本。
		SetAction("open").                // 新记录初始为开放，已有计划保持不变。
		SetSenderID(in.SenderId).         // 新行须满足操作人正整数校验，后续版本更新仍在同一事务。
		OnConflictColumns(operatormaintenance.FieldOperatorCode).
		Ignore(). // 已有记录保持原值并返回主键，避免DO NOTHING无返回行导致后续操作失败。
		Exec(ctx)
	if err != nil {
		return nil, err
	}
	// 上面的冲突更新已锁住同站记录，保留更新前的版本以便同一计划继续处理未确认事件。
	row, err := tx.OperatorMaintenance.Query().
		Where(operatormaintenance.OperatorCodeEQ(in.OperatorCode)).
		Only(ctx)
	if err != nil {
		return nil, err
	}
	// 条件更新只允许更大版本覆盖当前版本。
	count, err := tx.OperatorMaintenance.Update().
		Where(operatormaintenance.OperatorCodeEQ(in.OperatorCode), operatormaintenance.RevisionLT(in.Revision)).
		SetRevision(in.Revision). // 保存该分站的维护版本。
		SetSenderID(in.SenderId). // 发起操作的总站管理员ID。
		SetUpdatedAt(now).        // 当前版本的保存时间。
		Save(ctx)
	if err != nil {
		return nil, err
	}
	result := &maintenance.ApplyMaintenanceResp{
		SavedAt: now.UnixMilli(), // 本次指令处理时间，重试从记录返回原值。
		Ignored: count == 0,      // 旧版或同版指令不再覆盖当前计划。
	}
	if count == 0 {
		return result, nil
	} // 新版本已存在，旧任务不能恢复已取消计划。
	// 同一计划切换时沿用事件ID和分页进度，任一步失败随本次版本更新回滚。
	if err = continueMaintenanceEvents(ctx, tx, row, in, now); err != nil {
		return nil, err
	}
	row.Revision = in.Revision // 新建事件关联本次已锁定的版本。
	if err = saveMaintenanceMessages(ctx, tx, row, in); err != nil {
		return nil, err
	}
	switch in.Action {
	case "apply":
		err = applyMaintenancePlan(ctx, tx, row, in, now) // 同一开始时间的有效计划保留已执行进度。
	case "open":
		err = openMaintenance(ctx, tx, row, now) // 同一事务恢复开放并保存结束事件。
	case "kick":
		err = d.kickMaintenance(ctx, tx, row, in, now) // 保存踢线事件，沿用当前计划事务。
	}
	return result, err
}

// continueMaintenanceEvents 只接续同站、同一计划的未确认事件，不重发已确认提醒或继承独立踢线。
func continueMaintenanceEvents(ctx context.Context, tx *ent.Tx, row *ent.OperatorMaintenance, in *maintenance.ApplyMaintenanceReq, now time.Time) error {
	if !maintenanceHasPlan(row) || in.StartsAt <= 0 || row.StartsAt.UnixMilli() != in.StartsAt {
		return nil
	}
	if in.AutoOpen && in.EndsAt <= now.UnixMilli() {
		return nil
	}
	kinds := []string{"maintenance_started"}
	if in.NotifyBefore && now.Before(row.StartsAt) {
		kinds = append(kinds, "maintenance_warning") // 仅接续仍在提醒窗口内的事件。
	}
	return tx.MaintenanceEvent.Update().
		Where(maintenanceevent.OperatorCodeEQ(row.OperatorCode), maintenanceevent.RevisionEQ(row.Revision),
								maintenanceevent.AcknowledgedEQ(false), maintenanceevent.KindIn(kinds...)).
		SetRevision(in.Revision).                   // 新版本轮询继续使用原事件和踢线游标。
		SetEndsAt(time.UnixMilli(in.EndsAt).UTC()). // 随计划同步新的UTC截止时间。
		Exec(ctx)
}

// applyMaintenancePlan 切换结束方式或延长结束时间时，保留同一计划已完成的踢线和提醒。
func applyMaintenancePlan(ctx context.Context, tx *ent.Tx, row *ent.OperatorMaintenance, in *maintenance.ApplyMaintenanceReq, now time.Time) error {
	start := time.UnixMilli(in.StartsAt).UTC() // 总站确定的实际开始时间，精度为毫秒。
	end := time.UnixMilli(in.EndsAt).UTC()     // 手动模式仅作预计时间。
	// 离线后才收到已到期的自动计划，直接结束，不补踢登录用户。
	if in.AutoOpen && !now.Before(end) {
		row.StartsAt = start
		return openMaintenance(ctx, tx, row, end)
	}
	same := maintenanceHasPlan(row) && row.StartsAt.Equal(start)
	// 已自动到期的旧计划不能把开关带进新的未来预约。
	active := row.IsActive && !maintenanceExpired(row, now)
	return tx.OperatorMaintenance.UpdateOne(row).
		SetAction("apply").                // 维护计划已下发。
		SetStartsAt(start).                // 计划开始。
		SetEndsAt(end).                    // 计划结束。
		SetAutoOpen(in.AutoOpen).          // 到期自动或手动开放。
		SetNotifyBefore(in.NotifyBefore).  // 是否提前提醒。
		SetIsActive(active).               // 仅保留仍有效的维护开关。
		SetStarted(same && row.Started).   // 已完成踢线的同一计划不重复执行。
		SetNotified(same && row.Notified). // 已登记的提醒不重复生成。
		SetEnded(false).                   // 本版计划仍有效。
		Exec(ctx)
}

// openMaintenance 结束旧计划，开放状态和结束事件由外层事务一起提交或回滚。
func openMaintenance(ctx context.Context, tx *ent.Tx, row *ent.OperatorMaintenance, now time.Time) error {
	if err := tx.OperatorMaintenance.UpdateOne(row).
		SetAction("open").  // 取消预约、手动恢复或自动到期。
		SetIsActive(false). // 关闭原维护开关。
		SetAutoOpen(false). // 已结束，不再触发自动开放。
		SetEndsAt(now).     // 手动取操作时间，自动取计划结束时间。
		SetStarted(false).  // 清除旧计划踢线进度标记。
		SetNotified(false). // 清除旧计划提醒标记。
		SetEnded(true).     // 停止推进旧计划。
		Exec(ctx); err != nil {
		return err
	}
	row.EndsAt = now // 与本次结束事件及后续踢线事件保持一致。
	return maintenanceEvent(ctx, tx, row, "maintenance_ended", now)
}

// kickMaintenance 携带最新计划快照，乱序收到踢线也不丢维护设置；超时旧踢线不重新中断用户。
func (d *Service) kickMaintenance(ctx context.Context, tx *ent.Tx, row *ent.OperatorMaintenance, in *maintenance.ApplyMaintenanceReq, now time.Time) error {
	if in.AutoOpen && now.UnixMilli() >= in.EndsAt {
		// 已过期的附带计划只同步开放，独立踢线仍按自身五分钟时效处理。
		if maintenanceHasPlan(row) {
			if err := openMaintenance(ctx, tx, row, time.UnixMilli(in.EndsAt).UTC()); err != nil {
				return err
			}
		}
	} else if in.SyncOpen && maintenanceHasPlan(row) {
		// 仅在分站仍有旧计划时补结束事件，已开放时不重复提醒。
		if err := openMaintenance(ctx, tx, row, now); err != nil {
			return err
		}
	} else if err := syncKickPlan(ctx, tx, row, in, now); err != nil {
		return err
	}
	// 首次签发超过5分钟只校准状态，避免恢复网络后补踢用户。
	if now.UnixMilli()-in.CreatedAt > 300000 {
		return nil
	}
	return maintenanceEvent(ctx, tx, row, "force_logout", now) // 仅保存踢线任务，agent调用Core后再发送提醒。
}

// syncKickPlan 同步随指令下发的时段，兼容旧版未明确开放的踢线。
func syncKickPlan(ctx context.Context, tx *ent.Tx, row *ent.OperatorMaintenance, in *maintenance.ApplyMaintenanceReq, now time.Time) error {
	update := tx.OperatorMaintenance.UpdateOne(row) // 先准备更新器，执行Exec时才真正写库。
	if in.EndsAt > in.StartsAt && in.StartsAt > 0 {
		// 乱序收到踢线时也按相同规则保存计划，过期的旧计划不再影响未来预约。
		if err := applyMaintenancePlan(ctx, tx, row, in, now); err != nil {
			return err
		}
		row.StartsAt = time.UnixMilli(in.StartsAt).UTC() // 踢线事件使用随指令下发的开始时间。
		row.EndsAt = time.UnixMilli(in.EndsAt).UTC()     // 同步计划结束时间。
		return nil
	}
	if maintenanceHasPlan(row) {
		// 旧指令未明确同步开放，不能取消正在执行或预约的维护。
		update.SetUpdatedAt(now)
	} else {
		update.
			SetAction("open"). // 原来没有维护计划，单独踢线不额外开启维护。
			SetStarted(false). // 不冒充预约维护已经开始。
			SetEnded(true)     // 当前没有需要继续推进的维护。
	}
	return update.Exec(ctx)
}

// MaintenanceStatus 返回公开维护时间，不查询管理员或执行维护，不要求先登录。
func (d *Service) MaintenanceStatus(ctx context.Context, operator string) (*maintenance.MaintenanceStatusResp, error) {
	if !maintenanceCode.MatchString(operator) {
		return nil, status.Error(codes.InvalidArgument, "分站编码无效")
	}
	// 只读取目标分站状态，没有计划就返回默认的未维护状态。
	row, err := d.db.OperatorMaintenance.Query().
		Where(operatormaintenance.OperatorCodeEQ(operator)).
		Only(ctx)
	if ent.IsNotFound(err) {
		return &maintenance.MaintenanceStatusResp{Messages: make([]*maintenance.MaintenanceText, 0)}, nil
	}
	if err != nil {
		return nil, err
	}
	messages, err := readMaintenanceMessages(row.Messages)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC() // 只在响应计算当前状态，查询不写库或补执行。
	hasPlan := maintenanceHasPlan(row) && !maintenanceExpired(row, now)
	return &maintenance.MaintenanceStatusResp{
		AutoOpen:        hasPlan && row.AutoOpen,     // 只返回有效计划的自动开放开关。
		HasPlan:         hasPlan,                     // 不等待轮询落库，到期即展示开放。
		NotifyBefore:    hasPlan && row.NotifyBefore, // 仅有效计划返回提前提醒开关，开放后不沿用旧值。
		Messages:        messages,                    // 当前语言文案，是否展示由HasPlan和Maintaining决定。
		Maintaining:     maintenanceActive(row, now), // 与Core使用同一到期边界。
		StartsAt:        row.StartsAt.UnixMilli(),    // 计划开始Unix毫秒。
		EndsAt:          row.EndsAt.UnixMilli(),      // 预计结束Unix毫秒；开放后为实际结束时间。
		Revision:        row.Revision,                // 当前维护版本，供前端识别旧消息。
		LogoutCompleted: row.Started,                 // 本版开始踢线是否已提交，不代表浏览器已退出。
	}, nil
}

// maintenanceExpired 仅自动模式在结束毫秒及之后开放，手动计划不受结束时间影响。
func maintenanceExpired(row *ent.OperatorMaintenance, now time.Time) bool {
	return row.AutoOpen && !now.Before(row.EndsAt)
}

// maintenanceActive 与Core登录拦截一致，自动开放不依赖agent在线。
func maintenanceActive(row *ent.OperatorMaintenance, now time.Time) bool {
	if maintenanceExpired(row, now) {
		return false
	}
	return row.IsActive || row.Action == "apply" && !row.Ended && !now.Before(row.StartsAt)
}

// saveMaintenanceMessages 文案与接收指令同事务保存，更新内存记录供后续事件生成快照。
func saveMaintenanceMessages(ctx context.Context, tx *ent.Tx, row *ent.OperatorMaintenance, in *maintenance.ApplyMaintenanceReq) error {
	if in.Action != "apply" && len(in.Messages) == 0 {
		return nil // 开放或未附文案的踢线保留原计划文字。
	}
	data, err := json.Marshal(in.Messages)
	if err != nil {
		return err
	}
	if err = tx.OperatorMaintenance.UpdateOne(row).
		SetMessages(data). // 完整保存本次语言文案，不覆盖历史事件。
		Exec(ctx); err != nil {
		return err
	}
	row.Messages = data // 后面的结束或踢线事件使用已保存文字。
	return nil
}

// maintenanceHasPlan 判断持久化计划是否尚未结束；实时展示还须检查自动到期时间。
func maintenanceHasPlan(row *ent.OperatorMaintenance) bool {
	return row.IsActive || row.Action == "apply" && !row.Ended
}

var maintenanceLanguagePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,63}$`)

// validateMaintenanceMessages 校验服务指令的公开文案，不把语言切换当成新计划。
func validateMaintenanceMessages(messages []*maintenance.MaintenanceText) error {
	if len(messages) > 20 {
		return status.Error(codes.InvalidArgument, "维护文案最多20种语言")
	}
	seen := make(map[string]bool, len(messages))
	for _, item := range messages {
		if item == nil || !maintenanceLanguagePattern.MatchString(item.GetLanguageCode()) ||
			!utf8.ValidString(item.GetText()) || strings.TrimSpace(item.GetText()) == "" ||
			utf8.RuneCountInString(item.GetText()) > 20000 {
			return status.Error(codes.InvalidArgument, "维护语言或正文无效，正文须为1～20000字")
		}
		key := strings.ToLower(item.LanguageCode)
		if seen[key] {
			return status.Error(codes.InvalidArgument, "维护语言不能重复")
		}
		seen[key] = true
	}
	return nil
}
