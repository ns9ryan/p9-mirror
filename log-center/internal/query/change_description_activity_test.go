package query

import "testing"

func TestActivityUpdateEnumerationDescriptions(t *testing.T) {
	event := Event{
		Source: "operator-activity", EventType: "OPERATION", Status: "SUCCESS",
		ActorAccount: "hai0722kenny", ActionKey: "activity.update", Target: &Target{Type: "activity", ID: "40"},
		BeforeSnapshot: []byte(`{"applyLimit":[],"applyMode":1,"claimLimit":[],"cycleMode":1,"payoutMode":3,"payoutTiming":1}`),
		AfterSnapshot:  []byte(`{"applyLimit":[1],"applyMode":2,"claimLimit":[1],"cycleMode":2,"payoutMode":2,"payoutTiming":2}`),
	}
	want := "活动-40 的参与限制被 hai0722kenny 由未设置修改为同设备号不限次数。" +
		"活动-40 的参与模式被 hai0722kenny 由自动参与修改为手动参与。" +
		"活动-40 的领取限制被 hai0722kenny 由未设置修改为充值后才可领取。" +
		"活动-40 的循环模式被 hai0722kenny 由不循环修改为每日。" +
		"活动-40 的奖励派发模式被 hai0722kenny 由自动派发修改为手动领取过期自动领。" +
		"活动-40 的奖励派发时间被 hai0722kenny 由实时修改为次日。"
	if got := changeDescription(event); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestActivityNestedEnumAndMultipleOptions(t *testing.T) {
	event := Event{
		Source: "operator-activity", EventType: "OPERATION", Status: "SUCCESS",
		ActorAccount: "alice", ActionKey: "activity.update", Target: &Target{Type: "activity", ID: "42"},
		BeforeSnapshot: []byte(`{"allowedClients":null,"settings":{"deposit_reward_type":1,"luck_wheel":{"wheel_trigger_mode":1}}}`),
		AfterSnapshot:  []byte(`{"allowedClients":[1,3],"settings":{"deposit_reward_type":3,"luck_wheel":{"wheel_trigger_mode":3}}}`),
	}
	want := "活动-42 的允许参与的客户端被 alice 由未设置修改为PC Web、Android。" +
		"活动-42 的充值奖励类型被 alice 由首充修改为累计。" +
		"活动-42 的幸运转盘配置的触发方式被 alice 由仅投注修改为投注或充值。"
	if got := changeDescription(event); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestActivityOperationDescriptions(t *testing.T) {
	tests := []struct {
		name, action, targetType, targetID, status, after, want string
	}{
		{"creation", "activity.create", "activity", "42", "SUCCESS",
			`{"name":"周末签到"}`, "alice 创建了活动-42，名称为周末签到。"},
		{"claim", "activity.order.claim", "activity_order", "A1001", "SUCCESS",
			`{"memberCode":"100086","activityId":42,"activityName":"周末签到"}`,
			"alice 为会员-100086 提交了活动订单-A1001 的奖励领取请求，所属活动为活动-42（周末签到）。"},
		{"claim without name", "activity.order.claim", "activity_order", "A1001", "SUCCESS",
			`{"memberCode":"100086","activityId":42}`,
			"alice 为会员-100086 提交了活动订单-A1001 的奖励领取请求，所属活动为活动-42。"},
		{"failed claim", "activity.order.claim", "activity_order", "A1001", "FAILED",
			`{"memberCode":"100086","activityId":42,"activityName":"周末签到"}`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			event := Event{
				Source: "operator-activity", EventType: "OPERATION", Status: tt.status,
				ActorAccount: "alice", ActionKey: tt.action, Target: &Target{Type: tt.targetType, ID: tt.targetID},
				AfterSnapshot: []byte(tt.after),
			}
			if got := changeDescription(event); got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}
