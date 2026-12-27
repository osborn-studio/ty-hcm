// 从正式工作直接办理离职，不插入离职政策、审批原单或登记。
package server_test

import (
	"bytes"
	"crypto/rand"
	"fmt"
	m "go-wind-admin/app/admin/service/internal/data/ent/hcmperhandoff"
	"maps"
	"slices"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/server"
	"go-wind-admin/pkg/entgo/viewer"
)

const issuePath50 = "enterprise-personnel/exits/issue"

// issueEnv50 正常入职后，由另一名 HR 确认。
func issueEnv50(t *testing.T) *closing0017 {
	t.Helper()
	a := setupTermCatalog(t, exitClosingItems)
	originalUse0033(t, a)
	officer := a.approvalAgent(t, "confirm_exit", "exit")
	perDirect(t, a.fixture, a.userID, "exit")
	perDirect(t, a.fixture, a.account, "exit_approve")
	// 直接办理不预置核准离职或原单的期间政策。
	a.call(t, exitPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	installPool0015(t, a.fixture)
	// 两个实际会话使用同一企业的独立合成密钥。
	issueVault50(t, a.reader, officer)
	return &closing0017{termEnv: a, officer: officer}
}

// issueVault50 用实际 HTTP 服务装配合成密封设施。
func issueVault50(t *testing.T, accounts ...*fixture) {
	t.Helper()
	keys, err := data.LoadPersonnelKeys(vaultFile19(t, vaultRows19()))
	ensure(t, err)
	for _, f := range accounts {
		f.http = server.NewPersonnelHTTP(f.platform, f.db.Client, keys)
	}
}

// issueInput50 不接受批准号、参与人、回执或当前状态。
func (a *closing0017) issueInput50(t *testing.T) object {
	t.Helper()
	job := a.db.Client.HcmPerEmployment.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	return object{"requestId": rand.Text(), "objectId": "a", "employmentNo": job.EmploymentNo, "expectedVersion": fmt.Sprint(job.Version),
		"lastDay": a.day.AddDate(0, 0, -1).Format(time.DateOnly), "reason": "CONTRACT_END", "explanation": "合成到期说明"}
}

// TestPER0050Issue 从在册工作建稿，经正式审批和模拟实际停权回执，重放确认只生效一次。
func TestPER0050Issue(t *testing.T) {
	a := issueEnv50(t)
	q := a.issueInput50(t)
	draft := a.reader.call(t, issuePath50, q, 200)
	if a.reader.call(t, issuePath50, q, 200)["caseId"] != draft["caseId"] {
		t.Fatal("重复建稿")
	}
	q["explanation"] = "不同说明"
	a.reader.call(t, issuePath50, q, 409)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmPerDocket.Query().OnlyX(ctx).Kind != "EXIT" || db.HcmPerExitCurrent.Query().ExistX(ctx) {
		t.Fatal("未登记或提前写入安排")
	}
	a.completeIssue50(t, draft)
}

// completeIssue50 只有终审通过后才登记截止，实际停权前无法确认。
func (a *closing0017) completeIssue50(t *testing.T, draft object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	action := entryAction(ready, "CONFIRM_EXIT")
	a.officer.call(t, approvalPath+"preview", action, 409)
	a.actualCut51(t)
	approvalConfirm(t, a.officer, action)
	a.officer.call(t, approvalPath+"change", action, 200)
	if db.HcmPerExitCurrent.Query().OnlyX(ctx).State != "CONFIRMED" || db.HcmPerHandoff.Query().CountX(ctx) != 7 {
		t.Fatal("正式离职未结清")
	}
}

// TestPER0050IssueRace 两位各自获权的经办人同时发起，同一工作只保留唯一受理。
func TestPER0050IssueRace(t *testing.T) {
	a := issueEnv50(t)
	start := make(chan struct{})
	results := make(chan int, 2)
	for _, f := range []*fixture{a.reader, a.officer} {
		q := a.issueInput50(t)
		go func() { <-start; results <- personnelHTTPCode(t, f, issuePath50, q) }()
	}
	// 不接受双成功或两人都失败。
	close(start)
	codes := []int{<-results, <-results}
	slices.Sort(codes)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if !slices.Equal(codes, []int{200, 409}) || db.HcmPerDocket.Query().CountX(ctx) != 1 || db.HcmRevision.Query().Where(hcmrevision.FormKey("exit")).CountX(ctx) != 1 {
		t.Fatal("同一工作并发受理结果异常", codes)
	}
}

// TestPER0050IssueFields 原因、说明和手工交接须按原工作核实，不接受审批内容或人造状态。
func TestPER0050IssueFields(t *testing.T) {
	a := issueEnv50(t)
	q := a.issueInput50(t)
	for key, val := range (object{"reason": "BAD", "explanation": "", "approvalId": "1", "submitter": "m1", "state": "APPROVED", "handovers": []object{{"title": "交还", "owner": "m1", "note": "测试"}}}) {
		bad := maps.Clone(q)
		bad[key] = val
		a.reader.call(t, issuePath50, bad, 400)
	}
	bad := maps.Clone(q)
	bad["expectedVersion"] = "200"
	a.reader.call(t, issuePath50, bad, 409)
	// 自填完成和未完各一项，不允许顶替七项系统核查。
	q["handovers"] = []object{{"title": "归还设备", "owner": "m2", "completed": true, "note": "已归还"}, {"title": "交接工单", "owner": "m2", "completed": false, "note": "另日完成"}}
	draft := a.reader.call(t, issuePath50, q, 200)
	a.customHandover50(t, draft)
}

// customHandover50 回查未密封数据不得带出说明，已完成的自填事项不再发出待办。
func (a *closing0017) customHandover50(t *testing.T, draft object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	row := db.HcmRevision.Query().Where(hcmrevision.FormKey("exit")).OnlyX(ctx)
	for _, s := range []string{"归还设备", "另日完成", "合成到期说明"} {
		if bytes.Contains(row.Payload, []byte(s)) || bytes.Contains(db.HcmPerDocket.Query().OnlyX(ctx).Form, []byte(s)) {
			t.Fatal("说明泄露")
		}
	}
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	a.actualCut51(t)
	approvalConfirm(t, a.officer, entryAction(ready, "CONFIRM_EXIT"))
	// 自填完成不能替系统清账。
	if db.HcmPerHandoff.Query().Where(m.Kind("CUSTOM"), m.State("CONFIRMED"), m.OwnerKey("m2")).CountX(ctx) != 1 || db.HcmPerFollowup.Query().CountX(ctx) != 8 {
		t.Fatal("手工交接或待核结果不符")
	}
}
