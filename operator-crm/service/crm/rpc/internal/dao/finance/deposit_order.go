package finance

import (
	"context"
	"strconv"
	"time"

	"entgo.io/ent/dialect/sql"
	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/utils/orderno"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-crm/ent"
	"oa.98ent.com/p9/operator-crm/ent/agentuser"
	entmember "oa.98ent.com/p9/operator-crm/ent/member"
	"oa.98ent.com/p9/operator-crm/ent/memberauth"
	"oa.98ent.com/p9/operator-crm/ent/memberautolevel"
	"oa.98ent.com/p9/operator-crm/ent/memberdepositorder"
	"oa.98ent.com/p9/operator-crm/ent/memberdepositorderaudit"
	"oa.98ent.com/p9/operator-crm/ent/predicate"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/constants"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/i18n"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/pb/crmrpc/memberdepositorderpb"
)

// depositOrderNoGen 存款订单号生成器，nodeID 自动从本机内网 IP 推导。
// 订单号前缀 DEP（Deposit）。
var depositOrderNoGen = orderno.NewSnowflake(0)

const depositOrderNoPrefix = "DEP"

// AddAgentDepositOrder 创建存款订单。
// deposit_currency/site_currency 由调用方从分站配置读取后通过 in.DepositCurrency 传入；
// 空串时降级使用 constants.DepositCurrency（向后兼容）。
// deposit_type 由调用方传入（ 1 加密货币 / 2 人工入账）。
func (s *Service) AddMemberDepositOrder(ctx context.Context, in *memberdepositorderpb.AddMemberDepositOrderReq) (*memberdepositorderpb.AddMemberDepositOrderResp, error) {
	ctx, _, err := requireOperator(ctx)
	if err != nil {
		return nil, err
	}
	if in == nil {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}
	if in.MemberId <= 0 || in.DepositAmount <= 0 {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}

	// 从会员归属推断代理 ID
	m, merr := s.DB.Member.Query().
		Where(entmember.IDEQ(in.MemberId)).
		Select(entmember.FieldID, entmember.FieldAgentID).
		Only(ctx)
	if merr != nil {
		if ent.IsNotFound(merr) {
			return nil, xerr.BadRequest(i18n.InvalidParam)
		}
		return nil, mapEntErr(merr)
	}
	agentID := m.AgentID
	if agentID <= 0 {
		return nil, xerr.BadRequest(i18n.AgentNotFound)
	}

	// 读取代理基础信息填充订单归属字段
	agentRow, aerr := s.fetchAgentByID(ctx, agentID,
		agentuser.FieldID,
		agentuser.FieldAgentType,
		agentuser.FieldAgentLineCode,
		agentuser.FieldParentID,
	)
	if aerr != nil {
		if ent.IsNotFound(aerr) {
			return nil, xerr.BadRequest(i18n.AgentNotFound)
		}
		return nil, aerr
	}

	// 计算奖励金额：deposit_amount × bonus_rate / BonusRateDivisor
	// bonus_rate 以百分比×100 存储（如 10.5% 存为 105000），BonusRateDivisor=10000
	bonusAmount := in.DepositAmount * in.BonusRate / constants.BonusRateDivisor

	// 到账金额 = 存款金额 + 奖金金额；实际到账金额 = 到账金额 - 手续费（创建时手续费为 0）
	receivedAmount := in.DepositAmount + bonusAmount
	actualReceivedAmount := receivedAmount // fee_amount 默认 0，创建时与 received_amount 相等

	// 计算审核阶段数：存款金额超过二审阈值则需二审，否则一审。
	// 阈值 = 财务配置显示金额 × 货币倍率；TODO: 有财务配置功能后从配置表读取显示金额替换常量。
	threshold := secondAuditThreshold(constants.FinanceSecondAuditConfigAmount, in.CurrencyFactor)
	auditStages := constants.AuditStage1
	if in.DepositAmount >= threshold {
		auditStages = constants.AuditStage2
	}
	// 创建时初始状态固定为待一审（11）
	initialStatus := constants.DepositOrderStatusPending1st

	// 从 ctx 中读取操作人身份，填写创建人信息
	creatorID, creatorType := claimsOperatorIDs(ctx)

	depositCurrency := in.DepositCurrency
	if depositCurrency == "" {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}
	c := s.DB.MemberDepositOrder.Create().
		SetMemberID(in.MemberId).
		SetDepositType(int8(in.DepositType)).
		SetDepositAmount(in.DepositAmount).
		SetDepositCurrency(depositCurrency).
		SetSiteCurrency(depositCurrency).
		SetRolloverMultiplier(in.RolloverMultiplier).
		SetBonusRate(in.BonusRate).
		SetBonusAmount(bonusAmount).
		SetReceivedAmount(receivedAmount).
		SetActualReceivedAmount(actualReceivedAmount).
		SetAgentID(agentID).
		SetAgentType(int8(agentRow.AgentType)).
		SetAgentLineCode(agentRow.AgentLineCode).
		SetAuditStages(auditStages).
		SetStatus(initialStatus).
		SetCreatorType(creatorType).
		SetCreatorID(creatorID)

	// 写入创建时客户端 IP
	if claims := ctxdata.ClaimsFromCtx(ctx); claims != nil && claims.ClientIP != "" {
		c.SetCreateIP(claims.ClientIP)
	}

	// 订单号内部生成
	c.SetOrderNo(depositOrderNoGen.GenerateWithPrefix(depositOrderNoPrefix))

	row, err := c.Save(ctx)
	if err != nil {
		return nil, mapEntErr(err)
	}
	return &memberdepositorderpb.AddMemberDepositOrderResp{Id: row.ID, OrderNo: row.OrderNo}, nil
}

