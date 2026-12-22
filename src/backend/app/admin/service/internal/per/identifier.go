// 人事业务标识由来源文本读取，不能按数值格式改写。
package per

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// exponentKey 仅拦截完整的数字指数表达式，不误拒带 E 的字母编号。
var exponentKey = regexp.MustCompile(`^[+-]?([0-9]+(\.[0-9]*)?|\.[0-9]+)[Ee][+-]?[0-9]+$`)

// BusinessKey 按业务口径去掉首尾空白，保留编号的原始大小写和前导零。
func BusinessKey(raw string) (string, error) {
	// 先检查原输入，避免控制字符被裁掉后伪装成已映射编号。
	if !utf8.ValidString(raw) || strings.IndexFunc(raw, unicode.IsControl) >= 0 {
		return "", orgfacts.ErrInvalid
	}
	key := strings.TrimSpace(raw)
	// 超限来源须交人工映射，绝不截断原始值。
	if key == "" || utf8.RuneCountInString(key) > 64 || exponentKey.MatchString(key) {
		return "", orgfacts.ErrInvalid
	}
	return key, nil
}

// PlatformID 平台关系引用使用完整的正 uint32 区间。
func PlatformID(raw string) (uint32, error) {
	n, err := positiveID(raw, 32)
	return uint32(n), err
}

// RecordID 正 bigint 只有 63 个有效数值位，不经浮点。
func RecordID(raw string) (int64, error) {
	n, err := positiveID(raw, 63)
	return int64(n), err
}

// positiveID 仅解析指定宽度的无符号十进制输入，拒绝零值和符号。
func positiveID(raw string, bits int) (uint64, error) {
	n, err := strconv.ParseUint(raw, 10, bits)
	// ParseUint 溢出时返回上界，失败必须显式清零。
	if err != nil || n == 0 {
		return 0, orgfacts.ErrInvalid
	}
	return n, nil
}
