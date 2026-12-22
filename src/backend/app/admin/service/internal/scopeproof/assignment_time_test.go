// 只读回读以当前分配为准，不依赖到时刷新平台预约状态的后台任务。
package scopeproof

import (
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/memberwrite"
	"testing"
	"time"
)

// TestScheduledProof 核准预约在开始时刻生效，截止时刻失效。
func TestScheduledProof(t *testing.T) {
	f := setup(t)
	f.catalog("v1")
	g := f.grant(f.role)
	tx, err := f.db.Tx(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup.Finish(tx.Rollback)
	in := f.scheduledInput(g)
	if _, err = memberwrite.Apply(f.ctx, tx, in); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	f.expect(0)
	// 不修改数据，只推进查询时钟。
	f.key.At = in.From
	f.expect(1)
	f.key.At = in.Until
	f.expect(0)
}

// scheduledInput 同一预约的业务日覆盖整个实际时间窗。
func (f *fixture) scheduledInput(grant int64) memberwrite.Input {
	k := f.key
	return memberwrite.Input{TenantID: int64(k.TenantID), BookID: f.book, RoleID: int64(f.role), MembershipID: int64(k.MembershipID),
		BindingID: f.bind, ActorID: 7, At: k.At, From: k.At.Add(time.Hour), Until: k.At.Add(2 * time.Hour), Reason: "合成预约",
		Scopes: []memberwrite.Scope{{GrantID: grant, Kind: "STORE", Key: "st1", Group: "w1", Source: "v1", DateFrom: k.At, DateTo: k.At.AddDate(0, 0, 1)}}}
}
