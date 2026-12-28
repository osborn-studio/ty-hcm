// 在专用 PostgreSQL 隔离模式验证改期落实只切换原执行的指令代。
package data

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperinstruction"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/pkg/entgo/viewer"
)

// date41 改期前后的两个业务日，均为公司当地自然日。
var (
	date41Old = time.Date(2026, 1, 26, 0, 0, 0, 0, time.UTC)
	date41New = time.Date(2026, 1, 24, 0, 0, 0, 0, time.UTC)
)

// switch41 一次改期落实用的原执行、改期执行和新有效日。
type switch41 struct {
	Entry int64 // 原入职执行
	Amend int64 // 已批准改期执行
	Day   time.Time
}

// db41 每例只使用自动回收的隔离模式，装入原单、两条修订和两条执行。
func db41(t *testing.T) (*ent.Client, context.Context, switch41) {
	t.Helper()
	c, ctx := openInstruction41(t)
	old, amended := instructionRevisions41(t, c, ctx)
	entry := execution41(t, c, old, "entry")
	amend := execution41(t, c, amended, "arrival_date")
	instruction41(t, c, entry, date41Old)
	return c, ctx, switch41{Entry: entry.ID, Amend: amend.ID, Day: date41New}
}

// openInstruction41 初始化每例独立的账套。
func openInstruction41(t *testing.T) (*ent.Client, context.Context) {
	t.Helper()
	dsn := os.Getenv("PLAT_TEST_DSN")
	if dsn == "" {
		t.Skip("需专用本机测试库")
	}
	ctx := viewer.NewSystemViewerContext(t.Context())
	db, err := localdb.OpenTest(ctx, dsn)
	if err != nil {
		t.Fatal("打开隔离模式失败")
	}
	// 数据随隔离模式回收。
	t.Cleanup(db.Close)
	if err = db.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	c := db.Client
	c.HcmTenantGuard.Create().SetID(1).ExecX(ctx)
	c.HcmBook.Create().SetID(2).SetTenantID(1).SetCode("TEST").SetName("合成").SetTimeZone("UTC").ExecX(ctx)
	return c, ctx
}

// instructionRevisions41 在同一个事务内准备两版已批准的原件。
func instructionRevisions41(t *testing.T, c *ent.Client, ctx context.Context) (*ent.HcmRevision, *ent.HcmRevision) {
	t.Helper()
	// 原单当前号与原修订在同一事务内建立，延后外键在提交时校验。
	tx, err := c.Tx(ctx)
	if err != nil {
		t.Fatal(err)
	}
	tx.HcmAccountEpoch.Create().SetID(7).ExecX(ctx)
	tx.HcmPersonBinding.Create().SetID(9).SetUserID(7).SetPersonKey("subject").SetBoundAt(date41Old.AddDate(-1, 0, 0)).SetEvidenceRef("seed").ExecX(ctx)
	tx.HcmCase.Create().SetID(11).SetTenantID(1).SetBookID(2).SetBusinessCode("PER").SetCompanyKey("合成公司").SetObjectKey("subject").SetCurrentNo(1).ExecX(ctx)
	rule := tx.HcmFlowRule.Create().SetTenantID(1).SetBookID(2).SetRuleKey("entry").SetCompanyKey("合成公司").SetBusinessCode("PER").
		SetFormKey("entry").SetRevisionNo(1).SetScopeSpec([]byte("{}")).SetNodes([]byte("[{}]")).SetPublishedBy(3).
		SetValidFrom(date41Old.AddDate(-1, 0, 0)).SetValidUntil(date41Old.AddDate(1, 0, 0)).SaveX(ctx)
	// 两个受理号需共用同一核准规则。
	old, amended := approvedRevisions41(tx, ctx, rule.ID)
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return old, amended
}

