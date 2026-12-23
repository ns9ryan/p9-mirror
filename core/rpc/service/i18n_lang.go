package service

import (
	"context"
	"oa.98ent.com/p9/common/audit"
	"strings"

	"oa.98ent.com/p9/common/ctxdata"
	"oa.98ent.com/p9/common/xerr"
	coreI18n "oa.98ent.com/p9/core/common/i18n"
	"oa.98ent.com/p9/core/rpc/ent"
	enti18n "oa.98ent.com/p9/core/rpc/ent/i18n"
	enti18nlang "oa.98ent.com/p9/core/rpc/ent/i18nlang"
	"oa.98ent.com/p9/core/rpc/model"
)

type CreateI18nLangReq struct {
	Lang     string
	Name     string
	I18nKey  string
	Disabled int16
	SortNo   int
}

type UpdateI18nLangReq struct {
	ID       int64
	Lang     *string
	Name     *string
	I18nKey  *string
	Disabled *int16
	SortNo   *int
}

type I18nLangListReq struct {
	PageReq
	Lang     string
	Disabled *int16
}

// UpsertI18nLangs 更新或创建语言列表
func (d *Deps) UpsertI18nLangs(ctx context.Context, seeds []CreateI18nLangReq) error {
	return d.upsertI18nLangs(ctx, seeds, false)
}

func (d *Deps) upsertI18nLangs(ctx context.Context, seeds []CreateI18nLangReq, insertOnly bool) error {
	for _, s := range seeds {
		row, err := d.Client.I18nLang.Query().Where(enti18nlang.LangEQ(s.Lang)).Only(ctx)
		if err != nil {
			if !ent.IsNotFound(err) {
				return err
			}
			if _, err := d.Client.I18nLang.Create().
				SetLang(s.Lang).SetName(s.Name).SetI18nKey(strings.TrimSpace(s.I18nKey)).
				SetDisabled(s.Disabled).SetSortNo(s.SortNo).
				Save(ctx); err != nil {
				return err
			}
			continue
		}
		if insertOnly {
			continue
		}
		up := d.Client.I18nLang.UpdateOneID(row.ID)
		changed := false
		if strings.TrimSpace(row.Name) == "" && s.Name != "" {
			up.SetName(s.Name)
			changed = true
		}
		if strings.TrimSpace(row.I18nKey) == "" && strings.TrimSpace(s.I18nKey) != "" {
			up.SetI18nKey(strings.TrimSpace(s.I18nKey))
			changed = true
		}
		if changed {
			if err := up.Exec(ctx); err != nil {
				return err
			}
		}
	}
	return nil
}

func (d *Deps) CreateI18nLang(ctx context.Context, req CreateI18nLangReq) (*model.I18nLang, error) {
	lang, err := normalizeLangCode(req.Lang)
	if err != nil {
		return nil, err
	}
	name, err := normalizeLangName(req.Name, true)
	if err != nil {
		return nil, err
	}
	if err := validFlag01(req.Disabled); err != nil {
		return nil, err
	}
	taken, err := d.i18nLangTaken(ctx, lang, 0)
	if err != nil {
		return nil, err
	}
	if taken {
		return nil, xerr.BadRequest(coreI18n.I18nLangExists)
	}
	row, err := d.Client.I18nLang.Create().
		SetLang(lang).SetName(name).SetI18nKey(strings.TrimSpace(req.I18nKey)).
		SetDisabled(req.Disabled).SetSortNo(req.SortNo).
		Save(ctx)
	if err != nil {
		return nil, xerr.EntInternalServerError(coreI18n.I18nLangCreateFailed, err)
	}
	m := i18nLangFromEnt(row)
	return &m, nil
}

func (d *Deps) UpdateI18nLang(ctx context.Context, req UpdateI18nLangReq) error {
	return d.UpdateI18nLangWithAudit(ctx, req, nil)
}

