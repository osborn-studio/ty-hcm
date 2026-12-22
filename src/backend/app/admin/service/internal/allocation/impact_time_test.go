// 同一对象调整业务日或授权期限时，预览需要明确说明差异。
package allocation

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"strings"
	"testing"
	"time"
)

// impactSample 使用同一叶级条件，保留曾授权的独立历史业务日期。
func impactSample() (*operation, *api.AllocationInput) {
	d, in := sample()
	d.view.Assigned = true
	d.view.From, d.view.Until = d.now.Add(-time.Hour), d.now.Add(36*time.Hour)
	it := &d.view.Items[0]
	it.Selected = []string{"A"}
	it.DateFrom, it.DateTo = "2025-09-01", "2025-09-30"
	d.catalog.Items[0].Name = "查排班"
	d.catalog.Items[0].Objects[0].Name = "一店"
	return &operation{decision: *d}, in
}

// previewImpact 经由业务校验和真实响应转换得到复核文本。
func previewImpact(t *testing.T, x *operation, in *api.AllocationInput) *api.AllocationImpact {
	t.Helper()
	// 只核对可成功预览的输入。
	if err := x.prepare(in); err != nil {
		t.Fatal(err)
	}
	return x.impact(in)
}

// checkImpactLine 核对条件仍属于同一个事项、对象及工资组。
func checkImpactLine(t *testing.T, rows []string, want ...string) {
	t.Helper()
	// 不允许拆成多个看似独立的范围。
	if len(rows) != 1 || !strings.HasPrefix(rows[0], "查排班 · 一店 [STORE/s1] · pay") {
		t.Fatal("范围标识错误", rows)
	}
	// 前后每项都需要可独立复核。
	for _, part := range want {
		// 遗漏任一日期都应报告。
		if !strings.Contains(rows[0], part) {
			t.Errorf("条件 %q 未展示 %q", rows[0], part)
		}
	}
}

// TestImpactHistory 仅改业务日期时，旧日历段仍能核对。
func TestImpactHistory(t *testing.T) {
	x, in := impactSample()
	in.Until = moment(x.view.Until)
	in.Choices[0].DateFrom, in.Choices[0].DateTo = "2025-10-01", "2025-10-31"
	out := previewImpact(t, x, in)
	checkImpactLine(t, out.Before, "2025-09-01", "2025-09-30", moment(x.view.From), in.Until)
	checkImpactLine(t, out.After, "2025-10-01", "2025-10-31", "确认时生效", in.Until)
}

// TestImpactUntil 同一业务日范围缩短分配，展示原分配与新分配各自的起止时刻。
func TestImpactUntil(t *testing.T) {
	x, in := impactSample()
	in.Choices[0].DateFrom, in.Choices[0].DateTo = "2025-09-01", "2025-09-30"
	in.From = moment(x.now.Add(2 * time.Hour))
	out := previewImpact(t, x, in)
	checkImpactLine(t, out.Before, moment(x.view.From), moment(x.view.Until))
	checkImpactLine(t, out.After, in.From, in.Until)
}

// TestImpactLimitDeadline 同一上限只改截止时刻，不应带入成员期限或业务日。
func TestImpactLimitDeadline(t *testing.T) {
	x, in := impactSample()
	in.Action, in.UserId = "LIMIT", 0
	out := previewImpact(t, x, in)
	checkImpactLine(t, out.Before, moment(x.view.Items[0].Until))
	checkImpactLine(t, out.After, in.Until)
	// 角色上限本身没有业务日期。
	if strings.Contains(out.Before[0]+out.After[0], "业务日") {
		t.Fatal("上限带入个人业务日")
	}
}

// TestImpactImmediate 留空日期时按账套推导，两次取时相隔一分钟不会使预览变动。
func TestImpactImmediate(t *testing.T) {
	x, in := impactSample()
	x.zone = time.FixedZone("UTC+8", 8*3600)
	first := previewImpact(t, x, in)
	checkImpactLine(t, first.After, "确认时生效", "业务日 2026-01-01 至 2026-01-02")
	// 模拟同一业务日内完成确认。
	y, _ := impactSample()
	y.zone, y.now = x.zone, x.now.Add(time.Minute)
	next := previewImpact(t, y, in)
	if first.After[0] != next.After[0] {
		t.Fatal("取时污染预览摘要")
	}
}
