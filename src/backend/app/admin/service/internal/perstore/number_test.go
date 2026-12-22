// 号码域格式与规则参数是纯函数校验，任何失败都不返回号码。样本为合成序列，不访问数据库。
package perstore

import (
	"cmp"
	"context"
	"errors"
	"math"
	"strings"
	"testing"
)

// formatCase 描述一个号码格式化场景。
type formatCase struct {
	name   string // 场景名称
	prefix string // 号码前缀
	width  int    // 数字的固定位数
	value  int64  // 序列值
	want   string // 期望号码，拒绝场景留空
}

// ruleCase 描述一个编号规则的参数场景。
type ruleCase struct {
	name   string            // 场景名称
	change func(*NumberRule) // 对合成规则的改动
	valid  bool              // 是否应当通过校验
	series string            // 通过时的规范化序列键，留空表示等于原序列键
}

// sampleRule 返回合成企业序列的已核准编号规则：前缀 P、六位数字。
func sampleRule() NumberRule {
	return NumberRule{TenantID: 1, PolicyID: 81, Series: "permanent", Prefix: "P", Width: 6}
}

// TestPERMatchNumberFormat 序列值格式化为前缀加固定位数数字，前导零保留。
func TestPERMatchNumberFormat(t *testing.T) {
	cases := []formatCase{
		{name: "七补足六位", prefix: "P", width: 6, value: 7, want: "P000007"},
		{name: "首位", prefix: "P", width: 6, value: 1, want: "P000001"},
		{name: "末位不补零", prefix: "P", width: 6, value: 999999, want: "P999999"},
		{name: "空前缀保留前导零", prefix: "", width: 4, value: 7, want: "0007"},
		{name: "一位", prefix: "P", width: 1, value: 5, want: "P5"},
		{name: "十九位", prefix: "", width: 19, value: 9223372036854775806, want: "9223372036854775806"},
	}
	for _, tc := range cases {
		// 每个场景独立核对。
		t.Run(tc.name, func(t *testing.T) { checkPERNumber(t, tc) })
	}
}

// TestPERMatchNumberRejected 序列值越界、非正或无法递增时返回空号码。
func TestPERMatchNumberRejected(t *testing.T) {
	cases := []formatCase{
		{name: "位数超出固定宽度", prefix: "P", width: 2, value: 100},
		{name: "序列值为零", prefix: "P", width: 6, value: 0},
		{name: "序列值为负", prefix: "P", width: 6, value: -1},
		{name: "后继值溢出 int64", prefix: "", width: 19, value: math.MaxInt64},
	}
	for _, tc := range cases {
		// 越界场景必须返回空号码和固定位数溢出错误。
		t.Run(tc.name, func(t *testing.T) { checkPERNumberRejected(t, tc) })
	}
}

// checkPERNumber 核对格式化结果与期望号码一致。
func checkPERNumber(t *testing.T, tc formatCase) {
	t.Helper()
	got, err := formatNumber(NumberRule{Prefix: tc.prefix, Width: tc.width}, tc.value)
	if err != nil || got != tc.want {
		t.Fatalf("期望 %s，实际 %q（错误 %v）", tc.want, got, err)
	}
}

// checkPERNumberRejected 核对越界场景返回空号码和固定位数溢出错误。
func checkPERNumberRejected(t *testing.T, tc formatCase) {
	t.Helper()
	got, err := formatNumber(NumberRule{Prefix: tc.prefix, Width: tc.width}, tc.value)
	if got != "" || !errors.Is(err, ErrNumberOverflow) {
		t.Fatalf("期望空号码和 %v，实际 %q（错误 %v）", ErrNumberOverflow, got, err)
	}
}

// TestPERMatchNumberLength 号码最多 64 个字符，前缀过长时规则校验和格式化都不产生号码。
func TestPERMatchNumberLength(t *testing.T) {
	fits, long := sampleRule(), sampleRule()
	fits.Prefix, long.Prefix = strings.Repeat("A", 58), strings.Repeat("A", 59)
	if _, err := checkNumberRule(fits); err != nil {
		t.Fatalf("64 字符的号码格式应有效，实际 %v", err)
	}
	if got, err := formatNumber(fits, 1); err != nil || len(got) != 64 {
		t.Fatalf("期望 64 字符号码，实际 %q（错误 %v）", got, err)
	}
	// 65 字符超出业务键上限，规则校验和直接格式化都不得产生号码。
	if _, err := checkNumberRule(long); !errors.Is(err, ErrNumberRule) {
		t.Fatalf("期望 %v，实际 %v", ErrNumberRule, err)
	}
	if got, err := formatNumber(long, 1); got != "" || !errors.Is(err, ErrNumberOverflow) {
		t.Fatalf("期望空号码，实际 %q（错误 %v）", got, err)
	}
}