func (d *Deps) UpdateI18nLangWithAudit(ctx context.Context, req UpdateI18nLangReq, snapshots *audit.Snapshots) error {
	row, err := d.i18nLangByID(ctx, req.ID)
	if err != nil {
		return err
	}
	next := row
	if req.Lang != nil {
		lang, err := normalizeLangCode(*req.Lang)
		if err != nil {
			return err
		}
		if lang != row.Lang {
			used, err := d.i18nHasEntries(ctx, row.Lang)
			if err != nil {
				return err
			}
			if used {
				return xerr.BadRequest(coreI18n.I18nCannotChangeLangWithEntries)
			}
		}
		next.Lang = lang
	}
	if req.Name != nil {
		name, err := normalizeLangName(*req.Name, true)
		if err != nil {
			return err
		}
		next.Name = name
	}
	if req.I18nKey != nil {
		next.I18nKey = strings.TrimSpace(*req.I18nKey)
	}
	if req.Disabled != nil {
		if err := validFlag01(*req.Disabled); err != nil {
			return err
		}
		next.Disabled = *req.Disabled
	}
	if req.SortNo != nil {
		next.SortNo = *req.SortNo
	}
	taken, err := d.i18nLangTaken(ctx, next.Lang, row.ID)
	if err != nil {
		return err
	}
	if taken {
		return xerr.BadRequest(coreI18n.I18nLangExists)
	}
	upd := d.Client.I18nLang.UpdateOneID(row.ID).
		SetLang(next.Lang).SetName(next.Name).SetI18nKey(next.I18nKey).
		SetDisabled(next.Disabled).SetSortNo(next.SortNo)
	if snapshots == nil {
		return upd.Exec(ctx)
	}
	updated, err := upd.Save(ctx)
	if err != nil {
		return err
	}
	snapshots.Before = languageAuditFields(row)
	snapshots.After = languageAuditFields(i18nLangFromEnt(updated))
	return nil
}

func (d *Deps) DeleteI18nLangs(ctx context.Context, ids []int64) error {
	_, err := d.DeleteI18nLangsWithName(ctx, ids)
	return err
}

func (d *Deps) DeleteI18nLangsWithName(ctx context.Context, ids []int64) (string, error) {
	var deletedName string
	for _, id := range ids {
		row, err := d.i18nLangByID(ctx, id)
		if err != nil {
			return "", err
		}
		used, err := d.i18nHasEntries(ctx, row.Lang)
		if err != nil {
			return "", err
		}
		if used {
			return "", xerr.BadRequest(coreI18n.I18nCannotDeleteLangWithEntries)
		}
		if err := d.Client.I18nLang.DeleteOneID(id).Exec(ctx); err != nil {
			return "", err
		}
		if len(ids) == 1 {
			deletedName = row.Name
		}
	}
	return deletedName, nil
}

func (d *Deps) ListI18nLangs(ctx context.Context, req I18nLangListReq) ([]model.I18nLang, int64, error) {
	q := d.Client.I18nLang.Query()
	if s := strings.TrimSpace(req.Lang); s != "" {
		q.Where(enti18nlang.LangContains(s))
	}
	if req.Disabled != nil {
		q.Where(enti18nlang.DisabledEQ(*req.Disabled))
	}
	total, err := q.Clone().Count(ctx)
	if err != nil {
		return nil, 0, err
	}
	req.normalize(50)
	list, err := q.Order(ent.Asc(enti18nlang.FieldSortNo), ent.Asc(enti18nlang.FieldLang), ent.Asc(enti18nlang.FieldID)).
		Offset((req.Page - 1) * req.PageSize).
		Limit(req.PageSize).
		All(ctx)
	return i18nLangsFromEnt(list), int64(total), err
}