// GetMemberDepositSummary 统计指定会员的有效充值金额及笔数。
//
// 有效状态：4（审核通过）或 6（支付成功）。
// timeStart / timeEnd 为 unix 秒，均为 0 时不限时间范围；
// 传入时间范围时，满足以下任一条件即计入：
//   - created_at 在 [timeStart, timeEnd]
//   - paid_at 在 [timeStart, timeEnd]（status=6 订单的支付确认时间）
//   - final_audited_at 在 [timeStart, timeEnd]（status=4 订单的审核时间）
func (s *Service) GetMemberDepositSummary(ctx context.Context, memberID, timeStart, timeEnd int64) (totalAmount int64, count int64, err error) {
	if memberID <= 0 {
		return 0, 0, xerr.BadRequest(i18n.InvalidParam)
	}

	preds := []predicate.MemberDepositOrder{
		memberdepositorder.MemberIDEQ(memberID),
		memberdepositorder.StatusIn(
			constants.DepositOrderStatusApproved,   // 4
			constants.DepositOrderStatusPaySuccess, // 6
		),
	}

	if timeStart > 0 || timeEnd > 0 {
		var orPreds []predicate.MemberDepositOrder

		// created_at 时间窗口
		//var createdPreds []predicate.MemberDepositOrder
		//if timeStart > 0 {
		//	createdPreds = append(createdPreds, memberdepositorder.CreatedAtGTE(time.Unix(timeStart, 0)))
		//}
		//if timeEnd > 0 {
		//	createdPreds = append(createdPreds, memberdepositorder.CreatedAtLTE(time.Unix(timeEnd, 0)))
		//}
		//orPreds = append(orPreds, memberdepositorder.And(createdPreds...))

		// paid_at 时间窗口（status=6 订单的支付确认时间）
		var paidPreds []predicate.MemberDepositOrder
		if timeStart > 0 {
			paidPreds = append(paidPreds, memberdepositorder.PaidAtGTE(time.Unix(timeStart, 0)))
		}
		if timeEnd > 0 {
			// timeEnd 为秒级时间戳，+1s 转为开区间上界，覆盖该秒内的亚秒级时间戳，避免漏计
			paidPreds = append(paidPreds, memberdepositorder.PaidAtLT(time.Unix(timeEnd, 0).Add(time.Second)))
		}
		orPreds = append(orPreds, memberdepositorder.And(paidPreds...))

		// final_audited_at 时间窗口（status=4 订单的审核完成时间）
		var auditedPreds []predicate.MemberDepositOrder
		if timeStart > 0 {
			auditedPreds = append(auditedPreds, memberdepositorder.FinalAuditedAtGTE(time.Unix(timeStart, 0)))
		}
		if timeEnd > 0 {
			// timeEnd 为秒级时间戳，+1s 转为开区间上界，覆盖该秒内的亚秒级时间戳，避免漏计
			auditedPreds = append(auditedPreds, memberdepositorder.FinalAuditedAtLT(time.Unix(timeEnd, 0).Add(time.Second)))
		}
		orPreds = append(orPreds, memberdepositorder.And(auditedPreds...))

		preds = append(preds, memberdepositorder.Or(orPreds...))
	}

	type statRow struct {
		Sum   int64 `json:"sum"`
		Count int64 `json:"count"`
	}
	var stat []statRow
	err = s.DB.MemberDepositOrder.Query().
		Where(preds...).
		Aggregate(
			ent.Sum(memberdepositorder.FieldDepositAmount),
			ent.Count(),
		).
		Scan(ctx, &stat)
	if err != nil {
		return 0, 0, mapEntErr(err)
	}
	if len(stat) == 0 {
		return 0, 0, nil
	}
	return stat[0].Sum, stat[0].Count, nil
}

