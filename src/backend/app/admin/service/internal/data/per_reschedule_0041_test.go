// 在专用 PostgreSQL 隔离模式验证改期装载只认原单已批修订与同根未结束关联单。
package data

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/pkg/entgo/viewer"
)

// root41 原入职单、已批修订、原执行和审批规则已在隔离库就绪。
type root41 struct {
	db    *ent.Client // 当前隔离模式
	ctx   context.Context
	caseA int64 // 原入职单
	revA  int64 // 原已批修订
	dockA int64 // 原办理记录
	rule  int64 // 入职审批规则
}

// seed41 建立一个可改期的原单，所有数据均为合成样本。
func seed41(t *testing.T) *root41 {
	t.Helper()
	db, ctx := open41(t)
	seedBook41(t, db, ctx)
	rev, rule := seedEntry41(t, db, ctx)
	dock := entryDocket41(db, rev, "ARRIVAL").SaveX(ctx)
	exec := execution41(t, db, rev, "entry")
	instruction41(t, db, exec, 1, date41Old)
	return &root41{db: db, ctx: ctx, caseA: 11, revA: rev.ID, dockA: dock.ID, rule: rule}
}

// open41 每例只使用自动回收的隔离模式，缺少测试连接时跳过。
func open41(t *testing.T) (*ent.Client, context.Context) {
	t.Helper()
	dsn := os.Getenv("PLAT_TEST_DSN")
	if dsn == "" {
		t.Skip("需专用本机测试库")
	}
	// 独占模式与系统视图，测试间不共享记录。
	ctx := viewer.NewSystemViewerContext(t.Context())
	db, err := localdb.OpenTest(ctx, dsn)
	if err != nil {
		t.Fatal("打开隔离模式失败")
	}
	t.Cleanup(db.Close)
	if err = db.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	return db.Client, ctx
}

// seedBook41 建企业、账套、余额代次和人员绑定，均按合成样本。
func seedBook41(t *testing.T, db *ent.Client, ctx context.Context) {
	t.Helper()
	db.HcmTenantGuard.Create().SetID(1).ExecX(ctx)
	db.HcmBook.Create().SetID(2).SetTenantID(1).SetCode("TEST").SetName("合成").SetTimeZone("UTC").ExecX(ctx)
	db.HcmAccountEpoch.Create().SetID(7).ExecX(ctx)
	db.HcmPersonBinding.Create().SetID(9).SetUserID(7).SetPersonKey("subject").
		SetBoundAt(date41Old.AddDate(-1, 0, 0)).SetEvidenceRef("seed").ExecX(ctx)
}

// seedEntry41 原单当前号、规则和首版在同一事务写入，延后外键在提交时校验。
func seedEntry41(t *testing.T, db *ent.Client, ctx context.Context) (*ent.HcmRevision, int64) {
	t.Helper()
	seed, err := db.Tx(ctx)
	if err != nil {
		t.Fatal(err)
	}
	seed.HcmCase.Create().SetID(11).SetTenantID(1).SetBookID(2).SetBusinessCode("PER").
		SetCompanyKey("合成公司").SetObjectKey("subject").SetCurrentNo(1).ExecX(ctx)
	// 规则与首版同事务，避免当前号指向不存在的修订。
	rule := rule41(t, seed, ctx)
	rev := seed.HcmRevision.Create().SetTenantID(1).SetBookID(2).SetCaseID(11).SetRevisionNo(1).SetOwnerMemberID(3).
		SetOwnerBindingID(9).SetSubjectKey("subject").SetFormKey("entry").SetFormVersion("1").SetPayload([]byte("{}")).
		SetApprovalState("APPROVED").SetSubmittedAt(date41Old).SetSnapshot([]byte("{}")).SetFlowRuleID(rule.ID).
		SetSubmitterBindingID(9).SetAcceptNo("entry-1").SaveX(ctx)
	if err = seed.Commit(); err != nil {
		t.Fatal(err)
	}
	return rev, rule.ID
}

// rule41 入职审批规则按企业账套唯一，供原单和改期共用同一链路。
func rule41(t *testing.T, seed *ent.Tx, ctx context.Context) *ent.HcmFlowRule {
	t.Helper()
	return seed.HcmFlowRule.Create().SetTenantID(1).SetBookID(2).SetRuleKey("entry").SetCompanyKey("合成公司").
		SetBusinessCode("PER").SetFormKey("entry").SetRevisionNo(1).SetScopeSpec([]byte("{}")).SetNodes([]byte("[{}]")).
		SetPublishedBy(3).SetValidFrom(date41Old.AddDate(-1, 0, 0)).SetValidUntil(date41Old.AddDate(1, 0, 0)).SaveX(ctx)
}

