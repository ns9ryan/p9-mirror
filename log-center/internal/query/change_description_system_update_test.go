package query

import "testing"

func TestSystemUpdateDescriptions(t *testing.T) {
	tests := []struct {
		action, targetType, before, after, want string
	}{
		{"role.update", "role", `{"roleName":"旧角色","description":"旧说明"}`, `{"roleName":"新角色","description":"新说明"}`,
			"角色-旧角色 的描述被 alice 由旧说明修改为新说明。角色-旧角色 的名称被 alice 由旧角色修改为新角色。"},
		{"user.update", "admin_user", `{"username":"bob"}`, `{"username":"bob","_changedFields":["mobile","email"]}`,
			"用户-bob 的手机号被 alice 修改了。用户-bob 的邮箱被 alice 修改了。"},
		{"authority.menu.update", "role", `{"roleName":"财务","items":{"2":"旧菜单","3":"已有菜单"}}`, `{"roleName":"财务","items":{"1":"新菜单","3":"菜单已改名"}}`,
			"alice 为角色-财务新增了菜单权限 新菜单。alice 为角色-财务移除了菜单权限 旧菜单。"},
		{"user.ip-whitelist.update", "admin_user", `{"username":"bob","whitelist":[]}`, `{"username":"bob","whitelist":["192.0.2.10"]}`,
			"alice 为用户-bob新增了IP 白名单条目 192.0.2.10。"},
		{"i18n.update-by-key", "i18n_entry", `{"transKey":"menu.settings","translations":{"platform/zh-CN":null}}`, `{"transKey":"menu.settings","translations":{"platform/zh-CN":"设置"}}`,
			"翻译词条-menu.settings 的翻译内容（platform/zh-CN）被 alice 由（空）修改为设置。"},
		{"i18n.lang.reorder", "i18n_lang", `{"name":"简体中文","sortNo":2}`, `{"name":"简体中文","sortNo":5}`,
			"语言-简体中文 的排序被 alice 由2修改为5。"},
	}
	for _, source := range []string{"platform-core-rpc", "operator-core-rpc"} {
		for _, tt := range tests {
			t.Run(source+"/"+tt.action, func(t *testing.T) {
				event := Event{
					Source: source, EventType: "OPERATION", Status: "SUCCESS",
					ActorAccount: "alice", ActionKey: tt.action, Target: &Target{Type: tt.targetType, ID: "42"},
					BeforeSnapshot: []byte(tt.before), AfterSnapshot: []byte(tt.after),
				}
				if got := changeDescription(event); got != tt.want {
					t.Fatalf("got %q, want %q", got, tt.want)
				}
			})
		}
	}
}
