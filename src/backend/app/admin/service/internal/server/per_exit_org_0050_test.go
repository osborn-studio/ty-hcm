// 离职追溯到支援开始当天，组织引用按截止消失，主岗编制仍待确认。
package server_test

import (
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0050OrgCut 支援开始前不能追溯，恰好从开始日离职只保留一天接收店引用。
func TestPER0050OrgCut(t *testing.T) {
	a := additionalExit0050(t, "SECONDMENT")
	c := a.delegatedIssue50(t)
	early := c.issueInput50(t)
	early["lastDay"] = a.day.AddDate(0, 0, -2).Format(time.DateOnly)
	a.reader.call(t, issuePath50, early, 409)
	draft := a.reader.call(t, issuePath50, c.issueInput50(t), 200)
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	c.approveSide50(t, sent)
	// 待确认期间原段不动，接收店无独立占用，只有末日仍在使用。
	a.checkOriginal0050(t, "SECONDMENT")
	if err := a.receivingUse50(t, a.day.AddDate(0, 0, -1)); !errors.Is(err, directory.ErrInUse) {
		t.Fatalf("末日缺少支援引用 %v", err)
	}
	ensure(t, a.receivingUse50(t, a.day))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmPerSeat.Query().OnlyX(ctx).State != "USED" || db.HcmPerExitCurrent.Query().OnlyX(ctx).State != "PENDING" {
		t.Fatal("组织引用截止提前释放编制或确认离职")
	}
}

// receivingUse50 在企业锁内调用组织调整的人员检查入口，不绕开预约与在办单。
func (a *transferEnv) receivingUse50(t *testing.T, day time.Time) error {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	row := db.HcmRevision.Query().Where(hcmrevision.FormKey("exit")).OnlyX(ctx)
	actor := issueInput(t, a.approvalEnv, row).actor
	return roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		// 接收门店在当前企业、当前工作下独立检查。
		if _, err := roles.LockPersonnel(ctx, tx, actor, roles.AccountOperation{}); err != nil {
			return err
		}
		return directory.CheckPersonnelChange(ctx, tx, directory.PersonnelChange{Tenant: row.TenantID, Units: []int64{4002}, Day: day.Format(time.DateOnly)})
	}).Err
}
