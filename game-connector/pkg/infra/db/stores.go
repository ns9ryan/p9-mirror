package db

import (
	"context"

	"oa.98ent.com/p9/game-connector/ent/vendordb"
	"oa.98ent.com/p9/game-connector/ent/vendordb/adminuser"
	"oa.98ent.com/p9/game-connector/ent/vendordb/vendorconfig"
)

// The back-office logic depends on these narrow views, so tests can substitute in-memory fakes.
// A missing row is reported as an error vendordb.IsNotFound recognises.

// VendorConfigStore is what the vendor-config back-office routes need from t_vendor_config.
type VendorConfigStore interface {
	FindOne(ctx context.Context, id int64) (*vendordb.VendorConfig, error)
	FindOneByCode(ctx context.Context, code string) (*vendordb.VendorConfig, error)
	Insert(ctx context.Context, data *vendordb.VendorConfig) error
	Update(ctx context.Context, data *vendordb.VendorConfig) error
	Delete(ctx context.Context, id int64) error
	// FindPage returns one page of configs, newest first, and the total row count.
	FindPage(ctx context.Context, limit, offset int64) ([]*vendordb.VendorConfig, int64, error)
}

// AdminFinder looks up a back-office admin by login email.
type AdminFinder interface {
	FindOneByEmail(ctx context.Context, email string) (*vendordb.AdminUser, error)
}

// VendorConfigs is VendorConfigStore on ent.
type VendorConfigs struct{ DB *Vendor }

func (s VendorConfigs) FindOne(ctx context.Context, id int64) (*vendordb.VendorConfig, error) {
	return s.DB.VendorConfig.Get(ctx, id)
}

func (s VendorConfigs) FindOneByCode(ctx context.Context, code string) (*vendordb.VendorConfig, error) {
	return s.DB.VendorConfig.Query().Where(vendorconfig.Code(code)).Only(ctx)
}

func (s VendorConfigs) Insert(ctx context.Context, d *vendordb.VendorConfig) error {
	return s.DB.VendorConfig.Create().SetCode(d.Code).SetSettings(d.Settings).SetNotes(d.Notes).Exec(ctx)
}

func (s VendorConfigs) Update(ctx context.Context, d *vendordb.VendorConfig) error {
	return s.DB.VendorConfig.UpdateOneID(d.ID).SetCode(d.Code).SetSettings(d.Settings).SetNotes(d.Notes).Exec(ctx)
}

func (s VendorConfigs) Delete(ctx context.Context, id int64) error {
	_, err := s.DB.VendorConfig.Delete().Where(vendorconfig.ID(id)).Exec(ctx)
	return err
}

func (s VendorConfigs) FindPage(ctx context.Context, limit, offset int64) ([]*vendordb.VendorConfig, int64, error) {
	total, err := s.DB.VendorConfig.Query().Count(ctx)
	if err != nil {
		return nil, 0, err
	}
	rows, err := s.DB.VendorConfig.Query().Order(vendordb.Desc(vendorconfig.FieldID)).Limit(int(limit)).Offset(int(offset)).All(ctx)
	return rows, int64(total), err
}

// Admins is AdminFinder on ent.
type Admins struct{ DB *Vendor }

func (a Admins) FindOneByEmail(ctx context.Context, email string) (*vendordb.AdminUser, error) {
	return a.DB.AdminUser.Query().Where(adminuser.Email(email)).Only(ctx)
}
