package audit

import (
	"context"
	"errors"
	"testing"

	"oa.98ent.com/p9/common/i18n"
	"oa.98ent.com/p9/common/xerr"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type failureReporter struct {
	Reporter
	event  Event
	reason string
}

func (r *failureReporter) ReportOperation(_ context.Context, event Event, operation Operation) error {
	r.event, r.reason = event, operation.FailReason
	return nil
}

func (r *failureReporter) ReportLogin(_ context.Context, event Event, login Login) error {
	r.event, r.reason = event, login.FailReason
	return nil
}

func TestAuditReportsChineseFailureReason(t *testing.T) {
	SetFailureDictLoader(func(_ context.Context, code, group, lang string) (map[string]string, error) {
		if code != i18n.CodeOperator || group != i18n.GroupError || lang != i18n.LangZH {
			t.Fatalf("unexpected dictionary %s/%s/%s", code, group, lang)
		}
		return map[string]string{"activity.orderNotPendingClaim": "该活动订单当前不可领取"}, nil
	})
	t.Cleanup(func() {
		i18n.SetDictLoader(nil)
		i18n.Invalidate(i18n.CodeOperator, i18n.GroupError, i18n.LangZH)
	})

	tests := []struct {
		err      error
		explicit string
		want     string
	}{
		{status.Error(codes.InvalidArgument, "activity.orderNotPendingClaim"), "", "该活动订单当前不可领取"},
		{xerr.BadRequest("今日已签到"), "", "今日已签到"},
		{errors.New("private database error"), "", "系统内部错误"},
		{xerr.BadRequest("activity.unknown"), "", "操作失败"},
		{xerr.BadRequest("activity.unknown"), "已达到领取上限", "已达到领取上限"},
	}
	for _, tt := range tests {
		reporter := &failureReporter{}
		if err := ReportOperationResult(context.Background(), reporter, Event{}, Operation{FailReason: tt.explicit}, tt.err); err != nil {
			t.Fatal(err)
		}
		if reporter.event.Outcome != Failed || reporter.reason != tt.want {
			t.Fatalf("got %v %q, want Failed %q", reporter.event.Outcome, reporter.reason, tt.want)
		}
	}
	reporter := &failureReporter{}
	if err := ReportLoginResult(context.Background(), reporter, Event{}, Login{}, status.Error(codes.Unauthenticated, "invalid login")); err != nil {
		t.Fatal(err)
	}
	if reporter.event.Outcome != Failed || reporter.reason != "未登录或登录已失效" {
		t.Fatalf("unexpected login audit: %v %q", reporter.event.Outcome, reporter.reason)
	}
}
