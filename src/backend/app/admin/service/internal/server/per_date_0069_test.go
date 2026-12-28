// 改期送审不能覆盖已发生的到店事实。
package server_test

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"testing"
)

// TestPER0069Date 交换正式报到和计划改期的排队顺序。
func TestPER0069Date(t *testing.T) {
	t.Run("PlanFirst", func(t *testing.T) { date69(t, false) })
	t.Run("ReportFirst", func(t *testing.T) { date69(t, true) })
}

// date69 同一原单、同一办理人，只有报到可独立成立。
func date69(t *testing.T, reverse bool) {
	f := beginDate41(t, 2)
	q := f.input(1, "plan-69")
	report := f.reportBody42(f.x.firstDay, "实际已到店")
	calls := [2]act69{post69(t, f.reader, datePath41+"submit", q), post69(t, f.reader, arrivalPath42+"report", report)}
	db := f.x.db.Client
	before := db.HcmPerEmployment.Query().CountX(f.x.ctx)
	got := ordered69(t, f.fixture, reverse, calls)
	// 到店登记可按原号回读，独立核对实际行数。
	out := report69(t, f, got, report)
	require.Equal(t, 1, db.HcmPerArrival.Query().Where(hcmperarrival.Kind("REPORT")).CountX(f.x.ctx))
	require.Equal(t, before, db.HcmPerEmployment.Query().CountX(f.x.ctx))
	require.Zero(t, db.HcmPerEmployment.Query().Where(hcmperemployment.RevisionID(f.before.ID)).CountX(f.x.ctx))
	if reverse {
		require.Equal(t, [2]int{409, 200}, got)
		f.reader.call(t, datePath41+"submit", q, 409)
		return
	}
	require.Equal(t, [2]int{200, 409}, got)
	pendingDate69(t, f, q, out)
}

// pendingDate69 有报到的旧计划不能获批，撤回子单后仍可按原报到亲验。
func pendingDate69(t *testing.T, f *dateFlow41, q, report object) {
	child := f.read(t, q)
	require.Equal(t, "PENDING", child["state"])
	item := dateDeskItem41(t, f.x, child)
	f.checker.call(t, approvalPath+"preview", approvalAction(item, "APPROVE"), 409)
	f.inspect42(t, report["arrivalId"].(string), 409)
	approvalConfirm(t, f.reader, approvalAction(item, "WITHDRAW"))
	f.inspect42(t, report["arrivalId"].(string), 200)
}

// report69 改期先到则旧页失效，重读最新版后报到仍须独立保留。
func report69(t *testing.T, f *dateFlow41, got [2]int, q object) object {
	if got[1] == 409 {
		f.arrival42(t, "report", q, 409)
		require.Zero(t, f.x.db.Client.HcmPerArrival.Query().Where(hcmperarrival.Kind("REPORT")).CountX(f.x.ctx))
		fresh := f.reportBody42(f.x.firstDay, "实际已到店")
		require.NotEqual(t, q["expectedVersion"], fresh["expectedVersion"])
		q = fresh
	}
	out := f.arrival42(t, "report", q, 200)
	require.Equal(t, out["arrivalId"], f.arrival42(t, "report", q, 200)["arrivalId"])
	return out
}
