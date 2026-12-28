// 正式变更用工类型的权限独立于入职、转正和调动。
package server_test

import (
	"crypto/rand"
	"testing"
)

const relationChange46 = "enterprise-personnel/relations/create"

// TestPER0046FormalGate 已经核准正式配置，也不能用配置权限发起用工类型变更。
func TestPER0046FormalGate(t *testing.T) {
	x := startFormal0037(t)
	q := object{"requestId": rand.Text(), "objectId": "a", "employmentNo": "formal-job", "expectedVersion": "1", "effectiveOn": x.day, "reason": "调整实际工作安排", "relation": "FULL_TIME", "occupy": true}
	x.reader.call(t, relationChange46, q, 403)
	db := x.db.Client
	if db.HcmPerEmployment.Query().ExistX(x.ctx) || db.HcmPerDocket.Query().ExistX(x.ctx) || db.HcmPerSeat.Query().ExistX(x.ctx) {
		t.Fatal("无权限仍登记了用工变更")
	}
}

// TestPER0046FormalHandlers 只有转全职经办权也可独立发起，不能提示经办人和终审人重合。
func TestPER0046FormalHandlers(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: moveCatalog7})
	perDirect(t, x.fixture, float64(x.maker.User.UserID), "relation_change")
	perDirect(t, x.fixture, x.account, "term_approve")
	draft := x.routeConfig11(t, "term", routeSteps11(""))
	draft.Draft.From = x.today0037()
	pending, err := x.maker.ConfigurePolicy(t.Context(), draft)
	ensure(t, err)
	// 有独立经办和审批人，但只有一位审批人，仍应提示缺少替补。
	result, err := x.checkerHR.ConfigurePolicy(t.Context(), policyDecision11(t, x.approvalEnv, pending.ID, 0))
	ensure(t, err)
	requireWarnings11(t, result, `[{"code":"PER_POLICY_NO_BACKUP","step":1}]`)
}
