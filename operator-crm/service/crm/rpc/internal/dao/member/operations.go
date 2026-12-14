package member

import (
	"context"
	"unicode/utf8"

	"oa.98ent.com/p9/common/xerr"
	"oa.98ent.com/p9/operator-crm/ent"
	"oa.98ent.com/p9/operator-crm/ent/member"
	"oa.98ent.com/p9/operator-crm/ent/memberauth"
	"oa.98ent.com/p9/operator-crm/ent/memberprofile"
)

// IsValidStatus 判断状态是否为正常、冻结或禁用。
func IsValidStatus(status int64) bool {
	_, ok := MemberStatusLabel(status)
	return ok
}

const maxRemarkRunes = 200

func (s *Service) UpdateStatus(ctx context.Context, id, status int64) error {
	_, err := s.UpdateStatusWithAudit(ctx, id, status)
	return err
}

// UpdateStatusWithAudit returns the status before and after the committed update.
func (s *Service) UpdateStatusWithAudit(ctx context.Context, id, status int64) (AuditSnapshots, error) {
	if !IsValidStatus(status) {
		return AuditSnapshots{}, xerr.BadRequest("common.invalidParam")
	}
	var snapshots AuditSnapshots
	err := s.withMemberUpdateTx(ctx, id, func(tx *ent.Tx, record *ent.Member) error {
		snapshots.TargetID = record.Code
		before, err := tx.Member.Query().Where(member.IDEQ(id), lockAuditSnapshot).Only(ctx)
		if err != nil {
			return err
		}
		after, err := tx.Member.UpdateOneID(id).SetStatus(status).Save(ctx)
		if err != nil {
			return err
		}
		snapshots = AuditSnapshots{TargetID: record.Code, Before: statusSnapshot(before.Status), After: statusSnapshot(after.Status)}
		return nil
	})
	if err != nil {
		return AuditSnapshots{TargetID: snapshots.TargetID}, err
	}
	return snapshots, nil
}

// ResetAuthErrors 将指定的认证错误计数清零，字段必须在允许列表中。
func (s *Service) ResetAuthErrors(ctx context.Context, id int64, field string) error {
	_, err := s.ResetAuthErrorsWithAudit(ctx, id, field)
	return err
}

func (s *Service) ResetAuthErrorsWithAudit(ctx context.Context, id int64, field string) (AuditSnapshots, error) {
	switch field {
	case memberauth.FieldSmsCodeErrorCount, memberauth.FieldEmailCodeErrorCount, memberauth.FieldLoginPasswordErrorCount, memberauth.FieldWithdrawalPasswordErrorCount:
	default:
		return AuditSnapshots{}, xerr.BadRequest("common.invalidParam")
	}
	var snapshots AuditSnapshots
	err := s.withMemberUpdateTx(ctx, id, func(tx *ent.Tx, record *ent.Member) error {
		snapshots.TargetID = record.Code
		before, err := tx.MemberAuth.Query().Where(memberauth.MemberIDEQ(id), lockAuditSnapshot).Only(ctx)
		if ent.IsNotFound(err) {
			return xerr.BadRequest("common.invalidParam")
		}
		if err != nil {
			return err
		}
		u := tx.MemberAuth.UpdateOneID(before.ID)
		switch field {
		case memberauth.FieldSmsCodeErrorCount:
			u.SetSmsCodeErrorCount(0)
		case memberauth.FieldEmailCodeErrorCount:
			u.SetEmailCodeErrorCount(0)
		case memberauth.FieldLoginPasswordErrorCount:
			u.SetLoginPasswordErrorCount(0)
		case memberauth.FieldWithdrawalPasswordErrorCount:
			u.SetWithdrawalPasswordErrorCount(0)
		}
		after, err := u.Save(ctx)
		if err != nil {
			return err
		}
		snapshots = auditFieldChange(field, authErrorCount(before, field), authErrorCount(after, field))
		snapshots.TargetID = record.Code
		return nil
	})
	if err != nil {
		return AuditSnapshots{TargetID: snapshots.TargetID}, err
	}
	return snapshots, nil
}

func authErrorCount(auth *ent.MemberAuth, field string) int64 {
	switch field {
	case memberauth.FieldSmsCodeErrorCount:
		return auth.SmsCodeErrorCount
	case memberauth.FieldEmailCodeErrorCount:
		return auth.EmailCodeErrorCount
	case memberauth.FieldLoginPasswordErrorCount:
		return auth.LoginPasswordErrorCount
	default:
		return auth.WithdrawalPasswordErrorCount
	}
}

