// 预约改隶后的个人范围必须仍有生效交集，授权时刻与业务日期分别核验。
package allocation

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"go-wind-admin/app/admin/service/internal/orgclock"
)

// pendingMove 建立真实的明日改隶版本，调整测试核验时点到改隶前一秒。
func (f *editorFixture) pendingMove(tx *ent.Tx) time.Time {
	f.t.Helper()
	f.editorHistory(tx)
	current := tx.HcmOrgVersion.Query().Where(hcmorgversion.ApprovalID("move")).OnlyX(f.ctx)
	day := current.ValidFrom.AddDate(0, 0, 1)
	change, err := orgclock.Start(day.Format(time.DateOnly), "Asia/Shanghai")
	if err != nil {
		f.t.Fatal(err)
	}
	// 预约门店转回集团直营，角色上限覆盖调动前后。
	tx.HcmOrgVersion.UpdateOneID(current.ID).SetValidUntil(day).ExecX(f.ctx)
	row := f.editorNode(tx, 2, "STORE", day).SetParentID(1).SetApprovalID("return").SaveX(f.ctx)
	tx.HcmOrgVersion.UpdateOneID(row.ID).ClearAppliedAt().ExecX(f.ctx)
	tx.HcmGrant.Update().SetValidUntil(change.Add(6 * time.Hour)).ExecX(f.ctx)
	f.q.At = change.Add(-time.Second)
	return change
}

// TestOrgStartsAfterMove 授权从调动日才开始时不允许沿用当前上级的授权依据。
func TestOrgStartsAfterMove(t *testing.T) {
	f := prepareEditor(t)
	tx := f.target()
	change := f.pendingMove(tx)
	rows := f.inputs()[1:]
	rows[0].From, rows[0].Until = moment(change), moment(change.Add(time.Hour))
	if _, _, err := ApplyEditor(f.ctx, tx, f.q, rows); err == nil {
		t.Fatal("接受了改隶前无可用时段的预约范围")
	}
}

// TestOrgDateAfterMove 仅业务日从改隶日开始也没有任何生效交集。
func TestOrgDateAfterMove(t *testing.T) {
	f := prepareEditor(t)
	tx := f.target()
	change := f.pendingMove(tx)
	day, err := orgclock.Day(change, "Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	rows := f.inputs()[1:]
	rows[0].Until = moment(change.Add(time.Hour))
	c := rows[0].Choices[0]
	c.DateFrom, c.DateTo = day, day
	if _, _, err = ApplyEditor(f.ctx, tx, f.q, rows); err == nil {
		t.Fatal("接受了业务日从新归属才开始的授权")
	}
}
