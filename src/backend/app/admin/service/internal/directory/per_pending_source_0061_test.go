// 送审进度来自实际人员单、审批任务及执行，不读取申请正文。
package directory

import (
	"context"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
)

// entry61 送审时刻恰在账套次日。实际段与原单故意同号，验证两种来源不会互相覆盖。
func entry61(ctx context.Context, db *ent.Client) DailyAssignment {
	db.HcmBook.Create().SetID(8).SetTenantID(1).SetCode("co").SetName("合成账").SetTimeZone("Asia/Shanghai").SetStatus("ENABLED").ExecX(ctx)
	c := db.HcmCase.Create().SetID(7).SetTenantID(1).SetBookID(8).SetBusinessCode("PER").SetCompanyKey("company").SetObjectKey("entry").SaveX(ctx)
	from := time.Date(2026, 12, 31, 16, 0, 0, 0, time.UTC)
	day := time.Date(2027, 1, 9, 0, 0, 0, 0, time.UTC)
	db.HcmRevision.Create().SetID(17).SetTenantID(1).SetBookID(8).SetCaseID(7).SetRevisionNo(c.CurrentNo).SetOwnerMemberID(1).SetOwnerBindingID(1).
		SetFormKey("entry").SetFormVersion("1").SetBusinessDate(day).SetPayload([]byte("{}")).SetApprovalState("APPROVED").SetSubmittedAt(from).SetSubmitterBindingID(1).SetAcceptNo("entry-a").ExecX(ctx)
	// 已核本人按当前根处理，受阻不沿用上次查询的提示。
	db.HcmPerDocket.Create().SetID(1).SetTenantID(1).SetBookID(8).SetCaseID(7).SetRootCaseID(7).SetRevisionID(17).SetKind("ENTRY").SetCompanyKey("company").
		SetOrgID(11).SetOwnerMember(1).SetOwnerBindingID(1).SetStage("ARRIVAL_LOCKED").SetSubjectKey("保留人").SetPersonID(12).SetEffectiveOn(day).
		SetFillMode("SELF").SetFillEpoch(1).SetAllowedFields([]byte("[]")).SetBasisDigest(orgDigest(17)).SetForm([]byte("{}")).ExecX(ctx)
	return pendingAccess61()
}

// pendingAccess61 请求投影故意残留旧工作身份及不可信的进度。
func pendingAccess61() DailyAssignment {
	r := rows61()[0]
	r.Request.State = "PENDING_ARRIVAL"
	r.Grants[0].State = []string{"PENDING_ARRIVAL"}
	r.Work.Kind, r.Work.Root, r.Work.Progress = "ENTRY", "保留人", "APPROVING"
	r.Work.Fields["phone"] = "旧列"
	return r
}

// TestPER0061PendingStored 待入职按受理账套首日、实际批准状态及当前修订核对。工作号与离职信息不带入。
func TestPER0061PendingStored(t *testing.T) {
	ctx, db, work := employment61(t)
	entry := entry61(ctx, db)
	b := rosterBasis()
	b.Today = entry.Request.Date
	result, err := b.ProjectStored(ctx, db, []DailyAssignment{entry})
	if err != nil || len(result.Works) != 1 {
		t.Fatal("有效送审未显示", err)
	}
	onlyEntry61(t, result.Works[0])
	// 同一人已获权在职时优先按一人一工作计数。
	all, err := b.ProjectStored(ctx, db, []DailyAssignment{work, entry})
	if err != nil {
		t.Fatal(err)
	}
	page, err := all.Page(per.DailyQuery{Tab: "ALL"})
	if err != nil || page.Total != 1 || page.Jobs != 1 {
		t.Fatal("重复计数", err)
	}
}

// onlyEntry61 待入职不得混入实际雇佣和历史工号。
func onlyEntry61(t *testing.T, w per.DailyWork) {
	t.Helper()
	if !w.Submitted || !w.Valid || w.Progress != "BLOCKED" || w.From != "2027-01-01" || w.Entry != "2027-01-09" || w.Job != "" || w.Segment != "" || len(w.History) != 0 {
		t.Fatal("混用实际工作")
	}
	if w.Fields["name"] != "合成保留人" || w.Fields["phone"] != "" || w.Fields["staffNo"] != "" {
		t.Fatal("沿用号码或旧名")
	}
}