// ListAgentDepositOrders 分页查询存款订单列表，并关联查询会员账号和层级名称。
func (s *Service) ListMemberDepositOrders(ctx context.Context, in *memberdepositorderpb.ListMemberDepositOrdersReq) (*memberdepositorderpb.ListMemberDepositOrdersResp, error) {
	ctx, _, err := requireOperator(ctx)
	if err != nil {
		return nil, err
	}
	if in == nil {
		in = &memberdepositorderpb.ListMemberDepositOrdersReq{}
	}

	page := max(in.Page, 1)
	pageSize := in.PageSize
	if pageSize <= 0 {
		pageSize = defaultPageSize
	}
	if pageSize > maxPageSize {
		pageSize = maxPageSize
	}

	preds := make([]predicate.MemberDepositOrder, 0, 12)

	// 多状态优先，回落单状态；有效值 {1,2,3,4,5,6,7,8,11,12}
	validStatus := func(s int32) bool {
		return (s >= 1 && s <= 8) || s == 11 || s == 12
	}
	if len(in.Statuses) > 0 {
		vals := make([]int8, 0, len(in.Statuses))
		for _, s := range in.Statuses {
			if validStatus(s) {
				vals = append(vals, int8(s))
			}
		}
		if len(vals) > 0 {
			preds = append(preds, memberdepositorder.StatusIn(vals...))
		}
	} else if in.Status > 0 {
		if !validStatus(in.Status) {
			return nil, xerr.BadRequest(i18n.InvalidParam)
		}
		preds = append(preds, memberdepositorder.StatusEQ(int8(in.Status)))
	}
	// member_id 精确匹配 + member_code 模糊匹配：两者命中的 member_id 取并集过滤订单。
	// member_id 和 member_code 是同一个数字的两种形式，由 API 层传入。
	if in.MemberId > 0 || (in.MemberCode != nil && *in.MemberCode != "") {
		idSet := make(map[int64]struct{})
		if in.MemberId > 0 {
			idSet[in.MemberId] = struct{}{}
		}
		if in.MemberCode != nil && *in.MemberCode != "" {
			codeIDs, codeErr := s.DB.Member.Query().
				Where(entmember.CodeContainsFold(*in.MemberCode)).
				IDs(ctx)
			if codeErr != nil {
				return nil, mapEntErr(codeErr)
			}
			for _, id := range codeIDs {
				idSet[id] = struct{}{}
			}
			// 尝试将 member_code 解析为数字用于 member_id 精确匹配
			if numID, parseErr := strconv.ParseInt(*in.MemberCode, 10, 64); parseErr == nil && numID > 0 {
				idSet[numID] = struct{}{}
			}
		}
		if len(idSet) == 0 {
			return &memberdepositorderpb.ListMemberDepositOrdersResp{List: nil, Total: 0}, nil
		}
		merged := make([]int64, 0, len(idSet))
		for id := range idSet {
			merged = append(merged, id)
		}
		preds = append(preds, memberdepositorder.MemberIDIn(merged...))
	}
	if in.DepositType > 0 {
		if in.DepositType < 1 || in.DepositType > 3 {
			return nil, xerr.BadRequest(i18n.InvalidParam)
		}
		preds = append(preds, memberdepositorder.DepositTypeEQ(int8(in.DepositType)))
	}
	if in.TimeStart > 0 {
		if in.TimeType == 2 {
			preds = append(preds, memberdepositorder.FinalAuditedAtGTE(time.Unix(in.TimeStart, 0)))
		} else {
			preds = append(preds, memberdepositorder.CreatedAtGTE(time.Unix(in.TimeStart, 0)))
		}
	}
	if in.TimeEnd > 0 {
		endTime := time.Unix(in.TimeEnd, 0).Add(time.Second)
		if in.TimeType == 2 {
			preds = append(preds, memberdepositorder.FinalAuditedAtLT(endTime))
		} else {
			preds = append(preds, memberdepositorder.CreatedAtLT(endTime))
		}
	}

	// 存款货币
	if in.DepositCurrency != nil && *in.DepositCurrency != "" {
		preds = append(preds, memberdepositorder.DepositCurrencyEQ(*in.DepositCurrency))
	}
	// 订单号（精确）
	if in.OrderNo != nil && *in.OrderNo != "" {
		preds = append(preds, memberdepositorder.OrderNoEQ(*in.OrderNo))
	}
	// 三方订单号（精确）
	if in.ThirdPartyOrderNo != nil && *in.ThirdPartyOrderNo != "" {
		preds = append(preds, memberdepositorder.ThirdPartyOrderNoEQ(*in.ThirdPartyOrderNo))
	}
	// 领取人过滤：指定 reviewer_id 时只查该领取人名下的单（"我的待审核"）
	if in.ReviewerId != nil && *in.ReviewerId > 0 {
		preds = append(preds, memberdepositorder.ReviewerIDEQ(*in.ReviewerId))
	}
	// 领取状态过滤：1=未领取(reviewer_id=0) 2=已领取(reviewer_id>0)
	if in.ClaimStatus != nil && *in.ClaimStatus > 0 {
		switch *in.ClaimStatus {
		case 1:
			preds = append(preds, memberdepositorder.ReviewerIDEQ(0))
		case 2:
			preds = append(preds, memberdepositorder.ReviewerIDGT(0))
		default:
			return nil, xerr.BadRequest(i18n.InvalidParam)
		}
	}
	// 会员账号：先查 member_auth 得到 member_id，再加入过滤
	if in.MemberAccount != nil && *in.MemberAccount != "" {
		authRow, authErr := s.DB.MemberAuth.Query().
			Where(memberauth.UsernameEQ(*in.MemberAccount)).
			Select(memberauth.FieldMemberID).
			First(ctx)
		if authErr != nil {
			if ent.IsNotFound(authErr) {
				// 账号不存在，直接返回空列表
				return &memberdepositorderpb.ListMemberDepositOrdersResp{List: nil, Total: 0}, nil
			}
			return nil, mapEntErr(authErr)
		}
		preds = append(preds, memberdepositorder.MemberIDEQ(authRow.MemberID))
	}
	// agent_id 显式过滤（优先于自动范围）：管理员可指定任意代理；代理身份仍受下方 scope 约束
	if in.AgentId != nil && *in.AgentId > 0 {
		preds = append(preds, memberdepositorder.AgentIDEQ(*in.AgentId))
	}
	// 数据范围限制：代理身份调用时只能查其直属名下会员的订单
	if scopeID := agentScopeFromCtx(ctx); scopeID > 0 {
		preds = append(preds, memberdepositorder.AgentIDEQ(scopeID))
	}

	q := s.DB.MemberDepositOrder.Query()
	if len(preds) > 0 {
		q = q.Where(preds...)
	}
	total, err := q.Clone().Count(ctx)
	if err != nil {
		return nil, mapEntErr(err)
	}
	rows, err := q.
		Order(memberdepositorder.ByID(sql.OrderDesc())).
		Offset(int((page - 1) * pageSize)).
		Limit(int(pageSize)).
		All(ctx)
	if err != nil {
		return nil, mapEntErr(err)
	}

	// 收集去重 member_id，批量查会员账号、编码和层级
	memberAccounts, memberCodes, memberLevelNames := s.batchLoadMemberInfo(ctx, rows)
	// 批量加载状态 4/5 订单的最终审核记录
	auditMap := s.batchLoadAuditInfo(ctx, rows)

	items := make([]*memberdepositorderpb.MemberDepositOrderListItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, toDepositOrderListItem(row, memberAccounts, memberCodes, memberLevelNames, auditMap))
	}
	return &memberdepositorderpb.ListMemberDepositOrdersResp{
		List:  items,
		Total: int64(total),
	}, nil
}

