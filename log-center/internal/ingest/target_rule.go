// 本文件负责从快照按审计目录规则解析目标标识。
package ingest

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

var catalogIdentifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)

type targetRule struct {
	Type       string `json:"type"`
	BeforePath string `json:"beforePath"`
	AfterPath  string `json:"afterPath"`
}

// applyTargetRule 根据审计目录规则从快照补齐目标标识。
func (r *row) applyTargetRule() bool {
	if len(r.Classification.IngestRules) == 0 {
		return true
	}
	var rules struct {
		Target *targetRule `json:"target"`
	}
	if err := json.Unmarshal(r.Classification.IngestRules, &rules); err != nil {
		return false
	}
	rule := rules.Target
	if rule == nil {
		return true
	}
	if !catalogIdentifier.MatchString(rule.Type) || (rule.BeforePath == "" && rule.AfterPath == "") {
		return false
	}

	var fields map[string]json.RawMessage
	if json.Unmarshal(r.Payload, &fields) != nil || fields == nil {
		return false
	}
	var audit map[string]json.RawMessage
	if json.Unmarshal(fields["audit"], &audit) != nil || audit == nil {
		return false
	}
	// An explicitly supplied reference is retained for callers using the old contract.
	var target map[string]json.RawMessage
	_ = json.Unmarshal(audit["target"], &target)
	if auditString(target, "id") != "" && auditString(target, "type") != "" {
		return true
	}
	id := snapshotTargetID(r.AfterSnapshot, rule.AfterPath)
	if id == "" {
		id = snapshotTargetID(r.BeforeSnapshot, rule.BeforePath)
	}
	if id == "" {
		return true
	}
	audit["target"], _ = json.Marshal(map[string]string{"type": rule.Type, "id": id})
	fields["audit"], _ = json.Marshal(audit)
	r.Payload, _ = json.Marshal(fields)
	return true
}

// snapshotTargetID 按指定路径读取快照中的字符串或数字目标 ID。
func snapshotTargetID(value json.RawMessage, path string) string {
	if path == "" {
		return ""
	}
	for _, key := range strings.Split(path, ".") {
		var object map[string]json.RawMessage
		if key == "" || json.Unmarshal(value, &object) != nil {
			return ""
		}
		value = object[key]
	}
	var id string
	if json.Unmarshal(value, &id) == nil {
		if len(id) <= 128 && utf8.ValidString(id) && !strings.ContainsRune(id, 0) {
			return id
		}
		return ""
	}
	if number, err := strconv.ParseInt(string(value), 10, 64); err == nil && number > 0 {
		return strconv.FormatInt(number, 10)
	}
	return ""
}
