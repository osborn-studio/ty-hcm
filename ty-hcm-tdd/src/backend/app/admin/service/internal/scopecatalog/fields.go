// 目录字段字符集、长度、对象类型和平台资源限制。
package scopecatalog

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// identifierPattern 限定标识符为 ASCII 字母、数字、横线、下划线和点。
var identifierPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// validIdentifier 核对 1 到 48 个受限 ASCII 字符。
func validIdentifier(value string) bool {
	return len(value) >= 1 && len(value) <= 48 && identifierPattern.MatchString(value)
}

// validText 核对去除首尾空白后非空，并按 Unicode 字符数限制长度。
func validText(value string, limit int) bool {
	return strings.TrimSpace(value) != "" && utf8.RuneCountInString(value) <= limit
}

// validGroup 允许缺省工资组，但拒绝非空纯空白和超长约束。
func validGroup(group string) bool {
	return group == "" || validText(group, 64)
}

// validItemFields 核对事项标识、名称、资源及动作。
func validItemFields(item Item) bool {
	_, err := NormalizeProfile(item.Profile)
	return err == nil && validIdentifier(item.ID) && validText(item.Name, 120) && validIdentifier(item.Resource) &&
		validIdentifier(item.Action) && !platformResource(item.Resource)
}

// validObjectFields 核对对象标识、名称、类型、键、工资组和 SELF 固定键。
func validObjectFields(object Object) bool {
	if object.Kind == "PERSON" && (object.Key != strings.TrimSpace(object.Key) || strings.ContainsRune(object.Key, 0)) {
		return false
	}
	return validIdentifier(object.ID) && validText(object.Name, 120) && validKind(object.Kind) &&
		validText(object.Key, 64) && validGroup(object.Group) && (object.Kind != "SELF" || object.Key == "SELF")
}

// validKind 指定人员与本人分开核对，组织类仍保留原有分类。
func validKind(kind string) bool {
	switch kind {
	case "GROUP", "COMPANY", "DEPARTMENT", "STORE", "PAY_GROUP", "SELF", "PERSON":
		return true
	default:
		return false
	}
}

// platformResource 拒绝平台管理保留词及其大小写、分隔符前缀变体。
func platformResource(resource string) bool {
	upper := strings.ToUpper(resource)
	// 保留词后仅允许的三类标识符分隔符也视为平台资源。
	for _, reserved := range []string{"PLAT", "PLATFORM", "ADMIN", "IAM"} {
		if upper == reserved || strings.HasPrefix(upper, reserved+"-") ||
			strings.HasPrefix(upper, reserved+"_") || strings.HasPrefix(upper, reserved+".") {
			return true
		}
	}
	return false
}
