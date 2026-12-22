package server_test

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/pkg/entgo/viewer"
	"sync/atomic"
	"testing"
)

// TestWorkflowExceptionReturn 原双方均无权时，仅专门的异常退回可以结束已受阻节点。
func TestWorkflowExceptionReturn(t *testing.T) {
	p := workSetup(t)
	r := p.submit(t)
	p.removeWork(t, p.handlerID, "approve")
	p.removeWork(t, p.makerID, "withdraw")
	workConfirm(t, p.checker, workStep(workInspect(t, p.checker, r), "SUSPEND"))
	workGrant(t, p.orgFixture, p.handlerID, "exception_return")
	q := workStep(workInspect(t, p.checker, r), "EXCEPTION_RETURN")
	q["proof"] = p.checker.call(t, workflowRoot+"preview", q, 200)["proof"]
	p.checker.call(t, workflowRoot+"change", q, 400)
	q["reason"] = "审批资格失效，需要重新核对"
	workConfirm(t, p.checker, q)
	row := workInspect(t, p.owner, r)
	if row["state"] != "RETURNED" || row["reason"] != q["reason"] {
		t.Fatal("异常处置状态或说明丢失", row)
	}
	if p.db.Client.HcmExecution.Query().CountX(viewer.NewSystemViewerContext(t.Context())) != 0 {
		t.Fatal("异常退回产生业务执行")
	}
}

// TestWorkflowPagination 快照内翻页必须一致；草稿变化后必须重新建立查询快照。
func TestWorkflowPagination(t *testing.T) {
	x := workScenario(t)
	catalog(t, x.fixture, "page")
	_, a := workAccount(t, x, "m1", "create")
	first := a.call(t, workflowRoot+"change", workDraft(x), 200)
	second := a.call(t, workflowRoot+"change", workDraft(x), 200)
	page := a.call(t, workflowRoot+"desk?pageSize=1", nil, 200)
	url := fmt.Sprint(workflowRoot, "desk?page=2&pageSize=1&snapshot=", page["snapshot"])
	last := a.call(t, url, nil, 200)
	if sizeOf(last["items"]) != 1 || page["total"] != "2" || first["caseId"] == second["caseId"] {
		t.Fatal("分页统计与原单不符")
	}
	if fmt.Sprint(last["items"]) == fmt.Sprint(page["items"]) {
		t.Fatal("重复翻页")
	}
	q := workStep(workInspect(t, a, first), "SAVE")
	q["form"] = workDraft(x)["form"]
	a.call(t, workflowRoot+"change", q, 200)
	q["requestKey"] = rand.Text()
	a.call(t, workflowRoot+"change", q, 409)
	a.call(t, url, nil, 409)
}

// TestWorkflowSubmitRollback 受理审计故障回滚全部任务。原号可重试，同号改参不能重复办理。
func TestWorkflowSubmitRollback(t *testing.T) {
	p := workSetup(t)
	q := workDraft(p.orgFixture)
	q["form"].(object)["evidenceId"] = "117"
	r := p.owner.call(t, workflowRoot+"change", q, 200)
	cmd := workAction(r, "SUBMIT")
	cmd["proof"] = p.owner.call(t, workflowRoot+"preview", cmd, 200)["proof"]
	p.failSubmission()
	p.owner.call(t, workflowRoot+"change", cmd, 503)
	if v := workInspect(t, p.owner, r); v["state"] != "DRAFT" {
		t.Fatal("受理故障未回滚")
	}
	if p.db.Client.HcmTask.Query().CountX(viewer.NewSystemViewerContext(t.Context())) != 0 {
		t.Fatal("留下孤立待办")
	}
	accepted := p.owner.call(t, workflowRoot+"change", cmd, 200)
	if p.owner.call(t, workflowRoot+"change", cmd, 200)["acceptNo"] != accepted["acceptNo"] {
		t.Fatal("受理号漂移")
	}
	cmd["reason"] = "同号改参"
	p.owner.call(t, workflowRoot+"change", cmd, 409)
}

// failSubmission 注入一次受理事件不可写的场景。
func (p *workPair) failSubmission() {
	var once atomic.Bool
	p.db.Client.HcmEvent.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if code, _ := m.Field("event_code"); code == "WF_SUBMIT" && !once.Swap(true) {
				return nil, errors.New("模拟审计失败")
			}
			return next.Mutate(ctx, m)
		})
	})
}
