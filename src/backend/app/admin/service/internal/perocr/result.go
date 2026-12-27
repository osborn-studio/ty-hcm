// 进程的输出不作为授权依据，校验失败的卡号不进入比对。
package perocr

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// parsed 只认明确的质量告警或一个长度受限的单项值。
func parsed(field string, raw []byte) (Result, error) {
	if len(raw) == 1 && raw[0] == '?' {
		return Result{Obscured: true}, nil
	}
	if len(raw) < 2 || raw[0] != '=' || !utf8.Valid(raw[1:]) || utf8.RuneCount(raw[1:]) > 120 {
		return Result{}, errReader
	}
	v := string(raw[1:])
	if strings.ContainsFunc(v, unicode.IsControl) || strings.TrimSpace(v) == "" {
		return Result{}, errReader
	}
	return normalized(field, v), nil
}

// normalized 员工录入仍按原有格式规则，本处只约束识别器的输出。
func normalized(field, v string) Result {
	if field == "ID_TYPE" {
		if v != "居民身份证" {
			return Result{Obscured: true}
		}
		return Result{Text: "ID"}
	}
	// 卡号仅采用完整且通过校验的读数。
	if field == "CARD_NUMBER" {
		v = strings.ReplaceAll(v, " ", "")
		if !validNumber(v) {
			return Result{Obscured: true}
		}
	}
	return Result{Text: v}
}

// validNumber 卡号保留前导零，按十进制 Luhn 校验，不能补猜缺位。
func validNumber(value string) bool {
	if len(value) < 12 || len(value) > 19 {
		return false
	}
	sum := 0
	for i := len(value) - 1; i >= 0; i-- {
		if value[i] < '0' || value[i] > '9' {
			return false
		}
		n := int(value[i] - '0')
		// 从校验位左边开始隔位加倍，超过九时取两位的和。
		if (len(value)-i)%2 == 0 {
			n = (2*n)/10 + (2*n)%10
		}
		sum += n
	}
	return sum != 0 && sum%10 == 0
}
