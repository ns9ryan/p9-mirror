package utils

import (
	"encoding/json"
	"reflect"
	"time"
)

// MustMarshalJSON 将JSONMap序列化为JSON字符串
func MustMarshalJSON(data interface{}) []byte {
	if data == nil {
		return []byte("{}")
	}
	bytes, _ := json.Marshal(data)
	return bytes
}

// MustParseJSON 将JSON字符串解析为JSONMap
func MustParseJSON(data []byte) interface{} {
	var result interface{}
	_ = json.Unmarshal(data, &result)
	if result == nil {
		result = make(map[string]interface{})
	}
	return result
}

// TimeToUnixTimestamp 将 *time.Time 转换为 *int64（Unix时间戳，单位：秒）
// 如果输入为 nil，则返回 nil
func TimeToUnixTimestamp(t *time.Time) *int64 {
	if t == nil {
		return nil
	}
	ts := t.Unix()
	return &ts
}

// JSON 将任意数据序列化为JSON字符串
func JSON(data interface{}) string {
	if data == nil {
		return "{}"
	}
	bytes, _ := json.Marshal(data)
	return string(bytes)
}

func GetI18nNameKey(biz string, key string) string {
	return biz + "." + key + ".name"
}

// SafeGetString safely gets a string value from Source map
func SafeGetString(source map[string]interface{}, key string) string {
	if source == nil {
		return ""
	}
	if val, ok := source[key]; ok && val != nil {
		if str, ok := val.(string); ok {
			return str
		}
	}
	return ""
}

// SafeGetInt safely gets an int value from Source map
func SafeGetInt(source map[string]interface{}, key string) int {
	if source == nil {
		return 0
	}
	if val, ok := source[key]; ok && val != nil {
		if intVal, ok := val.(int); ok {
			return intVal
		}
	}
	return 0
}

// SafeGetInt64 safely gets an int64 value from Source map
func SafeGetInt64(source map[string]interface{}, key string) int64 {
	if source == nil {
		return 0
	}
	if val, ok := source[key]; ok && val != nil {
		if intVal, ok := val.(int64); ok {
			return intVal
		}
	}
	return 0
}

// 字符串数组去重，返回去重后的数组
func UniqueStringList(strList []string) []string {
	uniqueMap := make(map[string]struct{})
	for _, str := range strList {
		uniqueMap[str] = struct{}{}
	}
	uniqueList := make([]string, 0, len(uniqueMap))
	for str := range uniqueMap {
		uniqueList = append(uniqueList, str)
	}
	return uniqueList
}

// ObjectEqual 比较两个对象是否相等，忽略字段顺序
// 示例: ObjectEqual({"channel":1,"code":"VD","id":1}, {"id":1,"code":"VD","channel":1}) => true
// 注意：此函数会将对象转换为JSON格式后进行深度比较，因此不会比较unexported字段
func ObjectEqual(a, b interface{}) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}

	// 将两个对象转换为map[string]interface{}
	mapA := toMap(a)
	mapB := toMap(b)

	// 递归比较两个map
	return deepEqualMap(mapA, mapB)
}

// toMap 将任意对象转换为map[string]interface{}
func toMap(data interface{}) map[string]interface{} {
	if data == nil {
		return make(map[string]interface{})
	}

	// 如果已经是map，直接返回
	if m, ok := data.(map[string]interface{}); ok {
		return m
	}

	// 先转为JSON，再反序列化为map
	jsonBytes, err := json.Marshal(data)
	if err != nil {
		return make(map[string]interface{})
	}

	var result map[string]interface{}
	err = json.Unmarshal(jsonBytes, &result)
	if err != nil {
		return make(map[string]interface{})
	}

	return result
}

// deepEqualMap 递归比较两个map是否深度相等
func deepEqualMap(a, b map[string]interface{}) bool {
	// 检查key的数量是否相同
	if len(a) != len(b) {
		return false
	}

	// 逐个比较键值对
	for key, valA := range a {
		valB, exists := b[key]
		if !exists {
			return false
		}

		// 比较值
		if !deepEqual(valA, valB) {
			return false
		}
	}

	return true
}

// deepEqual 递归比较两个值是否相等
func deepEqual(a, b interface{}) bool {
	// 处理nil情况
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}

	// 处理map类型
	mapA, okA := a.(map[string]interface{})
	mapB, okB := b.(map[string]interface{})
	if okA && okB {
		return deepEqualMap(mapA, mapB)
	}
	if okA || okB {
		return false
	}

	// 处理数组类型
	arrA, okA := a.([]interface{})
	arrB, okB := b.([]interface{})
	if okA && okB {
		if len(arrA) != len(arrB) {
			return false
		}
		for i := range arrA {
			if !deepEqual(arrA[i], arrB[i]) {
				return false
			}
		}
		return true
	}
	if okA || okB {
		return false
	}

	// 处理基本类型：使用==直接比较
	// 注意：JSON数字可能是float64类型，需要特殊处理
	if floatA, okA := a.(float64); okA {
		if floatB, okB := b.(float64); okB {
			return floatA == floatB
		}
	}

	// 其他类型直接用==比较
	return a == b
}

// ToString 将任意对象转换为字符串
func ToString(data interface{}) string {
	if data == nil {
		return ""
	}
	bytes, err := json.Marshal(data)
	if err != nil {
		return ""
	}
	return string(bytes)
}

func EqualJSON(a, b interface{}) bool {
	var objA, objB interface{}
	bytesA, _ := json.Marshal(a)
	bytesB, _ := json.Marshal(b)
	_ = json.Unmarshal(bytesA, &objA)
	_ = json.Unmarshal(bytesB, &objB)
	return objA != nil && objB != nil && reflect.DeepEqual(objA, objB)
}
