// 配置核对有资格的步骤候选，具体原单仍必须有真实经办人。
package policy

import (
	"testing"
	"time"
)

// TestPER0011StepEligibility 无原单时仅核人员规则资格，单据审批和经办回避照常生效。
func TestPER0011StepEligibility(t *testing.T) {
	now := time.Now().UTC()
	q, g := sample(now), allowed(now)
	q.Action, q.Menu, q.Maker, q.State = "approve", "personnel", "", "PENDING"
	g.Action, g.Menu, g.State = q.Action, q.Menu, []string{q.State}
	if !QualifiesStep(q, []Grant{g}) || Allows(q, []Grant{g}) {
		t.Fatal("规则资格与单据授权未区分")
	}
	// 显式拒绝或同一步字段不完整仍不能成为候选。
	deny := g
	deny.Deny = true
	if QualifiesStep(q, []Grant{g, deny}) || QualifiesStep(q, nil) {
		t.Fatal("拒绝优先或无授权失效")
	}
	q.Maker = q.Actor
	if QualifiesStep(q, []Grant{g}) || Allows(q, []Grant{g}) {
		t.Fatal("有实际经办人时仍按未分派规则处理")
	}
}
