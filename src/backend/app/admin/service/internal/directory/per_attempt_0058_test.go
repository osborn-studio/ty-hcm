// 断点重启须核同一次尝试的全部原件，仅相同来源键不能证明文件未被换行。
package directory

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPER0058StoredAttempt 同一次尝试跨到另一组即封闭，另一次尝试的历史不干扰。
func TestPER0058StoredAttempt(t *testing.T) {
	ctx, db := dirEntFixture(t)
	c := savedHire58(ctx, db)
	receipt := originalDraft(c)
	// 增加一个别组的未收历史行。
	other := db.HcmPerImportLine.Create().SetTenantID(1).SetAttemptKey("历史").SetSubjectKey("乙").SetCompanyKey("公司").
		SetBatchID(4).SetGroupID(2).SetItemID(2).SetRowNo(3).SetBookID(2).SetSourceBookID(2).SetState("SELECTED").SaveX(ctx)
	check := func(want bool) {
		t.Helper()
		l, err := perstore.LoadImportLedger(ctx, db, []perstore.ImportRef{c.Attempt.Ref})
		if err != nil || l.Confirms(c.Attempt, receipt) != want {
			t.Fatal("尝试范围校验", want, err)
		}
	}
	check(true)
	db.HcmPerImportLine.UpdateOne(other).SetAttemptKey(c.Attempt.Ref.Attempt).ExecX(ctx)
	check(false)
	// 核实未收时也不能漏掉另组同键行。
	selectedOnly58(ctx, db)
	receipt = perstore.ImportReceipt{Ref: c.Attempt.Ref, State: "VERIFIED_EMPTY"}
	check(false)
}

// TestPER0058StoredDigest 保留原登记号、行号与所有回执，只改变冻结原件摘要。
func TestPER0058StoredDigest(t *testing.T) {
	ctx, db := dirEntFixture(t)
	c := savedHire58(ctx, db)
	receipt := originalDraft(c)
	check := func(want bool) {
		t.Helper()
		l, err := perstore.LoadImportLedger(ctx, db, []perstore.ImportRef{c.Attempt.Ref})
		if err != nil || l.Confirms(c.Attempt, receipt) != want {
			t.Fatal("未按原件复核组摘要", want, err)
		}
	}
	check(true)
	// 用另一份有效摘要替换，不能只检查摘要格式。
	db.HcmPerItem.UpdateOneID(1).SetDigest(orgDigest("替换")).ExecX(ctx)
	check(false)
}
