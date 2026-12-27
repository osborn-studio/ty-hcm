// 单店矩阵可缩窄任何查看权，另开某格也不扩大其他动作与办理主体。
package per_test

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/policy"
)

// TestPER0012OptionalLimits 临时开放店长读取仍受原件、本人、拒绝、完整授权和只读限制。
func TestPER0012OptionalLimits(t *testing.T) {
	m := per.InitialFieldMatrix()
	m["storeView"]["bank.photo"] = "read"
	c := sample12("storeView", "bank.photo", false)
	c.checkVersion12(t, m, true)
	c.checkVersion12(t, nil, false)
	if c.access.Allows(c.req, []policy.Grant{c.grant}) {
		t.Fatal("无版放开原件")
	}
	// 拒绝命中、普通读替代原件、本人及写入各自单独失败。
	deny := c.grant
	deny.Deny = true
	if c.access.AllowsVersion(c.req, []policy.Grant{c.grant, deny}, m) {
		t.Fatal("明确拒绝未生效")
	}
	c.grant.Fields["bank.photo"] = []string{"read"}
	c.checkVersion12(t, m, false)
	c = sample12("storeView", "bank.photo", false)
	c.req.Actor = c.access.Subject
	c.checkVersion12(t, m, false)
	sample12("storeView", "bank.photo", true).checkVersion12(t, m, false)
}

// TestPER0012OptionalHistory 历史金额额外要求本店当前工资同样可见，且两项必须来自同一份授权。
func TestPER0012OptionalHistory(t *testing.T) {
	c := sample12("storeView", "history.salary", false)
	m := per.InitialFieldMatrix()
	m["storeView"]["history.salary"] = "read"
	c.checkVersion12(t, m, false)
	m["storeView"]["salary"] = "read"
	c.checkVersion12(t, m, true)
	// 同一动作不可拆成两份互补授权。
	a, b := c.grant, c.grant
	a.Fields = map[string][]string{"salary": {"read"}}
	b.Fields = map[string][]string{"history.salary": {"read"}}
	if c.access.AllowsVersion(c.req, []policy.Grant{a, b}, m) {
		t.Fatal("工资授权拼接")
	}
}