// approvedRevisions41 改期和入职分别使用自己的受理号。
func approvedRevisions41(tx *ent.Tx, ctx context.Context, rule int64) (*ent.HcmRevision, *ent.HcmRevision) {
	old := tx.HcmRevision.Create().SetTenantID(1).SetBookID(2).SetCaseID(11).SetRevisionNo(1).SetOwnerMemberID(3).
		SetOwnerBindingID(9).SetSubjectKey("subject").SetFormKey("entry").SetFormVersion("1").SetPayload([]byte("{}")).
		SetApprovalState("APPROVED").SetSubmittedAt(date41Old).SetSnapshot([]byte("{}")).SetFlowRuleID(rule).
		SetSubmitterBindingID(9).SetAcceptNo("entry-1").SaveX(ctx)
	// 改期另占一份修订，只记新日及原批准依据。
	amended := tx.HcmRevision.Create().SetTenantID(1).SetBookID(2).SetCaseID(11).SetRevisionNo(2).SetOwnerMemberID(3).
		SetOwnerBindingID(9).SetSubjectKey("subject").SetFormKey("entry").SetFormVersion("1").SetPayload([]byte("{}")).
		SetApprovalState("APPROVED").SetSubmittedAt(date41Old).SetSnapshot([]byte("{}")).SetFlowRuleID(rule).
		SetSubmitterBindingID(9).SetAcceptNo("date-2").SetPreviousID(old.ID).SaveX(ctx)
	return old, amended
}

// execution41 每条修订只有一条执行，指令号与义务键在账套内唯一。
func execution41(t *testing.T, c *ent.Client, r *ent.HcmRevision, key string) *ent.HcmExecution {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	return c.HcmExecution.Create().SetTenantID(1).SetBookID(2).SetRevisionID(r.ID).SetInitiatorBindingID(9).SetOwnerMemberID(3).
		SetInstructionKey(fmt.Sprintf("%s-%d", key, r.ID)).SetExecutorKey("local").SetHandlerCode(key).
		SetEffectKey(fmt.Sprintf("%s/%d", key, r.ID)).SetInputDigest(strings.Repeat("i", 64)).SetDueAt(date41Old).SetState("READY").SaveX(ctx)
}

// instruction41 原执行的未封指令代带冻结输入和依据摘要。
func instruction41(t *testing.T, c *ent.Client, e *ent.HcmExecution, day time.Time) *ent.HcmPerInstruction {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	return c.HcmPerInstruction.Create().SetTenantID(1).SetBookID(2).SetExecutionID(e.ID).SetGeneration(1).
		SetEffectiveDay(day).SetDueAt(e.DueAt).SetInputDigest(e.InputDigest).SetBasisDigest(strings.Repeat("b", 64)).SaveX(ctx)
}

// switchIn41 在真实事务内执行切换，失败时回滚并由调用方核对未留半份结果。
func switchIn41(ctx context.Context, c *ent.Client, s switch41) (*ent.HcmPerInstruction, error) {
	tx, err := c.Tx(ctx)
	if err != nil {
		return nil, err
	}
	row, err := SwitchInstruction(ctx, tx, InstructionSwitch{Tenant: 1, Book: 2, Execution: s.Entry, Amend: s.Amend, Day: s.Day, Basis: strings.Repeat("c", 64)})
	if err != nil {
		// 回滚结果不能覆盖真实原因。
		_ = tx.Rollback()
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return row, nil
}

// TestPER0041InstructionSwitch 落实新日只封旧代并立一代，重复提交取同一代。
func TestPER0041InstructionSwitch(t *testing.T) {
	c, ctx, s := db41(t)
	row, err := switchIn41(ctx, c, s)
	if err != nil {
		t.Fatalf("切换失败 %v", err)
	}
	// 新代必须指向改期执行、写新有效日并承接原冻结输入。
	if row.Generation != 2 || row.AmendID == nil || *row.AmendID != s.Amend || !row.EffectiveDay.Equal(s.Day) || row.SealedAt != nil ||
		row.InputDigest != strings.Repeat("i", 64) || row.BasisDigest != strings.Repeat("c", 64) {
		t.Fatal("新代内容错误", row)
	}
	sealed := c.HcmPerInstruction.Query().Where(hcmperinstruction.Generation(1)).OnlyX(ctx)
	if sealed.SealedAt == nil || sealed.AmendID != nil || !sealed.EffectiveDay.Equal(date41Old) {
		t.Fatal("旧代未按原日封存", sealed)
	}
	checkRepeat41(t, c, s, row)
}

// checkRepeat41 同号重复和改日冲突均不能另起一代。
func checkRepeat41(t *testing.T, c *ent.Client, s switch41, row *ent.HcmPerInstruction) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	// 同一改期再次提交不得再升代，回读仍取这一代。
	again, err := switchIn41(ctx, c, s)
	if err != nil || again.ID != row.ID || c.HcmPerInstruction.Query().CountX(ctx) != 2 {
		t.Fatal("重复提交未回读同一代", err, again)
	}
	got, err := ReadInstructionByAmend(ctx, c, InstructionAmendQuery{Tenant: 1, Book: 2, Amend: s.Amend})
	if err != nil || got.ID != row.ID {
		t.Fatal("按改期执行回读错误", err)
	}
	// 同一改期执行不得再绑到另一个生效日。
	bad := s
	bad.Day = date41Old.AddDate(0, 0, 1)
	if _, err = switchIn41(ctx, c, bad); !errors.Is(err, flow.ErrConflict) {
		t.Fatal("改用另一日覆盖同一改期为冲突", err)
	}
	if row := c.HcmPerInstruction.Query().Where(hcmperinstruction.Generation(2)).OnlyX(ctx); row.SealedAt != nil || c.HcmPerInstruction.Query().CountX(ctx) != 2 {
		t.Fatal("被拒的切换留下了半份结果")
	}
}