func (d *Deps) ListEnabledI18nLangs(ctx context.Context, operatorCode string) ([]model.I18nLang, error) {
	code := ""
	if c := ctxdata.ClaimsFromCtx(ctx); c != nil {
		code = strings.TrimSpace(c.OperatorCode)
	}
	if code == "" {
		code = strings.TrimSpace(operatorCode)
	}
	if code == "" && d.IsOperatorMode() {
		return nil, xerr.BadRequest(coreI18n.AuthOperatorCodeRequired)
	}
	ctx = ctxdata.WithOperatorCode(ctx, code)
	list, err := d.Client.I18nLang.Query().
		Where(enti18nlang.DisabledEQ(0)).
		Order(ent.Asc(enti18nlang.FieldSortNo), ent.Asc(enti18nlang.FieldLang), ent.Asc(enti18nlang.FieldID)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	return i18nLangsFromEnt(list), nil
}

func (d *Deps) i18nLangByID(ctx context.Context, id int64) (model.I18nLang, error) {
	row, err := d.Client.I18nLang.Get(ctx, id)
	if err != nil {
		if ent.IsNotFound(err) {
			return model.I18nLang{}, xerr.NotFound(coreI18n.I18nLangNotFound)
		}
		return model.I18nLang{}, err
	}
	return i18nLangFromEnt(row), nil
}

func (d *Deps) i18nLangTaken(ctx context.Context, lang string, exceptID int64) (bool, error) {
	q := d.Client.I18nLang.Query().Where(enti18nlang.LangEQ(lang))
	if exceptID > 0 {
		q = q.Where(enti18nlang.IDNEQ(exceptID))
	}
	return q.Exist(ctx)
}

func (d *Deps) i18nHasEntries(ctx context.Context, lang string) (bool, error) {
	return d.Client.I18n.Query().Where(enti18n.LangEQ(lang)).Exist(ctx)
}

func (d *Deps) requireSupportedLang(ctx context.Context, lang string) error {
	exist, err := d.Client.I18nLang.Query().Where(enti18nlang.LangEQ(lang)).Exist(ctx)
	if err != nil {
		return err
	}
	if !exist {
		// return xerr.BadRequest(coreI18n.I18nLangNotSupported)
	}
	return nil
}

func (d *Deps) withTx(ctx context.Context, fn func(*Deps) error) error {
	tx, err := d.Client.Tx(ctx)
	if err != nil {
		return err
	}
	nd := *d
	nd.Client = tx.Client()
	if err := fn(&nd); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

func (d *Deps) ReorderI18nLang(ctx context.Context, id, targetID int64) error {
	return d.ReorderI18nLangWithAudit(ctx, id, targetID, nil)
}

func (d *Deps) ReorderI18nLangWithAudit(ctx context.Context, id, targetID int64, snapshots *audit.Snapshots) error {
	if id <= 0 || targetID <= 0 {
		return xerr.BadRequest(coreI18n.InvalidParam)
	}
	if id == targetID {
		return nil
	}
	if _, err := d.i18nLangByID(ctx, id); err != nil {
		return err
	}
	if _, err := d.i18nLangByID(ctx, targetID); err != nil {
		return err
	}
	return d.withTx(ctx, func(tx *Deps) error {
		list, err := tx.Client.I18nLang.Query().
			Order(ent.Asc(enti18nlang.FieldSortNo), ent.Asc(enti18nlang.FieldLang), ent.Asc(enti18nlang.FieldID)).
			All(ctx)
		if err != nil {
			return err
		}
		from, to := -1, -1
		for i, row := range list {
			if row.ID == id {
				from = i
			}
			if row.ID == targetID {
				to = i
			}
		}
		if from < 0 || to < 0 {
			return xerr.NotFound(coreI18n.I18nLangNotFound)
		}
		item := list[from]
		if snapshots != nil {
			before := i18nLangFromEnt(item)
			after := before
			after.SortNo = to + 1
			snapshots.Before, snapshots.After = languageAuditFields(before), languageAuditFields(after)
		}
		list = append(list[:from], list[from+1:]...)
		list = append(list[:to], append([]*ent.I18nLang{item}, list[to:]...)...)
		for i, row := range list {
			if err := tx.Client.I18nLang.UpdateOneID(row.ID).SetSortNo(i + 1).Exec(ctx); err != nil {
				return err
			}
		}
		return nil
	})
}

func normalizeLangCode(lang string) (string, error) {
	lang = strings.TrimSpace(lang)
	if lang == "" {
		return "", xerr.BadRequest(coreI18n.I18nLangRequired)
	}
	return lang, nil
}

func normalizeLangName(name string, required bool) (string, error) {
	name = strings.TrimSpace(name)
	if required && name == "" {
		return "", xerr.BadRequest(coreI18n.I18nNameRequired)
	}
	return name, nil
}

func validFlag01(v int16) error {
	if v != 0 && v != 1 {
		return xerr.BadRequest(coreI18n.InvalidParam)
	}
	return nil
}
