package server_test

import (
	"go-wind-admin/app/admin/service/internal/reconcile"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// cutoverState 在同一冻结点独立读取两份保存事实，核对待办和未结请求。
func (p *workPair) cutoverState(t *testing.T, ready bool) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	frozen, err := reconcile.Capture(ctx, p.db.Client)
	ensure(t, err)
	restored, err := reconcile.Capture(ctx, p.db.Client)
	ensure(t, err)
	report := reconcile.Compare(frozen, restored)
	if !report.CanRestore() || report.CanSwitch() != ready || (len(report.Pending) == 0) != ready {
		t.Fatalf("切换预期=%v，未决=%v，冲突=%v", ready, report.Pending, report.Conflicts)
	}
}

// TestWorkspaceCutover 冻结点依次覆盖待审、已批准、结果未知和已恢复生效。
func TestWorkspaceCutover(t *testing.T) {
	p := workSetup(t)
	submitted := p.submit(t)
	p.cutoverState(t, false)
	r := p.approve(t, submitted)
	p.cutoverState(t, false)
	failed := p.breakExecution()
	q := workStep(r, "DISPATCH")
	if workConfirm(t, p.owner, q)["execution"] != "CHECKING" || !failed.Load() {
		t.Fatal("未复现执行中断")
	}
	p.cutoverState(t, false)
	p.recover(t, r)
	if p.owner.call(t, workflowRoot+"change", q, 200)["execution"] != "APPLIED" {
		t.Fatal("原请求无法核查最终结果")
	}
	onlyDirectoryRows(t, p.fixture, "org-units", 4)
	p.cutoverState(t, true)
}