// batchLoadMemberInfo 根据订单行批量加载会员账号、会员编码和自动层级名称。
// 分三步：① member_auth 查账号；② member 查 auto_level_id 和 code；③ member_auto_level 查层级名称。
// 任何一步查询失败只记录缺失，不中断主流程。
func (s *Service) batchLoadMemberInfo(ctx context.Context, rows []*ent.MemberDepositOrder) (accounts map[int64]string, codes map[int64]string, levelNames map[int64]string) {
	accounts = make(map[int64]string)
	codes = make(map[int64]string)
	levelNames = make(map[int64]string)

	seen := make(map[int64]bool, len(rows))
	memberIDs := make([]int64, 0, len(rows))
	for _, row := range rows {
		if row.MemberID > 0 && !seen[row.MemberID] {
			memberIDs = append(memberIDs, row.MemberID)
			seen[row.MemberID] = true
		}
	}
	if len(memberIDs) == 0 {
		return
	}

	// ① 批量查会员登录账号（member_auth）
	authRows, err := s.DB.MemberAuth.Query().
		Where(memberauth.MemberIDIn(memberIDs...)).
		Select(memberauth.FieldMemberID, memberauth.FieldUsername).
		All(ctx)
	if err == nil {
		for _, a := range authRows {
			if a.Username != nil {
				accounts[a.MemberID] = *a.Username
			}
		}
	}

	// ② 批量查会员 auto_level_id 和 code（member）
	memberRows, err := s.DB.Member.Query().
		Where(entmember.IDIn(memberIDs...)).
		Select(entmember.FieldID, entmember.FieldAutoLevelID, entmember.FieldCode).
		All(ctx)
	if err != nil {
		return
	}

	// 收集 member_code 映射
	for _, m := range memberRows {
		if m.Code != "" {
			codes[m.ID] = m.Code
		}
	}

	// 收集去重 auto_level_id，建 levelID → []memberID 反查映射
	levelIDSet := make(map[int64]struct{}, len(memberRows))
	memberToLevel := make(map[int64]int64, len(memberRows))
	for _, m := range memberRows {
		memberToLevel[m.ID] = m.AutoLevelID
		levelIDSet[m.AutoLevelID] = struct{}{}
	}
	levelIDs := make([]int64, 0, len(levelIDSet))
	for lid := range levelIDSet {
		levelIDs = append(levelIDs, lid)
	}

	// ③ 批量查自动层级名称（member_auto_level）
	levelRows, err := s.DB.MemberAutoLevel.Query().
		Where(memberautolevel.IDIn(levelIDs...)).
		Select(memberautolevel.FieldID, memberautolevel.FieldName).
		All(ctx)
	if err != nil {
		return
	}
	nameByLevelID := make(map[int64]string, len(levelRows))
	for _, lv := range levelRows {
		nameByLevelID[lv.ID] = lv.Name
	}

	// 将层级名称映射回 member_id
	for memberID, levelID := range memberToLevel {
		if name, ok := nameByLevelID[levelID]; ok {
			levelNames[memberID] = name
		}
	}
	return
}