// UpdateRemark 按 Unicode 字符数限制备注长度，并要求更新恰好一条会员资料。
func (s *Service) UpdateRemark(ctx context.Context, id int64, remark string) error {
	_, err := s.UpdateRemarkWithAudit(ctx, id, remark)
	return err
}

// UpdateRemarkWithAudit returns the remark before and after the committed update.
func (s *Service) UpdateRemarkWithAudit(ctx context.Context, id int64, remark string) (AuditSnapshots, error) {
	if !utf8.ValidString(remark) || utf8.RuneCountInString(remark) > maxRemarkRunes {
		return AuditSnapshots{}, xerr.BadRequest("common.invalidParam")
	}
	var snapshots AuditSnapshots
	err := s.withMemberUpdateTx(ctx, id, func(tx *ent.Tx, record *ent.Member) error {
		snapshots.TargetID = record.Code
		before, err := tx.MemberProfile.Query().Where(memberprofile.MemberIDEQ(id), lockAuditSnapshot).Only(ctx)
		if ent.IsNotFound(err) {
			return xerr.BadRequest("common.invalidParam")
		}
		if err != nil {
			return err
		}
		after, err := tx.MemberProfile.UpdateOneID(before.ID).SetRemark(remark).Save(ctx)
		if err != nil {
			return err
		}
		snapshots = auditFieldChange("remark", before.Remark, after.Remark)
		snapshots.TargetID = record.Code
		return nil
	})
	if err != nil {
		return AuditSnapshots{TargetID: snapshots.TargetID}, err
	}
	return snapshots, nil
}

func (s *Service) SetChatDisabled(ctx context.Context, id int64, disabled bool) error {
	_, err := s.SetChatDisabledWithAudit(ctx, id, disabled)
	return err
}

func (s *Service) SetChatDisabledWithAudit(ctx context.Context, id int64, disabled bool) (AuditSnapshots, error) {
	return s.updateMemberSwitch(ctx, id, member.FieldChatDisabled, disabled)
}
func (s *Service) SetBettingDisabled(ctx context.Context, id int64, disabled bool) error {
	_, err := s.SetBettingDisabledWithAudit(ctx, id, disabled)
	return err
}
func (s *Service) SetWithdrawalDisabled(ctx context.Context, id int64, disabled bool) error {
	_, err := s.SetWithdrawalDisabledWithAudit(ctx, id, disabled)
	return err
}

func (s *Service) SetBettingDisabledWithAudit(ctx context.Context, id int64, disabled bool) (AuditSnapshots, error) {
	return s.updateMemberSwitch(ctx, id, member.FieldBettingDisabled, disabled)
}

func (s *Service) SetWithdrawalDisabledWithAudit(ctx context.Context, id int64, disabled bool) (AuditSnapshots, error) {
	return s.updateMemberSwitch(ctx, id, member.FieldWithdrawalDisabled, disabled)
}

func (s *Service) updateMemberSwitch(ctx context.Context, id int64, field string, disabled bool) (AuditSnapshots, error) {
	var snapshots AuditSnapshots
	err := s.withMemberUpdateTx(ctx, id, func(tx *ent.Tx, record *ent.Member) error {
		snapshots.TargetID = record.Code
		before, err := tx.Member.Query().Where(member.IDEQ(id), lockAuditSnapshot).Only(ctx)
		if err != nil {
			return err
		}
		update := tx.Member.UpdateOneID(id)
		switch field {
		case member.FieldChatDisabled:
			after, err := update.SetChatDisabled(disabled).Save(ctx)
			if err != nil {
				return err
			}
			snapshots = auditFieldChange(field, before.ChatDisabled, after.ChatDisabled)
		case member.FieldBettingDisabled:
			after, err := update.SetBettingDisabled(disabled).Save(ctx)
			if err != nil {
				return err
			}
			snapshots = auditFieldChange(field, before.BettingDisabled, after.BettingDisabled)
		case member.FieldWithdrawalDisabled:
			after, err := update.SetWithdrawalDisabled(disabled).Save(ctx)
			if err != nil {
				return err
			}
			snapshots = auditFieldChange(field, before.WithdrawalDisabled, after.WithdrawalDisabled)
		}
		snapshots.TargetID = record.Code
		return nil
	})
	if err != nil {
		return AuditSnapshots{TargetID: snapshots.TargetID}, err
	}
	return snapshots, nil
}
