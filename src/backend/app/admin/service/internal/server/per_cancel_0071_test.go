// 待生效兼岗先取消再换日重办，原单的席位与新单分开核对。
package server_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
)

// TestPER0071CancelAndRefile 双人取消返回一次真实新增占用，换日期重办使用另一笔实占。
func TestPER0071CancelAndRefile(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{})
	a.post7(t, 4001, true)
	a.assignment7(t, false)
	a.grantRace45(t)
	a.advance7(t, 1)
	before := a.facts49(t)
	q := a.partInput7(true)
	q["effectiveOn"] = a.date7(3)
	old := a.cancelPart71(t, a.send7(t, postChange45, q))
	require.True(t, before == a.facts49(t), "取消改动了原工作或主岗占用")
	// 新申请换为第二天开始，旧号不得再使用。
	a.advance7(t, 2)
	a.reload7()
	q = a.partInput7(true)
	q["effectiveOn"] = a.date7(2)
	a.apply7(t, a.send7(t, postChange45, q))
	now := a.seat44(t, a.segment7("PART_TIME").ID)
	require.NotEqual(t, old, now.ID)
	require.Equal(t, a.date7(2), now.ValidFrom.Format(time.DateOnly))
}

// cancelPart71 首签人不得二签。确认重放后原件仍是同一版，不能多退或恢复执行。
func (a *formalMove7) cancelPart71(t *testing.T, sent object) int64 {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	old := db.HcmPerSeat.Query().Where(u.State("HELD")).OnlyX(ctx)
	waiting := approvalConfirm(t, a.checker, cancel0017(ready, "CANCEL"))
	q := cancel0017(waiting, "CONFIRM_CANCEL")
	a.checker.call(t, approvalPath+"preview", q, 403)
	a.held49(t, true, false)
	// 二签成功后再比较重放前后的席位版本。
	done := approvalConfirm(t, a.officer, q)
	closed := db.HcmPerSeat.GetX(ctx, old.ID)
	require.Equal(t, "RELEASED", closed.State)
	require.Equal(t, done["executionVersion"], a.officer.call(t, approvalPath+"change", q, 200)["executionVersion"])
	require.Equal(t, closed.Version, db.HcmPerSeat.GetX(ctx, old.ID).Version)
	a.officer.call(t, approvalPath+"preview", entryAction(ready, "DISPATCH"), 409)
	return old.ID
}
