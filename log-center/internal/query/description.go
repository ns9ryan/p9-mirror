// 本文件将查询事件转换为文案渲染所需的信息。
package query

import "oa.98ent.com/p9/log-center/internal/query/description"

func changeDescription(event Event) string {
	input := description.Event{
		ActionKey:      event.ActionKey,
		ActionName:     event.ActionName,
		ActorAccount:   event.ActorAccount,
		ActorID:        event.ActorID,
		EventType:      event.EventType,
		Source:         event.Source,
		Status:         event.Status,
		BeforeSnapshot: event.BeforeSnapshot,
		AfterSnapshot:  event.AfterSnapshot,
		DisplayRules:   event.displayRules,
	}
	if event.Target != nil {
		input.Target = &description.Target{Type: event.Target.Type, ID: event.Target.ID}
	}
	return description.Describe(input)
}
