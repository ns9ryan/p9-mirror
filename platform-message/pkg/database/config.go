package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	_ "github.com/jackc/pgx/v5/stdlib"
)

const (
	defaultMaxOpenConns    = 100             // 最大连接数。
	defaultMaxIdleConns    = 20              // 最大空闲连接数。
	defaultConnMaxIdleTime = 5 * time.Minute // 空闲连接最长保留时间。
	defaultConnMaxLifetime = time.Hour       // 单个连接最长使用时间。
	defaultPingTimeout     = 5 * time.Second // 启动时检查数据库的超时时间。
)

// DatabaseConf PostgreSQL 连接配置。
type DatabaseConf struct {
	Host     string // 数据库地址。
	Port     int    // 数据库端口。
	DBName   string // 数据库名称。
	Username string // 数据库用户名。
	Password string `json:",optional"` // 数据库密码；无密码时留空。
	SSLMode  string // PostgreSQL SSL 模式。
}

// NewDriver 创建连接池并检查连接，不创建数据库或表；检查失败时关闭连接池并返回错误。
func (c DatabaseConf) NewDriver() (*entsql.Driver, error) {
	if err := c.validate(); err != nil {
		return nil, err
	}

	db, err := sql.Open("pgx", c.dsn()) // 创建连接池句柄，实际可达性由下方PingContext检查。
	if err != nil {
		return nil, fmt.Errorf("创建数据库连接池失败: %w", err)
	}
	configurePool(db) // 设置连接数量和回收时间，此步骤不执行SQL或自动迁移。

	// 启动时最多等待 5 秒，连接失败由服务入口停止启动。
	ctx, cancel := context.WithTimeout(context.Background(), defaultPingTimeout)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("连接数据库失败: %w", err)
	}

	return entsql.OpenDB(dialect.Postgres, db), nil // 将已检查的连接池包装为Ent驱动，后续业务共用。
}

// validate 检查连接所需的配置。
func (c DatabaseConf) validate() error {
	if c.Host == "" {
		return errors.New("数据库地址不能为空")
	}
	if c.Port <= 0 || c.Port > 65535 {
		return fmt.Errorf("数据库端口无效: %d", c.Port)
	}
	if c.DBName == "" {
		return errors.New("数据库名称不能为空")
	}
	if c.Username == "" {
		return errors.New("数据库用户名不能为空")
	}
	if c.SSLMode == "" {
		return errors.New("数据库 SSL 模式不能为空")
	}
	return nil
}

// dsn 编码连接参数，避免密码中的特殊字符破坏连接地址。
func (c DatabaseConf) dsn() string {
	user := url.User(c.Username)
	if c.Password != "" {
		user = url.UserPassword(c.Username, c.Password)
	}
	dsn := &url.URL{
		Scheme: "postgres",                                     // PostgreSQL 协议。
		User:   user,                                           // 数据库账号。
		Host:   net.JoinHostPort(c.Host, strconv.Itoa(c.Port)), // 数据库地址和端口。
		Path:   c.DBName,                                       // 目标数据库。
	}
	query := dsn.Query()
	query.Set("sslmode", c.SSLMode) // 通过URL编码传递TLS模式，不手工拼接账号密码。
	dsn.RawQuery = query.Encode()
	return dsn.String()
}

// configurePool 沿用总站服务的连接池设置。
func configurePool(db *sql.DB) {
	db.SetMaxOpenConns(defaultMaxOpenConns)
	db.SetMaxIdleConns(defaultMaxIdleConns)
	db.SetConnMaxIdleTime(defaultConnMaxIdleTime)
	db.SetConnMaxLifetime(defaultConnMaxLifetime)
}
