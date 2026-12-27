// 读回只准原命令域。权限失效和改期预约都要在锁内重读。
package migrations

import (
	"context"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPER0011PolicyRecheck 按原号重新核权，已核准后仍能读回本账号的受理。
func TestPER0011PolicyRecheck(t *testing.T) {
	o := setup11(t)
	a := o.draft11(t, template11(1))
	checkOK(t, o.decide11(t, 2, a))
	tx, err := o.client.Tx(o.ctx)
	checkOK(t, err)
	s := person11(2)
	s.Permit = func(_ context.Context, _ *ent.Tx, g perstore.PolicyGrant) bool {
		return g.Action == per.ConfigConfirm && g.Actor == "B" && g.Maker == "A"
	}
	// 先有权回读，再撤权。旧回执不能成为权限凭证。
	checkOK(t, s.CheckDecision(o.ctx, tx, a))
	s.Permit = loadOnly11
	err = s.CheckDecision(o.ctx, tx, a)
	checkOK(t, tx.Rollback())
	if err == nil {
		t.Fatal("已撤销核对权限仍可回读")
	}
}

// TestPER0011AppointmentAfterDraft 起草后发生的改期不能靠没有正式档案绕过锁前预约检查。
func TestPER0011AppointmentAfterDraft(t *testing.T) {
	o := setup11(t)
	seed0004Memberships(t, o.db)
	d := o.draft11(t, lock11(1, "2028-01-01"))
	mustExec(t, o.db, strings.Replace(docket0004Insert, "'company',11", "'company-a',12", 1))
	tx, err := o.client.Tx(o.ctx)
	checkOK(t, err)
	s := person11(2)
	// 已登记但尚未建档也必须检查。
	s.Impact = directory.PolicyDependencies(o.ctx, tx, 1)
	_, err = s.Decide(o.ctx, tx, d)
	checkOK(t, tx.Rollback())
	if err == nil {
		t.Fatal("未建档预约未被复核")
	}
	requireRollbackRows9(t, o.db, `SELECT state='REQUESTED' FROM hcm_per_policy WHERE id=$1`, d.ID)
}

// TestPER0011MissingImpact 核准会影响预约的版本时，漏接核对入口本身就是拒绝原因。
func TestPER0011MissingImpact(t *testing.T) {
	o := setup11(t)
	d := o.draft11(t, lock11(1, "2028-01-01"))
	tx, err := o.client.Tx(o.ctx)
	checkOK(t, err)
	s := person11(2)
	s.Impact = nil
	_, err = s.Decide(o.ctx, tx, d)
	checkOK(t, tx.Rollback())
	if err == nil {
		t.Fatal("未核依赖即签发锁期")
	}
}
