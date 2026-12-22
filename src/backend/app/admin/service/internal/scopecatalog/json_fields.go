// JSON 重复字段检测，避免解码器以后值覆盖前值的歧义。
package scopecatalog

import (
	"bytes"
	"encoding/json"
	"unicode/utf8"
)

// ValidDocument 核准目录和模板共同拒绝重复键、损坏字符和尾随内容。
func ValidDocument(raw []byte) bool {
	return utf8.Valid(raw) && json.Valid(raw) && rejectDuplicateFields(raw) == nil
}

// rejectDuplicateFields 递归检查数组、对象及其嵌套值的字段唯一性。
func rejectDuplicateFields(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	// 任一节点非法或重复都拒绝整个文件。
	if err := scanJSONValue(decoder); err != nil {
		return ErrInvalid
	}
	return nil
}

// scanJSONValue 消费一个 JSON 值，并进入数组或对象检查子节点。
func scanJSONValue(decoder *json.Decoder) error {
	token, err := decoder.Token()
	if err != nil {
		return ErrInvalid
	}
	delim, ok := token.(json.Delim)
	// 标量没有字段名，无需继续递归。
	if !ok {
		return nil
	}
	// 只递归合法的起始分隔符。
	switch delim {
	case '{':
		return scanJSONObject(decoder)
	case '[':
		return scanJSONArray(decoder)
	default:
		return ErrInvalid
	}
}

// scanJSONObject 在同一对象内拒绝重复字段名。
func scanJSONObject(decoder *json.Decoder) error {
	seen := make(map[string]bool)
	// 依次消费字段名和对应值，不使用覆盖式 map 解码。
	for decoder.More() {
		token, err := decoder.Token()
		key, ok := token.(string)
		if err != nil || !ok || seen[key] {
			return ErrInvalid
		}
		seen[key] = true
		if err = scanJSONValue(decoder); err != nil {
			return err
		}
	}
	return scanJSONEnd(decoder)
}

// scanJSONArray 递归检查数组内的每一个值。
func scanJSONArray(decoder *json.Decoder) error {
	// 数组元素无字段名，直接检查嵌套值。
	for decoder.More() {
		if err := scanJSONValue(decoder); err != nil {
			return err
		}
	}
	return scanJSONEnd(decoder)
}

// scanJSONEnd 消费并确认容器结束标记。
func scanJSONEnd(decoder *json.Decoder) error {
	_, err := decoder.Token()
	if err != nil {
		return ErrInvalid
	}
	return nil
}
