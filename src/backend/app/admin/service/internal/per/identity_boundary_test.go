// 人事外部编号按原始字符核准，平台引用按数据库类型校验。
package per_test

import (
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/per"
)

// TestPERValuesIDKey 文本编号不丢前导零，使用字符数而非 UTF-8 字节数。
func TestPERValuesIDKey(t *testing.T) {
	edge := strings.Repeat("组", 63) + "𠀀"
	// 普通带 E 的文本不是科学计数；首尾空白按业务口径去除。
	for raw, want := range map[string]string{"0007": "0007", "　0007 ": "0007", edge: edge, "T1E8": "T1E8", "A B": "A B"} {
		got, err := per.BusinessKey(raw)
		if got != want || err != nil {
			t.Errorf("编号 %q 回读 %q，错误 %v", raw, got, err)
		}
	}
}

// TestPERValuesIDInvalidKey 拒绝截断、隐形控制字符及被电子表格改写的编号。
func TestPERValuesIDInvalidKey(t *testing.T) {
	broken := []string{
		"", " 　", "\t0007", "A\u0000Z", "A\u0085B", "No\r", "\xff", strings.Repeat("人", 65),
		"1e9", " 1.00E+12 ", "-.3e-14", "7.E02",
	}
	// 即使控制字符恰好位于边缘，也不能通过裁剪绕过检查。
	for _, raw := range broken {
		key, err := per.BusinessKey(raw)
		if key != "" || err != orgfacts.ErrInvalid {
			t.Errorf("错误源键 %q 得到 %q 和 %v", raw, key, err)
		}
	}
}

// TestPERValuesIDPlatform 平台主键仅用正 uint32，不能先做带符号 32 位转换。
func TestPERValuesIDPlatform(t *testing.T) {
	for input, want := range map[string]uint32{"1": 1, "2147483648": 2147483648, "4294967295": 4294967295} {
		id, err := per.PlatformID(input)
		if err != nil || id != want {
			t.Errorf("平台号 %q，返回 %d 和 %v", input, id, err)
		}
	}
	// 拒绝零、溢出和非十进制表达，错误不返回截断后的数字。
	for _, input := range []string{"", "0", "-1", "+7", " 7", "7 ", "4e1", "7.0", "4294967296", "壹"} {
		id, err := per.PlatformID(input)
		if id != 0 || err != orgfacts.ErrInvalid {
			t.Errorf("非法平台号 %q，返回 %d 和 %v", input, id, err)
		}
	}
}

// TestPERValuesIDRecord 正 bigint 保持十进制无损，尤其是超过 JavaScript 安全整数时。
func TestPERValuesIDRecord(t *testing.T) {
	for raw, want := range map[string]int64{"1": 1, "9007199254740993": 9007199254740993, "9223372036854775807": 9223372036854775807} {
		id, err := per.RecordID(raw)
		if err != nil || id != want {
			t.Errorf("记录号 %q 返回 %d，错误 %v", raw, id, err)
		}
	}
	// 有符号正数上界及十进制语法都应单独检查。
	for _, raw := range []string{"", "-1", "0", "+1", "1e4", "1.0", "9223372036854775808", "18446744073709551615"} {
		id, err := per.RecordID(raw)
		if id != 0 || err != orgfacts.ErrInvalid {
			t.Errorf("无效记录号 %q 返回 %d 和 %v", raw, id, err)
		}
	}
}
