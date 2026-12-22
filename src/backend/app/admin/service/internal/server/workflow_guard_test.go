package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/pkg/entgo/viewer"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// workPending 同时发起真实 HTTP 请求，各自携带独立登录。
func workPending(t *testing.T, f *fixture, q object, start <-chan struct{}) <-chan int {
	t.Helper()
	q["proof"] = f.call(t, workflowRoot+"preview", q, 200)["proof"]
	raw, err := json.Marshal(q)
	ensure(t, err)
	req := httptest.NewRequest("POST", "/admin/v1/"+workflowRoot+"change", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+f.token)
	result := make(chan int, 1)
	go func() {
		out := httptest.NewRecorder()
		<-start
		f.http.ServeHTTP(out, req)
		result <- out.Code
	}()
	return result
}

// TestWorkflowConcurrent 同一张待审原单只能有一个终态。
func TestWorkflowConcurrent(t *testing.T) {
	p := workSetup(t)
	r := p.submit(t)
	start := make(chan struct{})
	a := workPending(t, p.owner, workStep(workInspect(t, p.owner, r), "WITHDRAW"), start)
	b := workPending(t, p.checker, workStep(workInspect(t, p.checker, r), "APPROVE"), start)
	close(start)
	one, two := <-a, <-b
	if (one == 200) == (two == 200) || one >= 500 || two >= 500 {
		t.Fatal(one, two)
	}
	ctx := viewer.NewSystemViewerContext(t.Context())
	s := p.db.Client.HcmRevision.Query().OnlyX(ctx)
	if (s.ApprovalState == "APPROVED") != (two == 200) || (s.ApprovalState == "WITHDRAWN") != (one == 200) {
		t.Fatal("回执和终态不一致")
	}
}

// TestWorkflowLegacy 已切换的组织事项不得通过旧外部审批材料跳过工作台。
func TestWorkflowLegacy(t *testing.T) {
	p := workSetup(t)
	v := p.call(t, treeRoute, nil, 200)
	if sizeOf(v["approvals"]) != 0 {
		t.Fatal("同事项存在第二条写入入口")
	}
}

// TestWorkflowUnknown 模拟实际生效时故障，原请求号禁止重新派发。
func TestWorkflowUnknown(t *testing.T) {
	p := workSetup(t)
	r := p.approve(t, p.submit(t))
	failed := p.breakExecution()
	q := workStep(r, "DISPATCH")
	result := workConfirm(t, p.owner, q)
	if result["execution"] != "CHECKING" || !failed.Load() {
		t.Fatal("未保留待查状态", result)
	}
	if p.owner.call(t, workflowRoot+"change", q, 200)["execution"] != "CHECKING" {
		t.Fatal("重复派发")
	}
	onlyDirectoryRows(t, p.fixture, "org-units", 3)
	p.recover(t, r)
}

// recover 确认未执行后，独立处置人恢复再重新派发。
func (p *workPair) recover(t *testing.T, r object) {
	t.Helper()
	check := workStep(workInspect(t, p.owner, r), "CHECK")
	if got := workConfirm(t, p.owner, check); got["execution"] != "BLOCKED" {
		t.Fatal("结果核对错误", got)
	}
	restore := workStep(workInspect(t, p.checker, r), "RESTORE")
	if got := workConfirm(t, p.checker, restore); got["execution"] != "READY" {
		t.Fatal("恢复指令错误", got)
	}
	start := make(chan struct{})
	q := workStep(workInspect(t, p.owner, r), "DISPATCH")
	a := workPending(t, p.owner, q, start)
	b := workPending(t, p.owner, q, start)
	close(start)
	if one, two := <-a, <-b; one != 200 || two != 200 {
		t.Fatal("同号未获原受理回执", one, two)
	}
	onlyDirectoryRows(t, p.fixture, "org-units", 4)
}

// breakExecution 只注入一次生效审计故障。
func (p *workPair) breakExecution() *atomic.Bool {

	var failed atomic.Bool
	p.db.Client.HcmEvent.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if code, _ := m.Field("event_code"); code == "ORG_APPROVED" && !failed.Swap(true) {
				return nil, errors.New("模拟生效审计失败")
			}
			return next.Mutate(ctx, m)
		})
	})
	return &failed
}
