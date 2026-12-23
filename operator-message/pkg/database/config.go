package database

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"net/url"
	"strconv"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	_ "github.com/jackc/pgx/v5/stdlib"
)

// DatabaseConf 分站PostgreSQL连接配置，不创建数据库。
type DatabaseConf struct {
	Host     string // 必填数据库地址。
	Port     int    // 端口1～65535。
	DBName   string // 必填分站库名，不能连接总站库。
	Username string // 数据库账号。
	Password string `json:",optional"` // 数据库连接账号的密码。
	SSLMode  string // PostgreSQL SSL模式。
}

// NewDriver 创建连接池并最多等待5秒检查数据库；失败关闭连接池，不建表或初始化业务数据。
func (c DatabaseConf) NewDriver() (*entsql.Driver, error) {
	if c.Host == "" || c.DBName == "" || c.Username == "" || c.SSLMode == "" {
		return nil, errors.New("数据库地址、库名、账号和SSL模式不能为空")
	}
	if c.Port < 1 || c.Port > 65535 {
		return nil, errors.New("数据库端口须为1～65535")
	}
	db, err := sql.Open("pgx", c.dsn()) // 先创建连接池句柄，尚未确认数据库网络可达。
	if err != nil {
		return nil, errors.New("创建分站数据库连接失败")
	}
	db.SetMaxOpenConns(100)                // 此进程连接池最多保留100个打开连接。
	db.SetMaxIdleConns(20)                 // 最多保留20个空闲连接以供复用。
	db.SetConnMaxIdleTime(5 * time.Minute) // 空闲超过5分钟的连接可被回收。
	db.SetConnMaxLifetime(time.Hour)       // 单个连接使用超过1小时后可被回收。
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// 实际检查连接，失败关闭池后交启动调用方处理；此处不建表或写业务数据。
	if err = db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, errors.New("检查分站数据库连接失败，请核对配置和网络")
	}
	return entsql.OpenDB(dialect.Postgres, db), nil
}

// dsn 编码账号密码，避免特殊字符改变连接地址。
func (c DatabaseConf) dsn() string {
	value := &url.URL{
		Scheme: "postgres",                                     // PostgreSQL协议。
		User:   url.UserPassword(c.Username, c.Password),       // 凭据只用于连接。
		Host:   net.JoinHostPort(c.Host, strconv.Itoa(c.Port)), // 支持IPv4和IPv6。
		Path:   c.DBName,                                       // 配置指定的分站库。
	}
	query := value.Query()
	query.Set("sslmode", c.SSLMode)
	value.RawQuery = query.Encode()
	return value.String()
}