// auditSummary 存款订单最终审核记录摘要（仅 status=4/5 时填充）。
type auditSummary struct {
	AuditUID      int64
	AuditUsername string
	AuditAt       time.Time
}

// batchLoadAuditInfo 批量加载 status=4/5 订单的最终审核记录（approve/reject）。
// 对每个 order_id 取 id 最大（即最新）的一条 approve/reject 审核记录。
// 任何查询失败只记录缺失，不中断主流程。
func (s *Service) batchLoadAuditInfo(ctx context.Context, rows []*ent.MemberDepositOrder) map[int64]*auditSummary {
	result := make(map[int64]*auditSummary)

	// 筛选终态订单 ID（status=4 通过，status=5 拒绝）
	seen := make(map[int64]bool, len(rows))
	orderIDs := make([]int64, 0, len(rows))
	for _, row := range rows {
		if (row.Status == constants.DepositOrderStatusApproved || row.Status == constants.DepositOrderStatusRejected) && !seen[row.ID] {
			orderIDs = append(orderIDs, row.ID)
			seen[row.ID] = true
		}
	}
	if len(orderIDs) == 0 {
		return result
	}

	// 查 approve/reject 审核记录，取 order_id IN (...) & action IN (1, 2)
	auditRows, err := s.DB.MemberDepositOrderAudit.Query().
		Where(
			memberdepositorderaudit.OrderIDIn(orderIDs...),
			memberdepositorderaudit.ActionIn(constants.AuditActionApprove, constants.AuditActionReject),
		).
		Select(
			memberdepositorderaudit.FieldID,
			memberdepositorderaudit.FieldOrderID,
			memberdepositorderaudit.FieldAuditUID,
			memberdepositorderaudit.FieldAuditUsername,
			memberdepositorderaudit.FieldAuditAt,
		).
		All(ctx)
	if err != nil {
		return result
	}

	// 按 order_id 分组，取 id 最大的一条（最新审核记录）
	type idAndAudit struct {
		id    int64
		audit *auditSummary
	}
	latest := make(map[int64]idAndAudit, len(auditRows))
	for _, ar := range auditRows {
		if prev, ok := latest[ar.OrderID]; !ok || ar.ID > prev.id {
			latest[ar.OrderID] = idAndAudit{
				id: ar.ID,
				audit: &auditSummary{
					AuditUID:      ar.AuditUID,
					AuditUsername: ar.AuditUsername,
					AuditAt:       ar.AuditAt,
				},
			}
		}
	}
	for orderID, v := range latest {
		result[orderID] = v.audit
	}
	return result
}

