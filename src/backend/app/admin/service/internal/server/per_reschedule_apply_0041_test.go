// 改期批准后落实新日，退回和撤回只释放新增日期的预留。
package server_test

import (
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperinstruction"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
)

// dateDeskItem41 从真实审批待办取出改期子单当前版本，用于走既有审批入口。
func dateDeskItem41(t *testing.T, x *formal0037, out object) object {
	t.Helper()
	list := x.checker.call(t, approvalPath+"desk", object{"tab": "pending"}, 200)
	for _, raw := range list["items"].([]any) {
		item, ok := raw.(map[string]any)
		if ok && fmt.Sprint(item["caseId"]) == out["caseId"] {
			return object{"caseId": fmt.Sprint(item["caseId"]), "revisionNo": fmt.Sprint(item["revision"]),
				"version": fmt.Sprint(item["version"]), "generation": item["generation"]}
		}
	}
	t.Fatal("审批待办中找不到改期子单", out["caseId"], list)
	return nil
}

// rescheduleApproved41 准备原单已批准且存在明确的未过期证件结论。
func rescheduleApproved41(t *testing.T) (*formal0037, *intake0035, *ent.HcmPerDocket) {
	t.Helper()
	x := startFormal0037(t)
	perDirect(t, x.fixture, float64(x.maker.User.UserID), "execute")
	first, err := time.Parse(time.DateOnly, x.firstDay)
	ensure(t, err)
	x.prepareApplicant0037(t, formalApplicant0037{Entry: first.AddDate(0, 0, 1).Format(time.DateOnly)})
	original := x.register0037(t)
	v, _ := approveCurrent0037(t, x, original)
	return x, v, original
}

// submitDate41 通过正式 HTTP 提交一笔改期并返回子单回执。
func (v *intake0035) submitDate41(t *testing.T, original *ent.HcmPerDocket, day, request string) object {
	t.Helper()
	return v.reader.call(t, "enterprise-personnel-reschedule/submit", object{
		"caseId": fmt.Sprint(original.CaseID), "revisionId": fmt.Sprint(original.RevisionID), "day": day,
		"reason": "员工实际到店日变化", "requestId": request}, 200)
}

// TestPER0041ApproveAppliesDate 批准后切换原执行指令代，原编制与工号预留不改。
func TestPER0041ApproveAppliesDate(t *testing.T) {
	x, v, original := rescheduleApproved41(t)
	day := original.EffectiveOn.AddDate(0, 0, -1).Format(time.DateOnly)
	assertRecheck56(t, x, original, 200)
	out := v.submitDate41(t, original, day, "date-approve")
	assertRecheck56(t, x, original, 403)
	// 保留原单预留与工号，只新增日期段另有子修订预占。
	origSeats := x.db.Client.HcmPerSeat.Query().Where(s.RevisionID(original.RevisionID)).AllX(x.ctx)
	item := dateDeskItem41(t, x, out)
	approvalConfirm(t, x.checker, approvalAction(item, "APPROVE"))
	root := x.db.Client.HcmPerDocket.GetX(x.ctx, original.ID)
	if root.Stage != data.DateApproved {
		t.Fatal("原单未进入改期已落实", root.Stage)
	}
	checkDateApplied58(t, x, original, out)
	checkOriginalSeats41(t, x, original, origSeats)
	assertRecheck56(t, x, original, 200)
}

// checkDateApplied58 新代回执必须指向成功执行的改期。
func checkDateApplied58(t *testing.T, x *formal0037, original *ent.HcmPerDocket, out object) {
	t.Helper()
	day := original.EffectiveOn.AddDate(0, 0, -1).Format(time.DateOnly)
	gen2 := x.db.Client.HcmPerInstruction.Query().Where(hcmperinstruction.ExecutionID(originalExecution41(t, x, original).ID),
		hcmperinstruction.Generation(2)).OnlyX(x.ctx)
	if gen2.AmendID == nil || gen2.SealedAt != nil || gen2.EffectiveDay.Format(time.DateOnly) != day {
		t.Fatal("新指令代未绑定已批准改期", gen2)
	}
	exec := x.db.Client.HcmExecution.Query().Where(e.RevisionID(childRevision41(t, x, out))).OnlyX(x.ctx)
	if exec.State != "APPLIED" || exec.ReceiptKey == nil || exec.ResultRef == nil {
		t.Fatal("改期执行未登记成功结果", exec.State)
	}
}

