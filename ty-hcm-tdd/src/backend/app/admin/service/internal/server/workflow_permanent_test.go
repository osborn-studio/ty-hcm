package server_test

import (
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// TestWorkflowTemporary 临时撤回授权不能充当永久失效证明。
func TestWorkflowTemporary(t *testing.T) {
	p := workSetup(t)
	r := p.approve(t, p.submit(t))
	p.removeWork(t, p.makerID, "submit")
	workConfirm(t, p.checker, workStep(workInspect(t, p.checker, r), "DISPATCH"))
	q := workStep(workInspect(t, p.checker, r), "TERMINATE")
	q["reason"] = "临时失权并不永久"
	p.checker.call(t, workflowRoot+"preview", q, 403)
	workGrant(t, p.orgFixture, p.makerID, "submit")
	workConfirm(t, p.checker, workStep(workInspect(t, p.checker, r), "RESTORE"))
	out := workConfirm(t, p.owner, workStep(workInspect(t, p.owner, r), "DISPATCH"))
	if out["execution"] != "APPLIED" {
		t.Fatal("恢复后执行失败", out)
	}
}

// TestWorkflowPermanent 旧绑定确已解除时只能终止，具备同一范围发起权的接手人必须重送。
func TestWorkflowPermanent(t *testing.T) {
	p := workSetup(t)
	r := p.approve(t, p.submit(t))
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := p.db.Client
	old := db.HcmPersonBinding.Query().Where(hcmpersonbinding.PersonKey("m1")).OnlyX(ctx)
	db.HcmPersonBinding.UpdateOne(old).SetEndedAt(time.Now().Add(-time.Millisecond)).AddVersion(1).ExecX(ctx)
	workConfirm(t, p.checker, workStep(workInspect(t, p.checker, r), "DISPATCH"))
	q := workStep(workInspect(t, p.checker, r), "TERMINATE")
	q["reason"] = "原人员绑定已解除"
	end := workConfirm(t, p.checker, q)
	if end["execution"] != "TERMINATED" {
		t.Fatal("永久失效未终止", end)
	}
	workGrant(t, p.orgFixture, p.handlerID, "create")
	workGrant(t, p.orgFixture, p.handlerID, "submit")
	next := workConfirm(t, p.checker, workStep(workInspect(t, p.checker, r), "REVISE"))
	if next["state"] != "DRAFT" {
		t.Fatal("不得沿用原批准", next)
	}
	onlyDirectoryRows(t, p.fixture, "org-units", 3)
}
