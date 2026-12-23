package nums

type AdminUserStatus int

const (
	AdminUserEnabled  AdminUserStatus = 1 // 启用
	AdminUserDisabled AdminUserStatus = 2 // 停用
)

type RoleStatus int

const (
	RoleEnabled  RoleStatus = 1 // 启用
	RoleDisabled RoleStatus = 2 // 停用
)

type IPWhitelistStatus int

const (
	IPWhitelistDisabled IPWhitelistStatus = 0 // 关闭
	IPWhitelistEnabled  IPWhitelistStatus = 1 // 开启
)

type LanguageDisabledFlag int

const (
	LanguageEnabled  LanguageDisabledFlag = 0 // 启用
	LanguageDisabled LanguageDisabledFlag = 1 // 停用
)
