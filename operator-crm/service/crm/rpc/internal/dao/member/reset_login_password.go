package member

import (
	"context"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/utils"
	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-crm/ent"
	"oa.98ent.com/p9/operator-crm/ent/memberauth"
	"oa.98ent.com/p9/operator-crm/service/crm/rpc/internal/dao"
)

// ResetLoginPasswordWithAudit 校验会员的分站归属，写入新密码哈希，并在事务提交后返回明文新密码。
func (s *Service) ResetLoginPasswordWithAudit(ctx context.Context, id int64) (string, AuditSnapshots, error) {
	operatorCode := ctxdata.OperatorCodeFromCtx(ctx)
	var password string
	var snapshots AuditSnapshots
	err := s.withMemberUpdateTx(ctx, id, func(tx *ent.Tx, record *ent.Member) error {
		if record.OperatorCode != operatorCode {
			return xerr.BadRequest("common.invalidParam")
		}
		snapshots.TargetID = record.Code
		auth, err := tx.MemberAuth.Query().Where(
			memberauth.MemberIDEQ(record.ID),
			memberauth.OperatorCodeEQ(operatorCode),
			lockAuditSnapshot,
		).Only(ctx)
		if ent.IsNotFound(err) {
			return xerr.BadRequest("common.invalidParam")
		}
		if err != nil {
			return err
		}

		password, err = utils.GenRandomPassword(16)
		if err != nil {
			return err
		}
		hash, err := dao.HashPassword(password)
		if err != nil {
			return err
		}
		if err := tx.MemberAuth.UpdateOneID(auth.ID).SetLoginPasswordHash(hash).Exec(ctx); err != nil {
			return err
		}
		configured := auth.LoginPasswordHash != nil && *auth.LoginPasswordHash != ""
		snapshots = auditFieldChange("credentialConfigured", configured, true)
		snapshots.TargetID = record.Code
		return nil
	})
	if err != nil {
		return "", AuditSnapshots{TargetID: snapshots.TargetID}, err
	}
	return password, snapshots, nil
}
