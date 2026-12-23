// 本文件负责游戏首页组件和区域限制的逐项比较。
package description

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
	"oa.98ent.com/p9/log-center/internal/nums"
)

const (
	sectionTypeField       = "component_type"
	sectionSortField       = "sort_no"
	doubleDisplayField     = "double_display"
	exclusiveProviderField = "exclusive_provider"
	sectionGameCodeField   = "game_code"
	sectionNameField       = "name_i18n"
)

// gameObject 读取可选子对象，缺失时返回 nil，兼容新增和删除。
func gameObject(value any) map[string]any {
	obj, _ := value.(map[string]any)
	return obj
}

// gameField 兼容 protobuf 字段名及其 JSON 驼峰写法。
func gameField(obj map[string]any, key string) any {
	if v, ok := obj[key]; ok {
		return v
	}
	if !strings.Contains(key, "_") {
		return nil
	}
	parts := strings.Split(key, "_")
	for i := 1; i < len(parts); i++ {
		parts[i] = strings.ToUpper(parts[i][:1]) + parts[i][1:]
	}
	return obj[strings.Join(parts, "")]
}

// gameScalar 保留编码和数字原文，避免大整数经过浮点转换。
func gameScalar(v any) string {
	switch value := v.(type) {
	case string:
		return value
	case json.Number:
		return value.String()
	}
	return ""
}

// gameCountries 将国家列表按集合比较，保留原编码便于核对业务配置。
func gameCountries(v any) map[string]string {
	countries := snapshotCollection(v)
	for code := range countries {
		region, err := language.ParseRegion(code)
		if err == nil && region.IsCountry() {
			if name := display.Chinese.Regions().Name(region); name != "" && name != code {
				countries[code] = name + "（" + code + "）"
			}
		}
	}
	return countries
}

// describeGameRegions 独立比较允许和禁止名单，不受列表顺序影响。
func describeGameRegions(actor, target string, before, after map[string]any) string {
	var out strings.Builder
	for _, field := range []struct{ key, label string }{
		{"allowed_countries", "允许访问的国家或地区"},
		{"blocked_countries", "禁止访问的国家或地区"},
	} {
		old := gameCountries(gameField(before, field.key))
		current := gameCountries(gameField(after, field.key))
		out.WriteString(describeCollection(actor, target, field.label, old, current, "新增了", "移除了"))
	}
	return out.String()
}

// gameLayoutDiff 按字段路径汇总一条首页版面事件的变更。
type gameLayoutDiff struct {
	actor string
	text  strings.Builder
}

// writeChange 仅记录实际变化，区分设置、清空和修改。
func (d *gameLayoutDiff) writeChange(path, old, current string) {
	if old == current {
		return
	}
	switch {
	case old == "":
		fmt.Fprintf(&d.text, "%s 将%s设为%s。", d.actor, path, current)
	case current == "":
		fmt.Fprintf(&d.text, "%s 清除了%s（原为%s）。", d.actor, path, old)
	default:
		fmt.Fprintf(&d.text, "%s 被 %s 由%s修改为%s。", path, d.actor, old, current)
	}
}

// indexGameItems 将组件、游戏和活动按业务编码匹配。无编码配置按位置匹配，重复编码保留出现次序。
func indexGameItems(value any, key string) map[string]map[string]any {
	list, _ := value.([]any)
	items := make(map[string]map[string]any, len(list))
	counts := map[string]int{}
	for i, v := range list {
		item := gameObject(v)
		if item == nil {
			continue
		}
		id := ""
		if key != "" {
			id = gameScalar(gameField(item, key))
		}
		label := "第" + strconv.Itoa(i+1) + "项"
		if id != "" {
			label = "「" + id + "」"
			counts[id]++
			if counts[id] > 1 {
				label += fmt.Sprintf("（第%d项）", counts[id])
			}
		}
		items[label] = item
	}
	return items
}

