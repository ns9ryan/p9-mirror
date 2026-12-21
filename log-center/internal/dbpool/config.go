package dbpool

import (
	"database/sql"
	"time"
)

type Config struct {
	MaxOpenConns    int           `json:",default=100"`
	MaxIdleConns    int           `json:",default=20"`
	ConnMaxIdleTime time.Duration `json:",default=5m"`
	ConnMaxLifetime time.Duration `json:",default=1h"`
}

func (c Config) Apply(db *sql.DB) {
	db.SetMaxOpenConns(c.MaxOpenConns)
	db.SetMaxIdleConns(c.MaxIdleConns)
	db.SetConnMaxIdleTime(c.ConnMaxIdleTime)
	db.SetConnMaxLifetime(c.ConnMaxLifetime)
}
