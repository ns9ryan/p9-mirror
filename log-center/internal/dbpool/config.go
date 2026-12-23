// 本文件负责服务配置结构及运行参数。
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

// Apply 将连接池参数应用到 SQL 数据库连接池。
func (c Config) Apply(db *sql.DB) {
	db.SetMaxOpenConns(c.MaxOpenConns)
	db.SetMaxIdleConns(c.MaxIdleConns)
	db.SetConnMaxIdleTime(c.ConnMaxIdleTime)
	db.SetConnMaxLifetime(c.ConnMaxLifetime)
}
