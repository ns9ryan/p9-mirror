package config

import "fmt"

// ImageLimitsConfig 只限制图片中转上传；缺省关闭，旧普通文件和启动流程保持兼容。
// 配置错误在图片请求时返回503，不在服务启动阶段连接或校验Redis。
type ImageLimitsConfig struct {
	Enabled             bool            `mapstructure:"enabled"`                // 是否执行共享频率与每日额度检查。
	Redis               ImageLimitRedis `mapstructure:"redis"`                  // API首次图片请求时创建客户端，连接配置修改需重启。
	AccountPerMinute    int64           `mapstructure:"account_per_minute"`     // 单账号滚动60秒最多尝试次数。
	AccountBurst        int64           `mapstructure:"account_burst"`          // 单账号令牌桶容量，按每分钟额度匀速补充。
	OperatorPerMinute   int64           `mapstructure:"operator_per_minute"`    // 同分站全部账号滚动60秒总尝试次数。
	AccountDailyCount   int64           `mapstructure:"account_daily_count"`    // 单账号每日成功图片张数。
	AccountDailyMiB     int64           `mapstructure:"account_daily_mib"`      // 单账号每日成功图片容量，单位MiB。
	OperatorDailyCount  int64           `mapstructure:"operator_daily_count"`   // 分站每日成功图片总张数。
	OperatorDailyMiB    int64           `mapstructure:"operator_daily_mib"`     // 分站每日成功图片总容量，单位MiB。
	DayUTCOffsetMinutes int             `mapstructure:"day_utc_offset_minutes"` // 每日零点的UTC固定偏移分钟，480为北京时间。
}

// ImageLimitRedis 复用现有Redis；所有OSS实例须连接同一计数库，不在此保存图片。
type ImageLimitRedis struct {
	Address  string `mapstructure:"address"`  // 现有Redis的host:port。
	Username string `mapstructure:"username"` // ACL账号，空值使用默认账号。
	Password string `mapstructure:"password"` // 对应Redis账号的密码，不输出到日志。
	DB       int    `mapstructure:"db"`       // Redis逻辑库编号，计数使用独立oss:image键前缀。
}

// Valid 检查启用后的额度；不把0或负数解释为无限制，以免配置错误绕过保护。
func (c ImageLimitsConfig) Valid() bool {
	values := []int64{
		c.AccountPerMinute, c.AccountBurst, c.OperatorPerMinute,
		c.AccountDailyCount, c.AccountDailyMiB, c.OperatorDailyCount, c.OperatorDailyMiB,
	}
	for _, value := range values {
		if value <= 0 || value > 1<<30 {
			return false
		}
	}
	return c.AccountBurst <= c.AccountPerMinute && c.DayUTCOffsetMinutes >= -720 && c.DayUTCOffsetMinutes <= 840
}

// imageLimitsSummary 热更新日志只描述额度和连接目标，连接字段变更仍须重启API。
func imageLimitsSummary(c ImageLimitsConfig) string {
	return fmt.Sprintf("enabled=%t account=%d/min burst=%d daily=%d/%dMiB "+
		"operator=%d/min daily=%d/%dMiB offset=%d redis=%s db=%d user=%s（连接配置需重启）",
		c.Enabled, c.AccountPerMinute, c.AccountBurst, c.AccountDailyCount, c.AccountDailyMiB,
		c.OperatorPerMinute, c.OperatorDailyCount, c.OperatorDailyMiB, c.DayUTCOffsetMinutes,
		c.Redis.Address, c.Redis.DB, c.Redis.Username)
}
