// 调动按生效日一次切段，范围、名额与责任独立核对。
package server_test

import (
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// TestPERTransferStores 十五日仍在甲店，十六日起仅能从乙店获权后查看。
func TestPERTransferStores(t *testing.T) {
	a := transferSetup(t, true)
	a.allowPeriod(t, "", "")
	out := a.authorize(t, "co1", a.day)
	cmd := entryAction(out, "DISPATCH")
	got := approvalConfirm(t, a.reader, cmd)
	if got["execution"] != "APPLIED" {
		t.Fatal("调动未生效", got["execution"], got["issue"])
	}
	// 重启后回放同一指令不得再次切段。
	restartPersonnel(t, a.reader)
	a.reader.call(t, approvalPath+"change", cmd, 200)
	a.contiguous(t)
	// 重启后接收店审批人须重新登录并替换旧会话。
	a.checker = perLoginHTTP(t, a.fixture, a.checker.login)
	a.stores(t)
}

// authorize 审批预览须能核对前后岗位和工资组。
func (a *transferEnv) authorize(t *testing.T, to string, at time.Time) object {
	t.Helper()
	q := a.source(t, to, at)
	saved := a.reader.call(t, transferPath+"create", q, 200)
	if saved["caseId"] != a.reader.call(t, transferPath+"create", q, 200)["caseId"] {
		t.Fatal("重复暂存")
	}
	row := approvalConfirm(t, a.reader, approvalAction(saved, "SUBMIT"))
	row = a.receive15(t, row)
	// 审批人需要同时看到两店的依据。
	review := approvalAction(row, "APPROVE")
	preview := a.checker.call(t, approvalPath+"preview", review, 200)
	from, ok := preview["transferFrom"].(map[string]any)
	dest, yes := preview["transferTo"].(map[string]any)
	if !ok || !yes || from["position"] != "post1" || dest["position"] != "post2" || dest["payGroup"] != "pay2" {
		t.Fatal("缺调动前后依据")
	}
	return approvalConfirm(t, a.checker, review)
}

// contiguous 关系和人员未复制，原分配与占用在同一天接续。
func (a *transferEnv) contiguous(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmPerPerson.Query().CountX(ctx) != 1 || db.HcmPerEmployment.Query().CountX(ctx) != 1 || db.HcmPerSegment.Query().CountX(ctx) != 2 {
		t.Fatal("重复或缺失主职")
	}
	left := db.HcmPerSegment.Query().Where(hcmpersegment.OrgID(4001)).OnlyX(ctx)
	right := db.HcmPerSegment.Query().Where(hcmpersegment.OrgID(4002)).OnlyX(ctx)
	if left.ValidUntil == nil || !left.ValidUntil.Equal(a.day) || !right.ValidFrom.Equal(a.day) || right.ShareKey != left.ShareKey || right.PayorKey != "co1" {
		t.Fatal("期间、份额或发薪方错误")
	}
	// 真实实占不能翻倍。
	old := db.HcmPerSeat.Query().Where(hcmperseat.SegmentID(left.ID)).OnlyX(ctx)
	next := db.HcmPerSeat.Query().Where(hcmperseat.SegmentID(right.ID)).OnlyX(ctx)
	if old.State != "RELEASED" || old.ValidUntil == nil || !old.ValidUntil.Equal(a.day) || next.State != "USED" || next.UnitKey != "unit2" {
		t.Fatal("名额未转移")
	}
}

// stores 调动不自动授予接收店名册。
func (a *transferEnv) stores(t *testing.T) {
	t.Helper()
	q := object{"day": a.day.AddDate(0, 0, -1).Format(time.DateOnly), "employmentNo": a.job}
	if oneRoster(t, rosterQuery(t, a.reader, q))["position"] != "post1" {
		t.Fatal("十五日原职应可见")
	}
	q["day"] = a.day.Format(time.DateOnly)
	if sizeOf(rosterQuery(t, a.reader, q)["items"]) != 0 {
		t.Fatal("调动自动获权")
	}
	// 第二名独立登录的管理人仅获接收店名册，回查旧店也不可见。
	a.transferGrant(t, a.account, "roster", "b")
	a.receivingManager(t)
	a.transferGrant(t, a.userID, "roster", "b")
	if oneRoster(t, rosterQuery(t, a.reader, q))["position"] != "post2" {
		t.Fatal("十六日缺接收店任职")
	}
}

// receivingManager 只有接收店授权的用户，调店前一日查不到原店任职。
func (a *transferEnv) receivingManager(t *testing.T) {
	t.Helper()
	q := object{"day": a.day.Format(time.DateOnly), "employmentNo": a.job}
	if oneRoster(t, rosterQuery(t, a.checker, q))["position"] != "post2" {
		t.Fatal("接收店缺少新职")
	}
	q["day"] = a.day.AddDate(0, 0, -1).Format(time.DateOnly)
	if sizeOf(rosterQuery(t, a.checker, q)["items"]) != 0 {
		t.Fatal("接收店看到了原店任职")
	}
}

// TestPERTransferAppointment 已批准但尚未执行的晋级不得因跨雇主转移而失效。
func TestPERTransferAppointment(t *testing.T) {
	a := transferSetup(t, true)
	a.allowPeriod(t, "", "")
	a.transferGrant(t, a.userID, "promote", "a")
	a.transferGrant(t, a.account, "term_approve", "a")
	a.publishTerms(t)
	a.termApproved(t, a.termSource(t, "GRADE", "rank-02", 1))
	// 锁期依据没有列明时，也须反查流程中真实在途的后续申请。
	saved := a.reader.call(t, transferPath+"create", a.source(t, "co2", a.day), 200)
	a.reader.call(t, approvalPath+"preview", approvalAction(saved, "SUBMIT"), 409)
}