func toDepositOrderListItem(row *ent.MemberDepositOrder, accounts map[int64]string, codes map[int64]string, levelNames map[int64]string, auditMap map[int64]*auditSummary) *memberdepositorderpb.MemberDepositOrderListItem {
	if row == nil {
		return nil
	}

	// 实际到账金额直接从 DB 字段读取
	item := &memberdepositorderpb.MemberDepositOrderListItem{
		Id:                   row.ID,
		OrderNo:              row.OrderNo,
		MemberId:             row.MemberID,
		MemberAccount:        accounts[row.MemberID],
		MemberCode:           codes[row.MemberID],
		MemberLevelName:      levelNames[row.MemberID],
		CreateAt:             row.CreatedAt.Unix(),
		DepositCurrency:      row.DepositCurrency,
		DepositAmount:        row.DepositAmount,
		DepositType:          int32(row.DepositType),
		ReceivedAmount:       row.ReceivedAmount,
		FeeAmount:            row.FeeAmount,
		ActualReceivedAmount: row.ActualReceivedAmount,
		Status:               int32(row.Status),
		ReviewerId:           row.ReviewerID,
		ReviewerUtype:        int32(row.ReviewerUtype),
	}
	if row.ClaimedAt != nil {
		item.ClaimedAt = row.ClaimedAt.Unix()
	}
	// 状态 4（通过）或 5（拒绝）时填充最终审核人信息
	if row.Status == constants.DepositOrderStatusApproved || row.Status == constants.DepositOrderStatusRejected {
		if a, ok := auditMap[row.ID]; ok {
			item.AuditorUid = a.AuditUID
			item.AuditorUsername = a.AuditUsername
			item.AuditedAt = a.AuditAt.Unix()
		}
	}
	if row.CreateIP != "" {
		item.CreateIp = row.CreateIP
	}
	if row.ThirdPartyOrderNo != "" {
		v := row.ThirdPartyOrderNo
		item.ThirdPartyOrderNo = &v
	}
	if row.PaymentReceiveInfo != "" {
		v := row.PaymentReceiveInfo
		item.PaymentReceiveInfo = &v
	}
	if row.PaymentSendInfo != "" {
		v := row.PaymentSendInfo
		item.PaymentSendInfo = &v
	}
	// 奖励比例：DB 存 bonus_rate（已乘以 10000），原样返回，前端自行除以 10000 显示
	item.BonusRatio = row.BonusRate
	item.BonusAmount = row.BonusAmount
	return item
}

