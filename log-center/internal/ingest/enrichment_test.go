package ingest

import (
	"net/netip"
	"strings"
	"testing"
)

func TestEnrichmentMasksAndProjectsScenarioFields(t *testing.T) {
	action := "agent.login"
	r := row{EventType: "LOGIN", ActionKey: &action,
		Payload:        []byte(`{"audit":{"descriptionKey":"agent login","clientIp":"192.0.2.5","userAgent":"Mozilla iPhone Safari","sessionId":"correlation"},"login":{"account":"alice","subjectType":"agent","loginType":1},"behavior":{"token":"sensitive"}}`),
		BeforeSnapshot: []byte(`{"nested":[{"withdraw_password":"sensitive"}]}`)}
	e := Enrichment{actions: map[string]Classification{action: {ModuleCode: "Agent", DescriptionKey: "api.agentLogin"}},
		locations: []ipLocation{{netip.MustParsePrefix("192.0.2.0/24"), Location{Country: "Test"}}}}
	e.apply(&r)
	detail := r.detail()
	if detail.DescriptionKey != "api.agentLogin" || rawString(detail.ModuleCode) != "Agent" || detail.DeviceType != "H5" ||
		detail.ClientIP != "192.0.2.5" || detail.SessionID != "correlation" || detail.Account != "alice" ||
		detail.LoginType == nil || *detail.LoginType != 1 || string(detail.Location) != `{"country":"Test"}` {
		t.Fatalf("unexpected projection: %+v", detail)
	}
	if strings.Contains(string(r.Payload), "sensitive") || strings.Contains(string(r.Payload), "userAgent") ||
		string(r.BeforeSnapshot) != `{"nested":[{"withdraw_password":"***"}]}` {
		t.Fatalf("unexpected sanitized event: %s %s", r.Payload, r.BeforeSnapshot)
	}
}
