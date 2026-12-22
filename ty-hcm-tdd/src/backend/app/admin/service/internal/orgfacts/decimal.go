// 比例和全职当量使用八位小数定点运算，不经浮点或默认舍入。
package orgfacts

import (
	"math/big"
	"regexp"
	"strings"
)

const unit = 100000000                                                      // 八位定点的一
var decimalPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)(\.[0-9]{1,8})?$`) // 不允许指数或额外符号
var currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)                      // 三位币种，实际适用性另核对批准引用

// fixed 只接受非负十进制原文，最多二十位有效数字。
func fixed(s string) (*big.Int, error) {
	if len(s) > 30 || !decimalPattern.MatchString(s) {
		return nil, ErrInvalid
	}
	whole, frac, _ := strings.Cut(s, ".")
	digits := whole + frac
	if len(strings.TrimLeft(digits, "0")) > 20 {
		return nil, ErrInvalid
	}
	// 补足定点尾零不改变原值。
	n, ok := new(big.Int).SetString(digits+strings.Repeat("0", 8-len(frac)), 10)
	if !ok {
		return nil, ErrInvalid
	}
	return n, nil
}
