// 只检验拒绝匹配，不依赖管理目录或成员范围记录。
package scopeproof

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/scopelimit"
)

// TestDenyFilter 拒绝的来源过期也不能静默放开旧对象。
func TestDenyFilter(t *testing.T) {
	d := &ent.HcmGrant{Effect: "DENY", ResourceCode: "schedule", ActionCode: "view",
		Ceiling: []byte(`[{"kind":"STORE","key":"st1","group":"w1","source":"v1"}]`)}
	r, err := denials([]*ent.HcmGrant{d})
	if err != nil {
		t.Fatal(err)
	}
	// 版本变化不能让保留的相同门店绕过拒绝。
	k := scopelimit.Object{Kind: "STORE", Key: "st1", Group: "w1", Source: "v2"}
	if !r.matches(d, k) {
		t.Fatal("权限风险未阻断")
	}
	k.Group = "w2"
	if r.matches(d, k) {
		t.Fatal("不应扩展至另一个工资组")
	}
	checkMixedGroups(t, r, d, k)
}

// checkMixedGroups 检查拒绝只作用于同一事项。
func checkMixedGroups(t *testing.T, r blocked, d *ent.HcmGrant, k scopelimit.Object) {
	// 对无工资组限制的门店允许，命中子集拒绝时无法用整店范围表达，保守隐藏。
	k.Group = ""
	if !r.matches(d, k) {
		t.Fatal("包含已拒绝工资组的整店范围不应放行")
	}
	d.ActionCode = "export"
	if r.matches(d, k) {
		t.Fatal("拒绝查询不应扩大到其他动作")
	}
}

// TestDenyCorrupt 无法解析适用的拒绝上限时，不能默认允许。
func TestDenyCorrupt(t *testing.T) {
	d := &ent.HcmGrant{Effect: "DENY", ResourceCode: "schedule", ActionCode: "view", Ceiling: []byte("{}")}
	if _, err := denials([]*ent.HcmGrant{d}); err == nil {
		t.Fatal("损坏上限未报错")
	}
}
