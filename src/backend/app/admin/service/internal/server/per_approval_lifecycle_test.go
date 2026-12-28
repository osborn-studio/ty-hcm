// 退回、撤回、重新送审及并发竞争通过独立账号验证。
package server_test

import (
	"crypto/rand"
	"go-wind-admin/pkg/entgo/viewer"
	"net/http/httptest"
	"slices"
	"testing"
)

// submitApproval 发布唯一审核人并送审。
func (a *approvalEnv) submitApproval(t *testing.T) object {
	t.Helper()
	return a.submitEntry(t, a.completeEntry(t, true))
}

// submitEntry 从已填写的原单送审，观察日由夹具明确选定。
func (a *approvalEnv) submitEntry(t *testing.T, saved object) object {
	t.Helper()
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	return approvalConfirm(t, a.reader, approvalAction(saved, "SUBMIT"))
}

// pendingAction 取得指定操作者的当前预览依据。
func pendingAction(t *testing.T, f *fixture, q object) object {
	t.Helper()
	preview := f.call(t, approvalPath+"preview", q, 200)
	q["requestId"], q["proof"] = rand.Text(), preview["proof"]
	return q
}

// TestPERApprovalDesk 只有实际独立审批人可见待办，并在原权限撤销后消失。
func TestPERApprovalDesk(t *testing.T) {
	a := approvalSetup(t)
	out := a.submitApproval(t)
	q := object{"tab": "pending"}
	list := a.checker.call(t, approvalPath+"desk", q, 200)
	if list["pending"] != "1" || sizeOf(list["items"]) != 1 {
		t.Fatal("未显示独立待办")
	}
	own := a.reader.call(t, approvalPath+"desk", q, 200)
	if sizeOf(own["items"]) != 0 {
		t.Fatal("经办人看到自审入口")
	}
	// 预览后撤权不得继续办理或保留原审批事项。
	change := pendingAction(t, a.checker, approvalAction(out, "APPROVE"))
	a.revokeApproval(t)
	a.checker.call(t, approvalPath+"change", change, 403)
	after := a.checker.call(t, approvalPath+"desk", q, 200)
	if sizeOf(after["items"]) != 0 {
		t.Fatal("撤权后仍返回审批事项")
	}
}

// revokeApproval 实际管理操作收回原直授，不更改人员绑定。
func (a *approvalEnv) revokeApproval(t *testing.T) {
	t.Helper()
	revoke := directRequest(t, a.fixture, a.account, "REVOKE")
	revoke["recordId"], revoke["recordVersion"] = a.grant["id"], a.grant["version"]
	directCommit(t, a.fixture, revoke)
}

// TestPERApprovalReturn 退回后保留原稿，重送只能建立下一修订。
func TestPERApprovalReturn(t *testing.T) {
	a := approvalSetup(t)
	out := a.submitApproval(t)
	stale := pendingAction(t, a.checker, approvalAction(out, "APPROVE"))
	q := approvalAction(out, "RETURN")
	q["reason"] = "请更正到岗日"
	returned := approvalConfirm(t, a.checker, q)
	a.checker.call(t, approvalPath+"change", q, 200)
	a.released(t, "RETURNED")
	// 新修订不覆盖原件。旧审批凭据不能用于新版本。
	fresh := approvalConfirm(t, a.reader, approvalAction(returned, "REVISE"))
	if fresh["revisionNo"] != "2" || fresh["version"] != "1" || fresh["state"] != "DRAFT" || fresh["segmentNo"] != out["segmentNo"] {
		t.Fatal("重送没有保留原单和段号")
	}
	a.checker.call(t, approvalPath+"change", stale, 409)
	a.checkRevision(t, fresh)
}

// checkRevision 旧修订原件仍在，新提交独立冻结。
func (a *approvalEnv) checkRevision(t *testing.T, fresh object) {
	t.Helper()
	q := matchRequest()
	q["revisionId"], q["revisionNo"], q["expectedVersion"] = fresh["revisionId"], fresh["revisionNo"], fresh["version"]
	draft := a.reader.call(t, draftPath+"read", q, 200)
	if draft["data"].(object)["staffNo"] != "0007" || sizeOf(draft["materials"]) != 1 {
		t.Fatal("重送丢弃了原稿或引用")
	}
	// 再次送审独立建立受理记录。
	again := approvalConfirm(t, a.reader, approvalAction(fresh, "SUBMIT"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if again["state"] != "PENDING" || db.HcmRevision.Query().CountX(ctx) != 2 || db.HcmPerSeat.Query().CountX(ctx) != 2 {
		t.Fatal("新修订未单独预占")
	}
}

// released 回读已释放记录，不允许重试再次推进版本。
func (a *approvalEnv) released(t *testing.T, state string) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	s := db.HcmPerSeat.Query().OnlyX(ctx)
	r := db.HcmRevision.Query().OnlyX(ctx)
	if r.ApprovalState != state || s.State != "RELEASED" || s.Version != 2 || s.ReleasedAt == nil || db.HcmExecution.Query().CountX(ctx) != 0 {
		t.Fatal("原单未正确释放")
	}
}

// TestPERApprovalWithdraw 原提交人撤回后重放只释放一次。
func TestPERApprovalWithdraw(t *testing.T) {
	a := approvalSetup(t)
	q := approvalAction(a.submitApproval(t), "WITHDRAW")
	approvalConfirm(t, a.reader, q)
	a.reader.call(t, approvalPath+"change", q, 200)
	a.released(t, "WITHDRAWN")
}

// TestPERApprovalRace 两个独立账号基于相同旧版本同时审批与撤回。
func TestPERApprovalRace(t *testing.T) {
	a := approvalSetup(t)
	out := a.submitApproval(t)
	first := pendingAction(t, a.reader, approvalAction(out, "WITHDRAW"))
	second := pendingAction(t, a.checker, approvalAction(out, "APPROVE"))
	a.compete(t, first, second)
	a.checkRace(t)
}

// compete 对两个账户同时开放独立回环请求。
func (a *approvalEnv) compete(t *testing.T, first, second object) {
	t.Helper()
	srv := httptest.NewServer(a.http)
	defer srv.Close()
	// 实际走回环 HTTP。
	start := make(chan struct{})
	results := make(chan int, 2)
	run := func(f *fixture, q object) {
		<-start
		code, _ := personnelPost(srv, f.token, approvalPath+"change", q)
		results <- code
	}
	// 同时发放同一版本的两份操作请求。
	go run(a.reader, first)
	go run(a.checker, second)
	close(start)
	codes := []int{<-results, <-results}
	slices.Sort(codes)
	if !slices.Equal(codes, []int{200, 409}) {
		t.Fatal(codes)
	}
}

// checkRace 待办、执行和预占必须与唯一获胜动作相符。
func (a *approvalEnv) checkRace(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	v := db.HcmRevision.Query().OnlyX(ctx)
	if v.ApprovalState == "WITHDRAWN" {
		a.released(t, "WITHDRAWN")
		return
	}
	if v.ApprovalState != "APPROVED" || db.HcmExecution.Query().CountX(ctx) != 1 || db.HcmPerSeat.Query().OnlyX(ctx).State != "HELD" {
		t.Fatal("并发发生重复处理")
	}
}
