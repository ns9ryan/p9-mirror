package query

import "testing"

func TestActivitySettingsDescription(t *testing.T) {
	event := Event{
		Source: "operator-activity", EventType: "OPERATION", Status: "SUCCESS",
		ActorAccount: "alice", ActionKey: "activity.update", Target: &Target{Type: "activity", ID: "42"},
		BeforeSnapshot: []byte(`{"settings":{"check_in":{"cycle_days":7,"day_schemas":[{"day":1,"amount":10,"extra_amount":9}]}}}`),
		AfterSnapshot:  []byte(`{"settings":{"check_in":{"cycle_days":15,"day_schemas":[{"day":1,"amount":20,"min_amount":5}]}}}`),
	}
	want := "活动-42 的签到配置的周期天数被 alice 由7修改为15。" +
		"活动-42 的签到配置的单天奖励第1项的基础奖励被 alice 由10修改为20。" +
		"活动-42 的签到配置的单天奖励第1项的额外奖励被 alice 由9修改为（空）。" +
		"活动-42 的签到配置的单天奖励第1项的随机奖励最小金额被 alice 由（空）修改为5。"
	if got := changeDescription(event); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestTaskSettingsDescription(t *testing.T) {
	for _, tt := range []struct{ before, after string }{
		{`{"payoutMode":"MANUAL","sort":20,"_display":{"payoutMode":"手动"}}`,
			`{"payoutMode":"AUTO","sort":10,"_display":{"payoutMode":"自动"}}`},
		{`{"settings":{"payoutMode":"MANUAL","sort":20,"_display":{"payoutMode":"手动"}}}`,
			`{"settings":{"payoutMode":"AUTO","sort":10,"_display":{"payoutMode":"自动"}}}`},
	} {
		event := Event{
			Source: "operator-activity", EventType: "OPERATION", Status: "SUCCESS",
			ActorAccount: "alice", ActionKey: "task.config.update", Target: &Target{Type: "task_config", ID: "42"},
			BeforeSnapshot: []byte(tt.before), AfterSnapshot: []byte(tt.after),
		}
		want := "任务配置-42 的派发方式被 alice 由手动修改为自动。任务配置-42 的排序被 alice 由20修改为10。"
		if got := changeDescription(event); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
}