// TestPERMatchRuleSeries 序列键按业务口径校验，不合格时拒绝，首尾空白按业务口径规范化。
func TestPERMatchRuleSeries(t *testing.T) {
	cases := []ruleCase{
		{name: "规范序列键", change: func(*NumberRule) {}, valid: true},
		{name: "带连字符的历史键", change: func(r *NumberRule) { r.Series = "LEGACY-2026" }, valid: true},
		{name: "首尾空白规范化", change: func(r *NumberRule) { r.Series = " permanent " }, valid: true, series: "permanent"},
		{name: "空序列键", change: func(r *NumberRule) { r.Series = "" }},
		{name: "只有空白", change: func(r *NumberRule) { r.Series = "   " }},
		// 规范化不得吞掉非法字符。
		{name: "含控制字符", change: func(r *NumberRule) { r.Series = "per\x01manent" }},
		{name: "超过 64 字符", change: func(r *NumberRule) { r.Series = strings.Repeat("a", 65) }},
		{name: "形如数字指数", change: func(r *NumberRule) { r.Series = "1E5" }},
		{name: "非法 UTF-8", change: func(r *NumberRule) { r.Series = "per\xff" }},
	}
	runPERRule(t, cases)
}

// TestPERMatchRulePrefix 前缀可空，否则只允许 ASCII 大写字母。
func TestPERMatchRulePrefix(t *testing.T) {
	cases := []ruleCase{
		{name: "空前缀", change: func(r *NumberRule) { r.Prefix = "" }, valid: true},
		{name: "单个大写字母", change: func(r *NumberRule) { r.Prefix = "P" }, valid: true},
		{name: "多个大写字母", change: func(r *NumberRule) { r.Prefix = "PERM" }, valid: true},
		{name: "小写字母", change: func(r *NumberRule) { r.Prefix = "p" }},
		{name: "含数字", change: func(r *NumberRule) { r.Prefix = "P1" }},
		{name: "含连字符", change: func(r *NumberRule) { r.Prefix = "P-" }},
		{name: "前导空格", change: func(r *NumberRule) { r.Prefix = " P" }},
		{name: "尾随空格", change: func(r *NumberRule) { r.Prefix = "P " }},
		// 前缀按批准的字符集校验。
		{name: "带音标字母", change: func(r *NumberRule) { r.Prefix = "PÉ" }},
		{name: "全角字母", change: func(r *NumberRule) { r.Prefix = "Ｐ" }},
	}
	runPERRule(t, cases)
}

// TestPERMatchRuleWidth 固定位数限定在 1 到 19。
func TestPERMatchRuleWidth(t *testing.T) {
	cases := []ruleCase{
		{name: "一位", change: func(r *NumberRule) { r.Width = 1 }, valid: true},
		{name: "十九位", change: func(r *NumberRule) { r.Width = 19 }, valid: true},
		{name: "零位", change: func(r *NumberRule) { r.Width = 0 }},
		{name: "负数", change: func(r *NumberRule) { r.Width = -1 }},
		{name: "二十位", change: func(r *NumberRule) { r.Width = 20 }},
	}
	runPERRule(t, cases)
}

// TestPERMatchRuleIdentity 企业和核准规则必须是正数标识。
func TestPERMatchRuleIdentity(t *testing.T) {
	cases := []ruleCase{
		{name: "企业与规则为正", change: func(*NumberRule) {}, valid: true},
		{name: "企业为零", change: func(r *NumberRule) { r.TenantID = 0 }},
		{name: "企业为负", change: func(r *NumberRule) { r.TenantID = -1 }},
		{name: "规则为零", change: func(r *NumberRule) { r.PolicyID = 0 }},
		{name: "规则为负", change: func(r *NumberRule) { r.PolicyID = -81 }},
	}
	runPERRule(t, cases)
}

// runPERRule 逐个场景校验编号规则参数。
func runPERRule(t *testing.T, cases []ruleCase) {
	t.Helper()
	for _, tc := range cases {
		// 每次基于合成规则独立改动。
		t.Run(tc.name, func(t *testing.T) { checkPERRule(t, tc) })
	}
}

// checkPERRule 核对规则校验结论：拒绝时只有规则无效错误，通过时返回规范化序列键。
func checkPERRule(t *testing.T, tc ruleCase) {
	t.Helper()
	rule := sampleRule()
	tc.change(&rule)
	series, err := checkNumberRule(rule)
	// 应当拒绝的场景不得给出序列键。
	if !tc.valid {
		if series != "" || !errors.Is(err, ErrNumberRule) {
			t.Fatalf("期望 %v，实际序列键 %q（错误 %v）", ErrNumberRule, series, err)
		}
		return
	}
	// 通过的场景返回规范化序列键，未指定期望时即原序列键。
	if want := cmp.Or(tc.series, rule.Series); err != nil || series != want {
		t.Fatalf("期望序列键 %q，实际 %q（错误 %v）", want, series, err)
	}
}

// TestPERMatchNextNumberNeedsTransaction 取号必须在调用方事务内执行；规则不合格时不触碰事务，失败不返回号码。
func TestPERMatchNextNumberNeedsTransaction(t *testing.T) {
	broken := sampleRule()
	broken.Width = 0
	// 合格规则缺少事务时只能报错，不得凭空返回号码。
	if got, err := NextNumber(context.Background(), nil, sampleRule()); got != "" || !errors.Is(err, ErrNoTransaction) {
		t.Fatalf("期望空号码和 %v，实际 %q（错误 %v）", ErrNoTransaction, got, err)
	}
	// 规则不合格先于事务检查，传入空事务也不得 panic。
	if got, err := NextNumber(context.Background(), nil, broken); got != "" || !errors.Is(err, ErrNumberRule) {
		t.Fatalf("期望空号码和 %v，实际 %q（错误 %v）", ErrNumberRule, got, err)
	}
}
