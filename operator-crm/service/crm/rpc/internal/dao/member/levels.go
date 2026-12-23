package member

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-crm/ent"
	"oa.98ent.com/p9/operator-crm/ent/member"
	"oa.98ent.com/p9/operator-crm/ent/memberautolevel"
	"oa.98ent.com/p9/operator-crm/ent/memberfixedlevel"
	"oa.98ent.com/p9/operator-crm/ent/memberfixedlevelassignment"
)

const maxFixedLevels = 100

// withMemberUpdateTx 校验操作员和会员，并在事务内执行会员更新。
// 代理身份调用时自动校验会员必须属于该代理（直属下级名下会员）。
func (s *Service) withMemberUpdateTx(ctx context.Context, id int64, update func(*ent.Tx, *ent.Member) error) error {
	_, ok := ctxdata.OperatorOrAgentClaimsFromCtx(ctx)
	if !ok {
		return xerr.Unauthorized("common.unauthorized")
	}
	if id <= 0 {
		return xerr.BadRequest("common.invalidParam")
	}
	tx, err := s.db.Tx(ctx)
	if err != nil {
		return err
	}
	// 会员存在性检查与更新回调共用事务，回调成功后才提交。
	defer tx.Rollback()
	record, err := tx.Member.Query().Where(member.IDEQ(id)).Only(ctx)
	if ent.IsNotFound(err) {
		return xerr.BadRequest("common.invalidParam")
	}
	if err != nil {
		return err
	}
	// 范围校验：代理身份调用时，会员必须属于该代理
	if scopeID := agentScopeFromCtx(ctx); scopeID > 0 && record.AgentID != scopeID {
		return xerr.BadRequest("common.invalidParam")
	}
	if err = update(tx, record); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Service) UpdateAutoLevel(ctx context.Context, id, levelID int64) error {
	_, err := s.UpdateAutoLevelWithAudit(ctx, id, levelID)
	return err
}

func (s *Service) UpdateAutoLevelWithAudit(ctx context.Context, id, levelID int64) (AuditSnapshots, error) {
	if levelID <= 0 {
		return AuditSnapshots{}, xerr.BadRequest("common.invalidParam")
	}
	var snapshots AuditSnapshots
	err := s.withMemberUpdateTx(ctx, id, func(tx *ent.Tx, record *ent.Member) error {
		snapshots.TargetID = record.Code
		// 确认目标自动层级存在后再更新会员的层级关联。
		_, err := tx.MemberAutoLevel.Query().Where(memberautolevel.IDEQ(levelID)).Only(ctx)
		if ent.IsNotFound(err) {
			return xerr.BadRequest("common.invalidParam")
		}
		if err != nil {
			return err
		}
		before, err := tx.Member.Query().Where(member.IDEQ(id), lockAuditSnapshot).Only(ctx)
		if err != nil {
			return err
		}
		after, err := tx.Member.UpdateOneID(id).SetAutoLevelID(levelID).Save(ctx)
		if err != nil {
			return err
		}
		snapshots = auditFieldChange("autoLevelId", before.AutoLevelID, after.AutoLevelID)
		levels, err := tx.MemberAutoLevel.Query().Where(memberautolevel.IDIn(before.AutoLevelID, after.AutoLevelID)).All(ctx)
		if err != nil {
			return err
		}
		names := make(map[int64]string, len(levels))
		for _, level := range levels {
			names[level.ID] = level.Name
		}
		snapshots.Before["_display"] = map[string]string{"autoLevelId": levelDisplayName(before.AutoLevelID, names)}
		snapshots.After["_display"] = map[string]string{"autoLevelId": levelDisplayName(after.AutoLevelID, names)}
		snapshots.TargetID = record.Code
		return nil
	})
	if err != nil {
		return AuditSnapshots{TargetID: snapshots.TargetID}, err
	}
	return snapshots, nil
}

func (s *Service) UpdateFixedLevels(ctx context.Context, id int64, ids []int64) error {
	_, err := s.UpdateFixedLevelsWithAudit(ctx, id, ids)
	return err
}

