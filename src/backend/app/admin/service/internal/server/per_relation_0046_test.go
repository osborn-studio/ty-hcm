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
