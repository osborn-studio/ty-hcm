// 居民身份证尾位规范化只适用于境内居民证件，其他类型按各自的号码规则办理。
package per

import (
	"slices"
	"strings"
)

// maskMarks 遮住号码时常用的符号，出现在新号码里说明抄的是遮住后的样子。
const maskMarks = "*＊•●"

// otherDocuments 居民身份证以外可选的证件类型，和入职填写页一致。
var otherDocuments = []string{"PASSPORT", "OTHER"}

// OtherDocument 是否为可选的护照或其他证件。居民身份证另有位数、日期和校验码规则。
func OtherDocument(kind string) bool {
	return slices.Contains(otherDocuments, kind)
}

// EntryDocumentAllowed 本人填写、HR 代录和在职名单共用。护照和其他证件按需求只查长度和字符，真假由 HR 对照照片核验。
func EntryDocumentAllowed(kind, number string) bool {
	return OtherDocument(kind) && PlainDocument(kind, number)
}

// PlainDocument 居民身份证以外的号码按通用文本长度校验，也不接受遮住后的样子。
func PlainDocument(kind, number string) bool {
	_, err := BusinessKey(number)
	return kind != "" && kind != "CN_ID" && err == nil && len(number) <= 64 && !strings.ContainsAny(number, maskMarks)
}

// ResidentLetter 只识别居民身份证的校验字母，不把护照末尾或其他位置的小写字母当作校验位。
func ResidentLetter[T ~[]byte | ~string](kind string, number T) bool {
	if kind != "CN_ID" || len(number) != 18 || number[17] != 'X' && number[17] != 'x' {
		return false
	}
	for i := 0; i < 17; i++ {
		if number[i] < '0' || number[i] > '9' {
			return false
		}
	}
	return true
}

// DocumentKind 名单里写的证件类型对应的受控类别，页面上没有的写法返回空。
func DocumentKind(name string) string {
	return map[string]string{"身份证": "ID", "居民身份证": "ID", "护照": "PASSPORT", "其他": "OTHER"}[name]
}

// DocumentNumber 正式保存、识别比对与本人填写使用相同的规范化。
func DocumentNumber(kind, number string) string {
	if ResidentLetter(kind, number) && number[17] == 'x' {
		return number[:17] + "X"
	}
	return number
}