// TestPER0061PendingClosed 未提交、退回、非当前修订、已实际生效都不得计入待入职。
func TestPER0061PendingClosed(t *testing.T) {
	ctx, db, _ := employment61(t)
	entry := entry61(ctx, db)
	b := rosterBasis()
	b.Today = entry.Request.Date
	denied := func() {
		t.Helper()
		if got, err := b.ProjectStored(ctx, db, []DailyAssignment{entry}); err == nil || len(got.Works) != 0 {
			t.Fatal("不再有效的单据仍获展示")
		}
	}
	// 退回和未提交是不同的失效原因。
	db.HcmPerDocket.UpdateOneID(1).SetStage("RETURNED").ExecX(ctx)
	denied()
	db.HcmPerDocket.UpdateOneID(1).SetStage("ARRIVAL").ExecX(ctx)
	db.HcmRevision.UpdateOneID(17).ClearSubmittedAt().ExecX(ctx)
	denied()
	// 核对原单和执行，不能只看送审时间。
	db.HcmRevision.UpdateOneID(17).SetSubmittedAt(time.Date(2026, 12, 31, 16, 0, 0, 0, time.UTC)).AddRevisionNo(1).ExecX(ctx)
	denied()
	db.HcmRevision.UpdateOneID(17).AddRevisionNo(-1).ExecX(ctx)
	db.HcmPerDocket.UpdateOneID(1).SetEmploymentID(31).ExecX(ctx)
	denied()
}

// TestPER0061PendingApproval 真实任务与送审阶段一致方能展示，核对结果中不能当成确定失败。
func TestPER0061PendingApproval(t *testing.T) {
	ctx, db, _ := employment61(t)
	entry := entry61(ctx, db)
	entry.Request.Action, entry.Request.State = "handle", "APPROVING"
	entry.Grants[0].Action, entry.Grants[0].State = "handle", []string{"APPROVING"}
	db.HcmPerDocket.UpdateOneID(1).SetStage("BLOCKED").ExecX(ctx)
	db.HcmRevision.UpdateOneID(17).SetApprovalState("BLOCKED").SetCurrentStep(1).ExecX(ctx)
	b := rosterBasis()
	b.Today = entry.Request.Date
	if _, err := b.ProjectStored(ctx, db, []DailyAssignment{entry}); err == nil {
		t.Fatal("无待办")
	}
	// 真实任务处于受阻状态，不应使用在职人员权限或到岗状态。
	task := db.HcmTask.Create().SetTenantID(1).SetBookID(8).SetRevisionID(17).SetStepNo(1).SetGeneration(2).SetNodeCode("node").SetState("BLOCKED").SetPoolMode(true).SetResolution([]byte("{}")).SaveX(ctx)
	got, err := b.ProjectStored(ctx, db, []DailyAssignment{entry})
	if err != nil || got.Works[0].Progress != "APPROVAL_BLOCKED" {
		t.Fatal("审批被阻", err)
	}
	db.HcmTask.UpdateOne(task).SetStepNo(2).ExecX(ctx)
	if _, err = b.ProjectStored(ctx, db, []DailyAssignment{entry}); err == nil {
		t.Fatal("借用了其他步骤")
	}
}

// TestPER0061PendingPermit 同一个人审批中和到岗时所获资料范围不互通。
func TestPER0061PendingPermit(t *testing.T) {
	ctx, db, _ := employment61(t)
	entry := entry61(ctx, db)
	entry.Request.Action, entry.Request.State = "handle", "APPROVING"
	entry.Grants[0].Action, entry.Grants[0].State = "handle", []string{"APPROVING"}
	b := rosterBasis()
	b.Today = entry.Request.Date
	// 送审资格仍然存在，但真实单据已经批准到岗。
	if got, err := b.ProjectStored(ctx, db, []DailyAssignment{entry}); err == nil || len(got.Works) > 0 {
		t.Fatal("待到岗沿用了审批阶段的授权")
	}
}

// TestPER0061PendingExecution 到岗单仍在查询执行结果时标未知，明确生效后只走正式工作。
func TestPER0061PendingExecution(t *testing.T) {
	ctx, db, _ := employment61(t)
	entry := entry61(ctx, db)
	b := rosterBasis()
	b.Today = entry.Request.Date
	v := db.HcmExecution.Create().SetTenantID(1).SetBookID(8).SetRevisionID(17).SetInstructionKey("entry").SetHandlerCode("entry").
		SetEffectKey("entry").SetInputDigest(orgDigest("entry")).SetInitiatorBindingID(1).SetExecutorKey("1").SetOwnerMemberID(1).SetState("CHECKING").
		SetVersion(1).SetAttemptNo(1).SetDueAt(time.Now()).SaveX(ctx)
	got, err := b.ProjectStored(ctx, db, []DailyAssignment{entry})
	if err != nil || got.Works[0].Progress != "RESULT_UNKNOWN" {
		t.Fatal("未区分结果不明", err)
	}
	// 已采用不得重复进入待入职。
	db.HcmExecution.UpdateOne(v).SetState("APPLIED").ExecX(ctx)
	if _, err = b.ProjectStored(ctx, db, []DailyAssignment{entry}); err == nil {
		t.Fatal("实际雇佣仍重复计数")
	}
}