// sortedGameKeys 按固定顺序遍历前后快照键的并集。
func sortedGameKeys[T any](before, after map[string]T) []string {
	keys := slices.Collect(maps.Keys(before))
	for key := range after {
		if _, ok := before[key]; !ok {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys
}

// compareItems 记录条目增删，并继续比较新增及保留条目的子字段。
func (d *gameLayoutDiff) compareItems(path, key string, before, after any, compare func(string, map[string]any, map[string]any)) {
	old, current := indexGameItems(before, key), indexGameItems(after, key)
	for _, id := range sortedGameKeys(old, current) {
		name := path + id
		if current[id] == nil {
			fmt.Fprintf(&d.text, "%s 移除了%s。", d.actor, name)
			continue
		}
		if old[id] == nil {
			fmt.Fprintf(&d.text, "%s 新增了%s。", d.actor, name)
		}
		compare(name, old[id], current[id])
	}
}

// gameSectionValue 还原 protobuf 省略的零值，并按字段解释状态和开关。
func gameSectionValue(obj map[string]any, key string) string {
	v := gameField(obj, key)
	value := gameScalar(v)
	switch key {
	case sectionTypeField:
		if nums.GameComponentType(value) == nums.GameComponentGrid {
			return "游戏网格"
		}
	case doubleDisplayField, gameStatusField:
		if obj == nil {
			return ""
		}
		// protobuf 的 false 会被 omitempty 省略。
		if key == doubleDisplayField {
			if v == true {
				return "开启"
			}
			return "关闭"
		}
		if v == true {
			return "启用"
		}
		if v == false {
			return "禁用"
		}
		if label := gameLayoutStatusLabels[json.Number(value)]; label != "" {
			return label
		}
	case sectionSortField:
		if obj != nil && value == "" {
			return "0"
		}
	}
	return value
}

// compareField 跳过新增条目中未提供的字段。
func (d *gameLayoutDiff) compareField(path string, before, after map[string]any, key, label string) {
	if before == nil && gameField(after, key) == nil {
		return
	}
	d.writeChange(path+"的"+label, gameSectionValue(before, key), gameSectionValue(after, key))
}

// compareConfig 区分独享厂商未设置和已设置但禁用两种状态。
func (d *gameLayoutDiff) compareConfig(path string, before, after map[string]any) {
	d.compareField(path, before, after, doubleDisplayField, "双列展示")
	old := gameObject(gameField(before, exclusiveProviderField))
	current := gameObject(gameField(after, exclusiveProviderField))
	path += "的独享厂商"
	if old == nil && current == nil {
		return
	}
	enabled := func(obj map[string]any) string {
		if obj == nil {
			return "未设置"
		}
		if obj[gameStatusField] == true {
			return "启用"
		}
		return "禁用"
	}
	d.writeChange(path+"状态", enabled(old), enabled(current))
	for _, field := range []struct{ key, label string }{
		{"image", "图片"},
		{"category_code", "分类编码"},
		{"provider_code", "供应商编码"},
		{"channel_code", "渠道编码"},
		{sectionGameCodeField, "游戏编码"},
	} {
		d.compareField(path, old, current, field.key, field.label)
	}
}

// compareSection 按语言、游戏编码和活动 ID 比较组件内容。
func (d *gameLayoutDiff) compareSection(path string, before, after map[string]any) {
	d.compareField(path, before, after, sectionTypeField, "组件类型")
	d.compareField(path, before, after, gameStatusField, "状态")
	d.compareField(path, before, after, sectionSortField, "排序号")
	old := gameObject(gameField(before, sectionNameField))
	current := gameObject(gameField(after, sectionNameField))
	for _, locale := range sortedGameKeys(old, current) {
		d.writeChange(path+"的名称（"+locale+"）", gameScalar(old[locale]), gameScalar(current[locale]))
	}
	d.compareItems(path+"的配置", "", before["config"], after["config"], d.compareConfig)
	d.compareItems(path+"的游戏", sectionGameCodeField, before["games"], after["games"], func(name string, previous, updated map[string]any) {
		d.compareField(name, previous, updated, sectionSortField, "排序号")
		d.compareField(name, previous, updated, "name", "名称")
		d.compareField(name, previous, updated, "image", "图片")
		d.text.WriteString(describeGameRegions(d.actor, name, previous, updated))
	})
	d.compareItems(path+"的活动", "activity_id", before["activities"], after["activities"], func(name string, previous, updated map[string]any) {
		d.compareField(name, previous, updated, sectionSortField, "排序号")
	})
}

// describeGameSections 按组件编码匹配版面快照。
func describeGameSections(actor, target string, before, after any) string {
	d := gameLayoutDiff{actor: actor}
	d.compareItems(target, "section_code", before, after, d.compareSection)
	return d.text.String()
}

// describeGameNestedField 标记已处理的复合字段，即使仅顺序变化也不回退到 JSON 文案。
func describeGameNestedField(targetType, field, actor, target string, before, after any) (string, bool) {
	switch {
	case targetType == gameProviderTarget && field == gameSettingsField:
		return describeGameRegions(actor, target, gameObject(before), gameObject(after)), true
	case targetType == gameLayoutTarget && field == gameSectionsField:
		return describeGameSections(actor, target, before, after), true
	default:
		return "", false
	}
}
