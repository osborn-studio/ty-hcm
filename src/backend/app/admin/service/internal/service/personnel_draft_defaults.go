// 按当前协议定义区分省略的默认值与明确填写的可选值。
package service

import "google.golang.org/protobuf/reflect/protoreflect"

// draftFields 只接受生成消息的 JSON 名，避免字段别名绕过原文校验。
func draftFields(raw map[string]any, desc protoreflect.MessageDescriptor) bool {
	if raw == nil {
		return false
	}
	for key, value := range raw {
		field := desc.Fields().ByJSONName(key)
		if field == nil || value == nil {
			return false
		}
		// 列表和映射中的默认元素仍占据原位置，只有容器本身可省略。
		if !draftContents(field, value) {
			return false
		}
		if !field.HasPresence() && draftDefault(field, value) {
			delete(raw, key)
		}
	}
	return true
}

// draftContents 保留非空集合的全部键和元素，并逐个核对子消息。
func draftContents(field protoreflect.FieldDescriptor, value any) bool {
	switch {
	case field.IsMap():
		entries, ok := value.(map[string]any)
		for _, v := range entries {
			if !draftElement(field.MapValue(), v) {
				return false
			}
		}
		return ok
	// 空数组可省略，但数组里的每个子对象都要独立核验。
	case field.IsList():
		items, ok := value.([]any)
		for _, v := range items {
			if !draftElement(field, v) {
				return false
			}
		}
		return ok
	}
	return draftElement(field, value)
}

// draftElement 标量仍由原文与协议输出比对，子消息只处理自身字段。
func draftElement(field protoreflect.FieldDescriptor, value any) bool {
	if field.Message() == nil {
		return value != nil
	}
	child, ok := value.(map[string]any)
	return ok && draftFields(child, field.Message())
}

// draftDefault 集合类型已经核验，空映射、空列表与未填写等价。
func draftDefault(field protoreflect.FieldDescriptor, value any) bool {
	switch {
	case field.IsMap():
		return len(value.(map[string]any)) == 0
	case field.IsList():
		return len(value.([]any)) == 0
	}
	return draftScalarDefault(field, value)
}

// draftScalarDefault 按 protobuf 的 JSON 类型核对零值，禁止将数字或布尔文本当成对应标量。
func draftScalarDefault(field protoreflect.FieldDescriptor, value any) bool {
	switch field.Kind() {
	case protoreflect.BoolKind:
		return value == false
	case protoreflect.StringKind, protoreflect.BytesKind:
		return value == ""
	case protoreflect.Int64Kind, protoreflect.Uint64Kind, protoreflect.Sint64Kind, protoreflect.Fixed64Kind, protoreflect.Sfixed64Kind:
		return value == "0"
	case protoreflect.EnumKind:
		zero := field.Enum().Values().ByNumber(0)
		return zero != nil && value == string(zero.Name())
	default:
		return value == float64(0)
	}
}