// TestPER0041ReturnWithdrawReleaseAdded 退回或撤回只释放新增日期的子修订预留，原单预留不变。
func TestPER0041ReturnWithdrawReleaseAdded(t *testing.T) {
	x, v, original := rescheduleApproved41(t)
	origSeats := x.db.Client.HcmPerSeat.Query().Where(s.RevisionID(original.RevisionID)).AllX(x.ctx)
	// 退回新增日期段：原单保持原批准，只把子修订新增的日段退回。
	day := original.EffectiveOn.AddDate(0, 0, -1).Format(time.DateOnly)
	out := v.submitDate41(t, original, day, "date-return")
	child := childRevision41(t, x, out)
	added := x.db.Client.HcmPerSeat.Query().Where(s.RevisionID(child)).AllX(x.ctx)
	if len(added) == 0 {
		t.Fatal("新增日期未登记编制预留")
	}
	// 审批人退回后按当前修订复查增量。
	item := dateDeskItem41(t, x, out)
	q := approvalAction(item, "RETURN")
	q["reason"] = "请重新确认到岗日"
	approvalConfirm(t, x.checker, q)
	if got := x.db.Client.HcmPerDocket.GetX(x.ctx, original.ID); got.Stage != "DATE_RETURNED" {
		t.Fatal("退回后原单阶段未回到日期待岗", got.Stage)
	}
	checkReleased41(t, x, child, added)
	checkOriginalSeats41(t, x, original, origSeats)
	assertRecheck56(t, x, original, 200)
	x.checkWithdrawDate41(t, v, original, origSeats)
}

// checkWithdrawDate41 撤回同样只退本次新增，原单预留和工号沿用不动。
func (x *formal0037) checkWithdrawDate41(t *testing.T, v *intake0035, original *ent.HcmPerDocket, origSeats []*ent.HcmPerSeat) {
	t.Helper()
	day := original.EffectiveOn.AddDate(0, 0, -1).Format(time.DateOnly)
	out := v.submitDate41(t, original, day, "date-withdraw")
	child := childRevision41(t, x, out)
	added := x.db.Client.HcmPerSeat.Query().Where(s.RevisionID(child)).AllX(x.ctx)
	approvalConfirm(t, v.reader, approvalAction(dateDeskItem41(t, x, out), "WITHDRAW"))
	if got := x.db.Client.HcmPerDocket.GetX(x.ctx, original.ID); got.Stage != "DATE_WITHDRAWN" {
		t.Fatal("撤回后原单阶段未回到日期待岗", got.Stage)
	}
	checkReleased41(t, x, child, added)
	checkOriginalSeats41(t, x, original, origSeats)
	assertRecheck56(t, x, original, 200)
}

// childRevision41 从 HTTP 回执读取子修订编号。
func childRevision41(t *testing.T, x *formal0037, out object) int64 {
	t.Helper()
	var id int64
	if _, err := fmt.Sscan(fmt.Sprint(out["revisionId"]), &id); err != nil || id <= 0 {
		t.Fatal("改期回执缺少修订编号", out)
	}
	if n := x.db.Client.HcmRevision.Query().Where(r.ID(id), r.ApprovalStateNEQ("")).CountX(x.ctx); n != 1 {
		t.Fatal("改期修订不存在", id)
	}
	return id
}

// originalExecution41 原单当前只有一条执行。
func originalExecution41(t *testing.T, x *formal0037, original *ent.HcmPerDocket) *ent.HcmExecution {
	t.Helper()
	return x.db.Client.HcmExecution.Query().Where(e.RevisionID(original.RevisionID)).OnlyX(x.ctx)
}

// checkReleased41 子修订的新增预留全部已退，指令代没有误切。
func checkReleased41(t *testing.T, x *formal0037, child int64, added []*ent.HcmPerSeat) {
	t.Helper()
	rows := x.db.Client.HcmPerSeat.Query().Where(s.RevisionID(child)).AllX(x.ctx)
	for _, row := range rows {
		if row.State != "RELEASED" || row.ReleaseRef == nil {
			t.Fatal("改期结束未释放新增日期预留", row.State, row.ID)
		}
	}
	if len(rows) != len(added) {
		t.Fatal("释放范围超出本次新增", len(rows), len(added))
	}
}

// checkOriginalSeats41 原批准预留的版本与状态未被退回或批准改写。
func checkOriginalSeats41(t *testing.T, x *formal0037, original *ent.HcmPerDocket, before []*ent.HcmPerSeat) {
	t.Helper()
	now := x.db.Client.HcmPerSeat.Query().Where(s.RevisionID(original.RevisionID)).AllX(x.ctx)
	if len(now) != len(before) {
		t.Fatal("原单预留行数被改期改动", len(now), len(before))
	}
	for i, row := range now {
		old := before[i]
		if row.ID != old.ID || row.State != old.State || row.Version != old.Version {
			t.Fatal("原单预留被改期改写", old.ID, old.State, old.Version, row.State, row.Version)
		}
	}
	if got := x.db.Client.HcmPerDocket.Query().Where(d.ID(original.ID)).OnlyX(x.ctx); got.RevisionID != original.RevisionID {
		t.Fatal("原单修订被改期替换")
	}
}

// assertRecheck56 只有当前等待到岗且不在改期审批中的原单可以查验。
func assertRecheck56(t *testing.T, x *formal0037, d *ent.HcmPerDocket, status int) {
	t.Helper()
	q := object{"caseId": fmt.Sprint(d.CaseID), "purpose": "ARRIVAL"}
	view := x.reader.call(t, verifyPath+"read", q, status)
	if status == 200 && view["originals"] == nil {
		t.Fatal("到岗查验缺少证件原件")
	}
	x.checker.call(t, verifyPath+"read", q, 403)
}