// entryDocket41 原单办理记录只带受控引用，具体字段值不进测试夹具。
func entryDocket41(db *ent.Client, rev *ent.HcmRevision, stage string) *ent.HcmPerDocketCreate {
	return db.HcmPerDocket.Create().SetTenantID(1).SetBookID(2).SetCaseID(rev.CaseID).SetRootCaseID(rev.CaseID).
		SetRevisionID(rev.ID).SetKind("ENTRY").SetSubjectKey(textOf(rev.SubjectKey)).SetCompanyKey("合成公司").SetOrgID(5).
		SetOwnerMember(3).SetOwnerBindingID(9).SetEffectiveOn(date41Old).SetStage(stage).SetFillMode("SELF").
		SetFillEpoch(1).SetAllowedFields([]byte("[]")).SetBasisDigest(strings.Repeat("b", 64)).SetForm([]byte("{}"))
}

// child41 建同根关联改期，独立单号、修订和办理记录，父修订指原已批修订。
func child41(t *testing.T, r *root41, state string) *ent.HcmRevision {
	t.Helper()
	child, rev := seedChild41(t, r, state)
	childDocket41(t, r, child, rev)
	return rev
}

// seedChild41 子单首版在当前号之后同一事务写入，状态字段按约束就给。
func seedChild41(t *testing.T, r *root41, state string) (*ent.HcmCase, *ent.HcmRevision) {
	t.Helper()
	root := r.db.HcmCase.GetX(r.ctx, r.caseA)
	seed, err := r.db.Tx(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	child := seed.HcmCase.Create().SetTenantID(1).SetBookID(2).SetBusinessCode("PER").SetCompanyKey(root.CompanyKey).
		SetObjectKey("date-" + rand.Text()).SetCurrentNo(1).SaveX(r.ctx)
	build := seed.HcmRevision.Create().SetTenantID(1).SetBookID(2).SetCaseID(child.ID).SetRevisionNo(1).SetOwnerMemberID(3).
		SetOwnerBindingID(9).SetSubjectKey("subject").SetFormKey("entry").SetFormVersion("1").SetPayload([]byte("{}")).
		SetApprovalState(state).SetSnapshot([]byte("{}")).SetFlowRuleID(r.rule).SetSubmittedAt(date41Old).
		SetSubmitterBindingID(9).SetAcceptNo("date-" + rand.Text())
	// 审批在途必须有当前步骤，其他状态不得残留步骤。
	if state == "PENDING" {
		build.SetCurrentStep(1)
	}
	rev := build.SaveX(r.ctx)
	if err = seed.Commit(); err != nil {
		t.Fatal(err)
	}
	return child, rev
}

// childDocket41 关联单只做日期改期，阶段由各自修订状态驱动。
func childDocket41(t *testing.T, r *root41, child *ent.HcmCase, rev *ent.HcmRevision) {
	t.Helper()
	r.db.HcmPerDocket.Create().SetTenantID(1).SetBookID(2).SetCaseID(child.ID).SetRootCaseID(r.caseA).
		SetNillableParentRevisionID(&r.revA).SetRevisionID(rev.ID).SetKind("ENTRY_DATE").SetSubjectKey("subject").
		SetCompanyKey(child.CompanyKey).SetOrgID(5).SetOwnerMember(3).SetOwnerBindingID(9).SetEffectiveOn(date41New).
		SetStage("DRAFT").SetFillMode("NONE").SetFillEpoch(1).SetAllowedFields([]byte("[]")).
		SetBasisDigest(strings.Repeat("b", 64)).SetForm([]byte("{}")).ExecX(r.ctx)
}

// load41 每轮独立事务装载并在返回后释放行锁，避免测试自身互相等待。
func load41(t *testing.T, r *root41) (*RescheduleRoot, error) {
	t.Helper()
	tx, err := r.db.Tx(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	return LoadReschedule(r.ctx, tx, r.scope41())
}

// scope41 测试统一使用企业 1、账套 2 和原单 11。
func (r *root41) scope41() rescheduleScope {
	return rescheduleScope{Tenant: 1, Book: 2, Case: r.caseA}
}

// expect41 只比对归并后的改期进度，别的装载差异由下一个断言暴露。
func expect41(t *testing.T, r *root41, want string) {
	t.Helper()
	got, err := load41(t, r)
	if err != nil || got.DateState() != want {
		t.Fatalf("改期进度期望 %s，实得 %s（%v）", want, got.DateState(), err)
	}
}

// TestPER0041RescheduleLoad 未结束的子单按入库结果归并，结束后不再拦截原单。
func TestPER0041RescheduleLoad(t *testing.T) {
	r := seed41(t)
	got, err := load41(t, r)
	if err != nil || got.Instr.Generation != 1 || got.Child != nil || got.AmendExec != nil {
		t.Fatalf("原单装载不符 %v %+v", err, got)
	}
	// 草稿子单尚未送审，不能算审批在途。
	rev := child41(t, r, "DRAFT")
	expect41(t, r, "DRAFT")
	r.db.HcmRevision.UpdateOneID(rev.ID).SetApprovalState("PENDING").SetCurrentStep(1).ExecX(r.ctx)
	expect41(t, r, "APPROVING")
	r.db.HcmRevision.UpdateOneID(rev.ID).SetApprovalState("APPROVED").ClearCurrentStep().ExecX(r.ctx)
	amend := execution41(t, r.db, rev, "arrival_date")
	expect41(t, r, "APPROVED")
	// 落成后子单结束，原单回到可再次申请。
	r.db.HcmExecution.UpdateOneID(amend.ID).SetState("APPLIED").SetReceiptKey("receipt").SetResultRef("result").
		SetFinishedAt(date41New).ExecX(r.ctx)
	expect41(t, r, "NONE")
}

// TestPER0041RescheduleGuards 两笔在办和已入职都不能进入改期。
func TestPER0041RescheduleGuards(t *testing.T) {
	r := seed41(t)
	child41(t, r, "PENDING")
	child41(t, r, "DRAFT")
	if _, err := load41(t, r); !errors.Is(err, flow.ErrConflict) {
		t.Fatalf("两笔在办未拦 %v", err)
	}
	// 已建立工作关系后不再接受改期。
	r.db.HcmPerDocket.UpdateOneID(r.dockA).SetEmploymentID(7).ExecX(r.ctx)
	if _, err := load41(t, r); !errors.Is(err, flow.ErrConflict) {
		t.Fatalf("已入职未拦 %v", err)
	}
}

// stage41 在独立事务里写一次日期进度，失败回滚，成功提交。
func stage41(t *testing.T, r *root41, from, to string) (*ent.HcmPerDocket, error) {
	t.Helper()
	tx, err := r.db.Tx(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	row, err := SetDateStage(r.ctx, tx, r.scope41(), dateStageChange{From: from, To: to})
	if err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return row, nil
}

// TestPER0041DateStageWrite 日期进度按当前阶段条件更新，旧页和未知阶段不得覆盖。
func TestPER0041DateStageWrite(t *testing.T) {
	r := seed41(t)
	row, err := stage41(t, r, "ARRIVAL", DateApproving)
	if err != nil || row.Stage != DateApproving || row.Version != 2 {
		t.Fatalf("改期审批写入不符 %v %+v", err, row)
	}
	// 旧页仍按待岗提交时不得覆盖已前进的进度。
	if _, err = stage41(t, r, "ARRIVAL", DatePending); !errors.Is(err, flow.ErrConflict) {
		t.Fatalf("旧阶段未拦 %v", err)
	}
	if _, err = stage41(t, r, DateApproving, "VERIFY"); !errors.Is(err, flow.ErrInvalid) {
		t.Fatalf("非日期阶段未拦 %v", err)
	}
	if _, err = stage41(t, r, DateApproving, DateApproving); !errors.Is(err, flow.ErrInvalid) {
		t.Fatalf("同阶段未拦 %v", err)
	}
	if row, err = stage41(t, r, DateApproving, DateApproved); err != nil || row.Stage != DateApproved {
		t.Fatalf("已批写入不符 %v %+v", err, row)
	}
}

// seedCommand41 写入一条已完成的改期受理，只为回读用。
func seedCommand41(t *testing.T, r *root41) {
	t.Helper()
	tx, err := r.db.Tx(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	tx.HcmCommand.Create().SetTenantID(1).SetBookID(2).SetActorKey("actor").SetActionCode("WF_PER_DATE_SUBMIT").
		SetObjectKey("case:11").SetRequestKey("req-1").SetRequestDigest(strings.Repeat("d", 64)).
		SetTraceID("trace-1").SetOutcome("COMPLETED").SetResultRef("case:12").ExecX(r.ctx)
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

// TestPER0041RescheduleReceipt 回读只返回同一请求号，未知请求不能带回别的改期。
func TestPER0041RescheduleReceipt(t *testing.T) {
	r := seed41(t)
	seedCommand41(t, r)
	got, err := ReadRescheduleCommand(r.ctx, r.db, r.scope41(), rescheduleQuery{Actor: "actor", Request: "req-1"})
	if err != nil || got.ResultRef != "case:12" || got.ActionCode != "WF_PER_DATE_SUBMIT" {
		t.Fatalf("按请求号回读不符 %v %+v", err, got)
	}
	// 别的请求号与空身份都不能命中。
	if _, err = ReadRescheduleCommand(r.ctx, r.db, r.scope41(), rescheduleQuery{Actor: "actor", Request: "req-other"}); !errors.Is(err, flow.ErrConflict) {
		t.Fatalf("未知请求未拦 %v", err)
	}
	if _, err = ReadRescheduleCommand(r.ctx, r.db, r.scope41(), rescheduleQuery{Request: "req-1"}); !errors.Is(err, flow.ErrInvalid) {
		t.Fatalf("空身份未拦 %v", err)
	}
}
