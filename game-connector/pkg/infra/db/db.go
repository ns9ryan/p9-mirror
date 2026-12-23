// Package db opens the gateway's PostgreSQL database with its ent client.
package db

import (
	"context"
	stdsql "database/sql"
	"fmt"
	"time"

	"oa.98ent.com/p9/game-connector/ent/vendordb"
	"oa.98ent.com/p9/game-connector/pkg/config"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	_ "github.com/jackc/pgx/v5/stdlib" // driver "pgx"
)

// Vendor is the ns9-game-vendor database. Dialect is for the queries built by hand with ent's SQL builder
// (tables chosen at run time); everything else uses the typed client.
type Vendor struct {
	*vendordb.Client
	Dialect string
}

// SQL is the query builder for this database.
func (v *Vendor) SQL() *entsql.DialectBuilder { return entsql.Dialect(v.Dialect) }

// open connects with the pool defaults the platform used on MySQL and pings.
func open(c config.DB) (*entsql.Driver, error) {
	conn, err := stdsql.Open("pgx", c.Dsn)
	if err != nil {
		return nil, err
	}
	def := func(v, d int) int {
		if v > 0 {
			return v
		}
		return d
	}
	conn.SetMaxIdleConns(def(c.MaxIdleConns, 20))
	conn.SetMaxOpenConns(def(c.MaxOpenConns, 50))
	conn.SetConnMaxLifetime(time.Duration(def(c.ConnMaxLifetime, 30)) * time.Minute)
	conn.SetConnMaxIdleTime(time.Duration(def(c.ConnMaxIdleTime, 10)) * time.Minute)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := conn.PingContext(ctx); err != nil {
		conn.Close()
		return nil, err
	}
	return entsql.OpenDB(dialect.Postgres, conn), nil
}

// OpenVendor connects to the game-vendor database and, when the config asks for it, creates or extends its tables.
func OpenVendor(c config.DB) (*Vendor, error) {
	drv, err := open(c)
	if err != nil {
		return nil, err
	}
	opts := []vendordb.Option{vendordb.Driver(drv)}
	if c.Debug {
		opts = append(opts, vendordb.Debug())
	}
	v := &Vendor{Client: vendordb.NewClient(opts...), Dialect: dialect.Postgres}
	if c.Migrate {
		if err := v.Schema.Create(context.Background()); err != nil {
			return nil, fmt.Errorf("migrate: %w", err)
		}
	}
	return v, nil
}
