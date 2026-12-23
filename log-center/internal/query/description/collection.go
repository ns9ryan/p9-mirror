// 本文件负责集合字段新增、移除的描述。
package description

import (
	"fmt"
	"slices"
	"strings"
)

// snapshotCollection 从快照中读取集合成员及其展示信息。
func snapshotCollection(value any) map[string]string {
	switch values := value.(type) {
	case map[string]any:
		items := make(map[string]string, len(values))
		for id, value := range values {
			items[id], _ = value.(string)
		}
		return items
	case []any:
		items := make(map[string]string, len(values))
		for _, value := range values {
			if id, ok := value.(string); ok {
				items[id] = id
			}
		}
		return items
	case nil:
		return nil
	}
	return nil
}

// describeCollection 比较前后集合并展示新增或移除的成员。
func describeCollection(actor, target, label string, before, after map[string]string, added, removed string) string {
	var description strings.Builder
	for _, change := range []struct {
		items, other map[string]string
		verb         string
	}{{after, before, added}, {before, after, removed}} {
		var keys []string
		for key := range change.items {
			if _, exists := change.other[key]; !exists {
				keys = append(keys, key)
			}
		}
		if len(keys) == 0 {
			continue
		}
		slices.Sort(keys)
		names := make([]string, 0, len(keys))
		for _, key := range keys {
			name := change.items[key]
			if name == "" {
				name = key
			}
			names = append(names, name)
		}
		fmt.Fprintf(&description, "%s 为%s%s%s %s。", actor, target, change.verb, label, strings.Join(names, "、"))
	}
	return description.String()
}