// ExportDepositOrders 导出存款订单列表（上限 5000 行）。
func (s *Service) ExportDepositOrders(ctx context.Context, in *memberdepositorderpb.ExportDepositOrdersReq) (*memberdepositorderpb.ExportDepositOrdersResp, error) {
	ctx, _, err := requireOperator(ctx)
	if err != nil {
		return nil, err
	}
	if in == nil {
		in = &memberdepositorderpb.ExportDepositOrdersReq{}
	}

	preds := make([]predicate.MemberDepositOrder, 0, 10)

	validStatus := func(s int32) bool {
		return (s >= 1 && s <= 8) || s == 11 || s == 12
	}
	if len(in.Statuses) > 0 {
		vals := make([]int8, 0, len(in.Statuses))
		for _, s := range in.Statuses {
			if validStatus(s) {
				vals = append(vals, int8(s))
			}
		}
		if len(vals) > 0 {
			preds = append(preds, memberdepositorder.StatusIn(vals...))
		}
	} else if in.Status > 0 {
		if !validStatus(in.Status) {
			return nil, xerr.BadRequest(i18n.InvalidParam)
		}
		preds = append(preds, memberdepositorder.StatusEQ(int8(in.Status)))
	}

	// member_id 精确匹配 + member_code 模糊匹配：两者命中的 member_id 取并集过滤订单。
	// member_id 和 member_code 是同一个数字的两种形式，由 API 层传入。
	if in.MemberId > 0 || in.MemberCode != "" {
		idSet := make(map[int64]struct{})
		if in.MemberId > 0 {
			idSet[in.MemberId] = struct{}{}
		}
		if in.MemberCode != "" {
			codeIDs, codeErr := s.DB.Member.Query().
				Where(entmember.CodeContainsFold(in.MemberCode)).
				IDs(ctx)
			if codeErr != nil {
				return nil, mapEntErr(codeErr)
			}
			for _, id := range codeIDs {
				idSet[id] = struct{}{}
			}
			// 尝试将 member_code 解析为数字用于 member_id 精确匹配
			if numID, parseErr := strconv.ParseInt(in.MemberCode, 10, 64); parseErr == nil && numID > 0 {
				idSet[numID] = struct{}{}
			}
		}
		if len(idSet) == 0 {
			return &memberdepositorderpb.ExportDepositOrdersResp{List: nil, Rows: 0}, nil
		}
		merged := make([]int64, 0, len(idSet))
		for id := range idSet {
			merged = append(merged, id)
		}
		preds = append(preds, memberdepositorder.MemberIDIn(merged...))
	}
	if in.DepositType > 0 {
		if in.DepositType < 1 || in.DepositType > 3 {
			return nil, xerr.BadRequest(i18n.InvalidParam)
		}
		preds = append(preds, memberdepositorder.DepositTypeEQ(int8(in.DepositType)))
	}
	if in.TimeStart > 0 {
		if in.TimeType == 2 {
			preds = append(preds, memberdepositorder.FinalAuditedAtGTE(time.Unix(in.TimeStart, 0)))
		} else {
			preds = append(preds, memberdepositorder.CreatedAtGTE(time.Unix(in.TimeStart, 0)))
		}
	}
	if in.TimeEnd > 0 {
		if in.TimeType == 2 {
			preds = append(preds, memberdepositorder.FinalAuditedAtLTE(time.Unix(in.TimeEnd, 0)))
		} else {
			preds = append(preds, memberdepositorder.CreatedAtLTE(time.Unix(in.TimeEnd, 0)))
		}
	}
	if in.OrderNo != "" {
		preds = append(preds, memberdepositorder.OrderNoEQ(in.OrderNo))
	}
	if in.ThirdPartyOrderNo != "" {
		preds = append(preds, memberdepositorder.ThirdPartyOrderNoEQ(in.ThirdPartyOrderNo))
	}
	if in.MemberAccount != "" {
		authRow, authErr := s.DB.MemberAuth.Query().
			Where(memberauth.UsernameEQ(in.MemberAccount)).
			Select(memberauth.FieldMemberID).
			First(ctx)
		if authErr != nil {
			if ent.IsNotFound(authErr) {
				return &memberdepositorderpb.ExportDepositOrdersResp{List: nil, Rows: 0}, nil
			}
			return nil, mapEntErr(authErr)
		}
		preds = append(preds, memberdepositorder.MemberIDEQ(authRow.MemberID))
	}

	q := s.DB.MemberDepositOrder.Query()
	if len(preds) > 0 {
		q = q.Where(preds...)
	}
	rows, err := q.
		Order(memberdepositorder.ByID(sql.OrderDesc())).
		Limit(constants.DepositExportMaxRows + 1).
		All(ctx)
	if err != nil {
		return nil, mapEntErr(err)
	}
	if len(rows) > constants.DepositExportMaxRows {
		return nil, xerr.BadRequest("export exceeds 5000 orders")
	}

	memberAccounts, _, memberLevelNames := s.batchLoadMemberInfo(ctx, rows)
	auditMap := s.batchLoadAuditInfo(ctx, rows)

	items := make([]*memberdepositorderpb.ExportDepositOrderItem, 0, len(rows))
	for _, row := range rows {
		item := &memberdepositorderpb.ExportDepositOrderItem{
			OrderNo:              row.OrderNo,
			MemberAccount:        memberAccounts[row.MemberID],
			MemberLevelName:      memberLevelNames[row.MemberID],
			CreatedAt:            row.CreatedAt.Unix(),
			DepositCurrency:      row.DepositCurrency,
			DepositAmount:        row.DepositAmount,
			DepositType:          int32(row.DepositType),
			ReceivedAmount:       row.ReceivedAmount,
			FeeAmount:            row.FeeAmount,
			ActualReceivedAmount: row.ActualReceivedAmount,
			ThirdPartyOrderNo:    row.ThirdPartyOrderNo,
			CreateIp:             row.CreateIP,
			Status:               int32(row.Status),
		}
		if row.FinalAuditedAt != nil {
			item.FinalAuditedAt = row.FinalAuditedAt.Unix()
		}
		if a, ok := auditMap[row.ID]; ok {
			item.AuditorUsername = a.AuditUsername
			if item.FinalAuditedAt == 0 {
				item.FinalAuditedAt = a.AuditAt.Unix()
			}
		}
		items = append(items, item)
	}
	return &memberdepositorderpb.ExportDepositOrdersResp{
		List: items,
		Rows: int64(len(items)),
	}, nil
}

