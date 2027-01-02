// 居民身份证尾位规范化只适用于境内居民证件，其他类型按各自的号码规则办理。
package per

import (
	"slices"
	"strings"
	"time"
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

// ResidentID 本人填写、HR 代录和新交的在职名单共用。17 位本体码、出生日期和最后一位校验码须一致，末位大小写都认。
func ResidentID(n string) bool {
	if len(n) != 18 || !decimalDigits(n[:17], 17, 17) || n[:6] == "000000" || n[14:17] == "000" {
		return false
	}
	birth, err := time.Parse("20060102", n[6:14])
	if err != nil || birth.Year() == 0 {
		return false
	}
	// 按国家标准的权数算出最后一位。
	sum := 0
	for i, w := range [...]int{7, 9, 10, 5, 8, 4, 2, 1, 6, 3, 7, 9, 10, 5, 8, 4, 2} {
		sum += int(n[i]-'0') * w
	}
	return strings.EqualFold(n[17:], string("10X98765432"[sum%11]))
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

// RosterNumber 新交名单里的号码统一成入职的写法，居民身份证末位的小写 x 改成大写，其他类型不变。
func RosterNumber(kind, number string) string {
	if kind == "ID" {
		kind = "CN_ID"
	}
	return DocumentNumber(kind, number)
}