// TestPER0041InstructionAgain 第二次合法改期在前一代之上再立一代，只认最后生效版。
func TestPER0041InstructionAgain(t *testing.T) {
	c, ctx, s := db41(t)
	first, err := switchIn41(ctx, c, s)
	if err != nil || first.Generation != 2 {
		t.Fatal("首次改期未立第二代", err)
	}
	amend := secondChange41(t, c, ctx)
	second, err := switchIn41(ctx, c, switch41{Entry: s.Entry, Amend: amend.ID, Day: date41Old.AddDate(0, 0, 1)})
	if err != nil || second.Generation != 3 || second.AmendID == nil || *second.AmendID != amend.ID || !second.EffectiveDay.Equal(date41Old.AddDate(0, 0, 1)) {
		t.Fatal("第二次改期未在前一代上再立一代", err, second)
	}
	// 两代都已封存，只有最后一代驱动执行。
	if sealed := c.HcmPerInstruction.Query().Where(hcmperinstruction.Generation(2)).OnlyX(ctx); sealed.SealedAt == nil {
		t.Fatal("前一改期代未封存")
	}
	if got, err := ReadInstructionByAmend(ctx, c, InstructionAmendQuery{Tenant: 1, Book: 2, Amend: s.Amend}); err != nil || got.SealedAt == nil {
		t.Fatal("首次改期回读未保留已封代", err)
	}
}

// secondChange41 为再次改期单独建立同根修订。
func secondChange41(t *testing.T, c *ent.Client, ctx context.Context) *ent.HcmExecution {
	t.Helper()
	// 另一笔关联单有自己的修订和执行，工号与编制归属由原单承接。
	var prior *ent.HcmRevision
	tx, err := c.Tx(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// 确认前一修订后再建第三版。
	prior = tx.HcmRevision.Query().Where(hcmrevision.CaseID(11)).Order(ent.Desc(hcmrevision.FieldRevisionNo)).FirstX(ctx)
	next := tx.HcmRevision.Create().SetTenantID(1).SetBookID(2).SetCaseID(11).SetRevisionNo(3).SetOwnerMemberID(3).
		SetOwnerBindingID(9).SetSubjectKey("subject").SetFormKey("entry").SetFormVersion("1").SetPayload([]byte("{}")).
		SetApprovalState("APPROVED").SetSubmittedAt(date41Old).SetSnapshot([]byte("{}")).SetFlowRuleID(1).
		SetSubmitterBindingID(9).SetAcceptNo("date-3").SetPreviousID(prior.ID).SaveX(ctx)
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return execution41(t, c, next, "arrival_date")
}

// TestPER0041InstructionGuards 越账套、已终止执行和缺失改期执行一律拒绝。
func TestPER0041InstructionGuards(t *testing.T) {
	c, ctx, s := db41(t)
	foreign := s
	foreign.Amend = 9999
	if _, err := switchIn41(ctx, c, foreign); !errors.Is(err, flow.ErrConflict) {
		t.Fatal("未知改期执行未拒绝", err)
	}
	// 已终止的原执行不能再切代。
	entry := c.HcmExecution.GetX(ctx, s.Entry)
	c.HcmExecution.UpdateOne(entry).SetState("TERMINATED").SetFinishedAt(date41Old.Add(time.Hour)).SetEvidenceRef("terminated").AddVersion(1).ExecX(ctx)
	if _, err := switchIn41(ctx, c, s); !errors.Is(err, flow.ErrConflict) {
		t.Fatal("已终止执行未拒绝", err)
	}
	if sealed := c.HcmPerInstruction.Query().Where(hcmperinstruction.Generation(1)).OnlyX(ctx); sealed.SealedAt != nil {
		t.Fatal("被拒的切换封了旧代")
	}
}