func (s *Service) UpdateFixedLevelsWithAudit(ctx context.Context, id int64, ids []int64) (AuditSnapshots, error) {
	if len(ids) > maxFixedLevels {
		return AuditSnapshots{}, xerr.BadRequest("common.invalidParam")
	}
	// 先校验并去重，后续按唯一层级 ID 校验目标记录是否齐全。
	unique := make([]int64, 0, len(ids))
	seen := make(map[int64]bool, len(ids))
	for _, levelID := range ids {
		if levelID <= 0 {
			return AuditSnapshots{}, xerr.BadRequest("common.invalidParam")
		}
		if !seen[levelID] {
			seen[levelID] = true
			unique = append(unique, levelID)
		}
	}
	var snapshots AuditSnapshots
	err := s.withMemberUpdateTx(ctx, id, func(tx *ent.Tx, record *ent.Member) error {
		snapshots.TargetID = record.Code
		if len(unique) > 0 {
			count, err := tx.MemberFixedLevel.Query().Where(memberfixedlevel.IDIn(unique...)).Count(ctx)
			if err != nil {
				return err
			}
			if count != len(unique) {
				return xerr.BadRequest("common.invalidParam")
			}
		}
		// Lock the member row even when there are no existing assignments.
		if _, err := tx.Member.Query().Where(member.IDEQ(id), lockAuditSnapshot).Only(ctx); err != nil {
			return err
		}
		before, err := fixedLevelIDs(ctx, tx, id)
		if err != nil {
			return err
		}
		// 在同一事务中替换全部固定层级分配，空列表表示清空。
		if _, err := tx.MemberFixedLevelAssignment.Delete().Where(memberfixedlevelassignment.MemberIDEQ(id)).Exec(ctx); err != nil {
			return err
		}
		if len(unique) != 0 {
			builders := make([]*ent.MemberFixedLevelAssignmentCreate, 0, len(unique))
			for _, levelID := range unique {
				builders = append(builders, tx.MemberFixedLevelAssignment.Create().SetMemberID(id).SetFixedLevelID(levelID))
			}
			if err := tx.MemberFixedLevelAssignment.CreateBulk(builders...).Exec(ctx); err != nil {
				return err
			}
		}
		after, err := fixedLevelIDs(ctx, tx, id)
		if err != nil {
			return err
		}
		snapshots = auditFieldChange("fixedLevelIds", before, after)
		levels, err := tx.MemberFixedLevel.Query().Where(memberfixedlevel.IDIn(append(slices.Clone(before), after...)...)).All(ctx)
		if err != nil {
			return err
		}
		names := make(map[int64]string, len(levels))
		for _, level := range levels {
			names[level.ID] = level.Name
		}
		snapshots.Before["_display"] = map[string]string{"fixedLevelIds": fixedLevelDisplayNames(before, names)}
		snapshots.After["_display"] = map[string]string{"fixedLevelIds": fixedLevelDisplayNames(after, names)}
		snapshots.TargetID = record.Code
		return nil
	})
	if err != nil {
		return AuditSnapshots{TargetID: snapshots.TargetID}, err
	}
	return snapshots, nil
}

func levelDisplayName(id int64, names map[int64]string) string {
	if id == 0 {
		return "未设置"
	}
	if name := names[id]; name != "" {
		return name
	}
	return fmt.Sprintf("层级 ID %d", id)
}

func fixedLevelDisplayNames(ids []int64, names map[int64]string) string {
	if len(ids) == 0 {
		return "无"
	}
	labels := make([]string, 0, len(ids))
	for _, id := range ids {
		labels = append(labels, levelDisplayName(id, names))
	}
	return strings.Join(labels, "、")
}

func fixedLevelIDs(ctx context.Context, tx *ent.Tx, memberID int64) ([]int64, error) {
	assignments, err := tx.MemberFixedLevelAssignment.Query().Where(memberfixedlevelassignment.MemberIDEQ(memberID)).All(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(assignments))
	for _, assignment := range assignments {
		ids = append(ids, assignment.FixedLevelID)
	}
	slices.Sort(ids)
	return ids, nil
}