// CreatePaidDepositOrder 正式入款（直接写入支付成功终态，幂等）。
//
// 幂等策略：先 SELECT(operator_code, third_party_order_no)，已存在且 status=6 直接返回；
// 并发写入唯一索引冲突时捕获 ConstraintError 再 SELECT 兜底。
// order_no 由 logic 层生成后传入；deposit_currency/site_currency/bonus/received 均内部计算。
func (s *Service) CreatePaidDepositOrder(ctx context.Context, in *memberdepositorderpb.CreatePaidDepositOrderReq) (*memberdepositorderpb.CreatePaidDepositOrderResp, error) {
	ctx, _, err := requireOperator(ctx)
	if err != nil {
		return nil, err
	}
	if in == nil {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}

	// SELECT-first：以 third_party_order_no 为幂等 key（operator_code 由 ctx 拦截器自动注入）
	existing, qErr := s.DB.MemberDepositOrder.Query().
		Where(memberdepositorder.ThirdPartyOrderNoEQ(in.ThirdPartyOrderNo)).
		Select(
			memberdepositorder.FieldID,
			memberdepositorder.FieldOrderNo,
			memberdepositorder.FieldStatus,
		).
		Only(ctx)
	if qErr != nil && !ent.IsNotFound(qErr) {
		return nil, mapEntErr(qErr)
	}
	if existing != nil {
		if existing.Status != constants.DepositOrderStatusPaySuccess {
			return nil, xerr.BadRequest(i18n.ErrOrderStatusConflict)
		}
		return &memberdepositorderpb.CreatePaidDepositOrderResp{
			Id:      existing.ID,
			OrderNo: existing.OrderNo,
			Status:  int32(existing.Status),
			Created: false,
		}, nil
	}

	// 金额计算：bonus 固定为 0；received = deposit_amount；actual = deposit_amount - fee_amount
	feeAmount := int64(0)
	if in.FeeAmount != nil {
		feeAmount = *in.FeeAmount
	}
	receivedAmount := in.DepositAmount
	actualReceivedAmount := in.DepositAmount - feeAmount

	// 支付确认时间：未传取服务器当前时间
	paidAt := time.Now()
	if in.PaidAt != nil && *in.PaidAt > 0 {
		paidAt = time.Unix(*in.PaidAt, 0)
	}

	paidDepositCurrency := in.DepositCurrency
	if paidDepositCurrency == "" {
		return nil, xerr.BadRequest(i18n.InvalidParam)
	}
	c := s.DB.MemberDepositOrder.Create().
		SetOrderNo(depositOrderNoGen.GenerateWithPrefix(depositOrderNoPrefix)).
		SetMemberID(in.MemberId).
		SetDepositType(int8(in.DepositType)).
		SetDepositAmount(in.DepositAmount).
		SetDepositCurrency(paidDepositCurrency).
		SetSiteCurrency(paidDepositCurrency).
		SetFeeAmount(feeAmount).
		SetBonusAmount(0).
		SetReceivedAmount(receivedAmount).
		SetActualReceivedAmount(actualReceivedAmount).
		SetThirdPartyOrderNo(in.ThirdPartyOrderNo).
		SetStatus(constants.DepositOrderStatusPaySuccess).
		SetCreatorType(0).
		SetCreatorID(0).
		SetAgentLineCode("-"). // 系统写入，无代理上下文；"-" 满足 NotEmpty 约束
		SetPaidAt(paidAt)

	if in.PaymentReceiveInfo != nil {
		c.SetPaymentReceiveInfo(*in.PaymentReceiveInfo)
	}
	if in.PaymentSendInfo != nil {
		c.SetPaymentSendInfo(*in.PaymentSendInfo)
	}

	row, saveErr := c.Save(ctx)
	if saveErr != nil {
		// 并发写入唯一索引冲突：捕获后 SELECT 兜底返回已有记录
		if ent.IsConstraintError(saveErr) {
			existing, selErr := s.DB.MemberDepositOrder.Query().
				Where(memberdepositorder.ThirdPartyOrderNoEQ(in.ThirdPartyOrderNo)).
				Select(
					memberdepositorder.FieldID,
					memberdepositorder.FieldOrderNo,
					memberdepositorder.FieldStatus,
				).
				Only(ctx)
			if selErr != nil {
				return nil, mapEntErr(selErr)
			}
			if existing.Status != constants.DepositOrderStatusPaySuccess {
				return nil, xerr.BadRequest(i18n.ErrOrderStatusConflict)
			}
			return &memberdepositorderpb.CreatePaidDepositOrderResp{
				Id:      existing.ID,
				OrderNo: existing.OrderNo,
				Status:  int32(existing.Status),
				Created: false,
			}, nil
		}
		return nil, mapEntErr(saveErr)
	}

	return &memberdepositorderpb.CreatePaidDepositOrderResp{
		Id:      row.ID,
		OrderNo: row.OrderNo,
		Status:  int32(row.Status),
		Created: true,
	}, nil
}
