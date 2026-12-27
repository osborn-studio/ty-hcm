// 资料更正和换卡分项授权，持卡人与实际在职人绑定。
package per_test

import (
	"testing"
)

// TestPER0026ProfileActions 只能申请修改相应字段，不能代填持卡人或工资。
func TestPER0026ProfileActions(t *testing.T) {
	for _, v := range []struct {
		action string // 办理动作
		field  string // 叶子项
		want   bool   // 业务预期
	}{
		{"requestIdentity", "identity.number", true}, {"requestIdentity", "identity.kind", true}, {"requestIdentity", "identity.photo", true}, {"requestIdentity", "changeProof", true},
		{"requestIdentity", "bank.number", false}, {"requestIdentity", "phone", false},
		{"requestCard", "bank.name", true}, {"requestCard", "bank.number", true}, {"requestCard", "bank.photo", true},
		{"requestCard", "bank.holder", false}, {"requestCard", "identity.number", false}, {"requestCard", "salary", false},
	} {
		c := sample12(v.action, v.field, true)
		c.req.Flow, c.grant.Flow = "submit", "submit"
		c.req.Node, c.grant.Node = "submit", "submit"
		c.expect(t, v.want)
		// 员工本人即使有同样授权也不能修改。
		c.req.Actor = c.access.Subject
		c.expect(t, false)
	}
}
