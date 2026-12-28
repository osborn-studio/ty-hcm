// 第 7、8 批合并线联合场景：跨公司离职、已签发后离职调薪、实到终止重开和锁期取消。
package server_test

import (
	"context"
	"crypto/rand"
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperaccesslink"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpay"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersliceproof"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/server"
	"go-wind-admin/pkg/entgo/viewer"
)

// crossFacts78 记录另一公司工作的事实，离职后必须逐项保持不变。
type crossFacts78 struct {
	jobVer, segID, segVer, seatID, seatVer, useID, useVer int64
	links                                                 int
}

// same 另一份工作的版本和有效引用全部一致。
func (f crossFacts78) same(t *testing.T, got crossFacts78) {
	t.Helper()
	if got != f {
		t.Fatal("另一份工作事实被改动", f, got)
	}
}

// jobState78 只读另一公司工作的当前主岗、实占、工作主号和有效授权链接。
func jobState78(t *testing.T, db *ent.Client, ctx context.Context, id int64) crossFacts78 {
	t.Helper()
	job := db.HcmPerEmployment.GetX(ctx, id)
	seg := db.HcmPerSegment.Query().Where(hcmpersegment.EmploymentID(id), hcmpersegment.ReplacedByIsNil()).OnlyX(ctx)
	seat := db.HcmPerSeat.Query().Where(hcmperseat.SegmentID(seg.ID), hcmperseat.State("USED"), hcmperseat.SupersededByIsNil()).OnlyX(ctx)
	use := db.HcmPerStaffUse.Query().Where(hcmperstaffuse.EmploymentID(id), hcmperstaffuse.Role("WORK"), hcmperstaffuse.ReplacedByIsNil()).OnlyX(ctx)
	links := db.HcmPerAccessLink.Query().Where(hcmperaccesslink.EmploymentID(id), hcmperaccesslink.EndedAtIsNil()).CountX(ctx)
	return crossFacts78{job.Version, seg.ID, seg.Version, seat.ID, seat.Version, use.ID, use.Version, links}
}

// crossExit78 同一自然人在两家公司各有正式工作，只对第一份办理离职。
type crossExit78 struct {
	x      *formal0037
	first  *formalExit52
	second int64
}

// TestPER0079JointCrossCompanyExit 一份工作离职不能结束另一公司的在职工作或授权。
func TestPER0079JointCrossCompanyExit(t *testing.T) {
	c := crossExitSetup78(t)
	db, ctx := c.x.db.Client, c.x.ctx
	before := jobState78(t, db, ctx, c.second)
	c.first.issue52(t)
	c.first.confirm51(t)
	now := db.HcmPerEmployment.GetX(ctx, c.first.job.ID)
	if now.ExitRef == nil || now.ValidUntil == nil || !now.ValidUntil.Equal(c.first.last.AddDate(0, 0, 1)) {
		t.Fatal("第一份工作未按批准日截止")
	}
	other := db.HcmPerEmployment.GetX(ctx, c.second)
	if other.ExitRef != nil || other.ValidUntil != nil {
		t.Fatal("另一公司工作被误结束")
	}
	before.same(t, jobState78(t, db, ctx, c.second))
}

// crossExitSetup78 先办完两份正式入职，再为第一份工作发布离职规则和独立授权。
func crossExitSetup78(t *testing.T) *crossExit78 {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Extend: formalExitCatalog52})
	first := x.employ0037(t, formalApplicant0037{})
	second := x.employ0037(t, formalApplicant0037{Company: "co2", Existing: first.PersonID})
	e := &formalExit52{formal0037: x, job: first, last: first.ValidFrom.AddDate(0, 0, 1)}
	grantExit78(t, e)
	e.publishExit52(t)
	return &crossExit78{x: x, first: e, second: second.ID}
}

// grantExit78 离职发起、审批和专用确认分别授予独立动作。
func grantExit78(t *testing.T, e *formalExit52) {
	t.Helper()
	for _, act := range []string{"exit", "reschedule_exit", "cancel_exit"} {
		e.grant52(t, e.maker.User.UserID, act)
	}
	e.grant52(t, e.account, "exit_approve")
	e.grant52(t, e.account, "confirm_exit")
}

// signedExitCatalog78 同一空库同时启用第 7 批异动和第 8 批离职目录。
func signedExitCatalog78(items []object) []object {
	return formalExitCatalog52(moveCatalog7(items))
}

// signedExit78 同一份正式工作上同时具备调薪和离职办理资格。
type signedExit78 struct {
	x *formal0037
	m *formalMove7
	e *formalExit52
}

// signedExitSetup78 正式入职后授予异动、工资和离职独立权限并发布对应规则。
func signedExitSetup78(t *testing.T) *signedExit78 {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Extend: signedExitCatalog78})
	job := x.employ0037(t, formalApplicant0037{})
	m := formalMove78(t, x, job)
	e := &formalExit52{formal0037: x, job: job, last: job.ValidFrom.AddDate(0, 0, 1)}
	grantExit78(t, e)
	e.publishExit52(t)
	m.term7(t, "pay_change")
	return &signedExit78{x: x, m: m, e: e}
}

// formalMove78 复用正式工资密钥和独立执行人装配异动办理。
func formalMove78(t *testing.T, x *formal0037, job *ent.HcmPerEmployment) *formalMove7 {
	t.Helper()
	m := &formalMove7{formal0037: x, job: job, entry: job.ValidFrom}
	m.officer = x.approvalAgent(t)
	m.grant7(t, m.officer, "term_execute", "a")
	m.officer = perLoginHTTP(t, x.fixture, m.officer.login)
	for _, u := range []*fixture{x.reader, x.checker, m.officer} {
		u.http = server.NewPersonnelHTTP(u.platform, x.db.Client, x.keys)
	}
	return m
}

// TestPER0079JointSignedExitAndRaise 已签发工资片后同一工作的调薪和离职按先后办理互不破坏。
func TestPER0079JointSignedExitAndRaise(t *testing.T) {
	t.Run("调薪后离职", signedRaiseThenExit78)
	t.Run("离职后调薪", signedExitThenRaise78)
}

// signedRaiseThenExit78 先按签发引用保留原待遇另立当前行，再离职并保留签发工作主号。
func signedRaiseThenExit78(t *testing.T) {
	c := signedExitSetup78(t)
	// 保证签发片越过离职截止，即使入职恰逢月末。
	use := c.m.signedUse48(t, c.m.entry.AddDate(0, 0, 5))
	old := signedOldPay78(t, c.m)
	raiseSigned78(t, c.m)
	checkSignedRaise78(t, c.m, old)
	c.m.reload7()
	c.e.job, c.e.last = c.m.job, c.m.entry.AddDate(0, 0, 3)
	c.m.advance7(t, 2)
	c.e.issue52(t)
	c.e.confirm51(t)
	checkSignedExit78(t, c, use, old)
}

// signedExitThenRaise78 离职生效后同一工作不得再调薪，签发引用和待遇保持原样。
func signedExitThenRaise78(t *testing.T) {
	c := signedExitSetup78(t)
	// 保证签发片越过离职截止，即使入职恰逢月末。
	use := c.m.signedUse48(t, c.m.entry.AddDate(0, 0, 5))
	c.e.issue52(t)
	c.e.confirm51(t)
	c.m.reload7()
	c.m.advance7(t, 5)
	q := c.m.action7(5)
	q["kind"], q["amount"] = "PAY", "12947.58"
	c.m.reader.call(t, movePath44, q, 409)
	checkSignedUntouched78(t, c.m, use)
}

// signedOldPay78 签发引用登记时使用的首笔当前待遇。
func signedOldPay78(t *testing.T, m *formalMove7) *ent.HcmPerPay {
	t.Helper()
	return m.db.Client.HcmPerPay.Query().Where(hcmperpay.EmploymentID(m.job.ID), hcmperpay.ReplacedByIsNil()).Order(ent.Asc(hcmperpay.FieldID)).FirstX(m.ctx)
}

// raiseSigned78 按正式入口提交并执行隔日调薪。
func raiseSigned78(t *testing.T, m *formalMove7) {
	t.Helper()
	m.advance7(t, 1)
	q := m.action7(1)
	q["kind"], q["amount"] = "PAY", "12947.58"
	m.apply7(t, m.send7(t, movePath44, q))
}

// checkSignedRaise78 原签发待遇保持开放期间，当前行按生效日另立且引用未回填。
func checkSignedRaise78(t *testing.T, m *formalMove7, old *ent.HcmPerPay) {
	t.Helper()
	db, ctx := m.db.Client, m.ctx
	before := db.HcmPerPay.GetX(ctx, old.ID)
	cur := db.HcmPerPay.Query().Where(hcmperpay.EmploymentID(m.job.ID), hcmperpay.ReplacedByIsNil(), hcmperpay.ValidUntilIsNil()).OnlyX(ctx)
	day := old.ValidFrom.AddDate(0, 0, 1)
	if before.ValidUntil != nil || before.ReplacedBy == nil || cur.ID == before.ID || !cur.ValidFrom.Equal(day) {
		t.Fatal("签发引用待遇被改期或未另立当前行")
	}
	if db.HcmPerSliceProof.Query().Where(hcmpersliceproof.PayID(before.ID)).CountX(ctx) == 0 || db.HcmPerSliceProof.Query().Where(hcmpersliceproof.PayID(cur.ID)).ExistX(ctx) {
		t.Fatal("签发引用被删除或回填到新待遇")
	}
}

// checkSignedExit78 离职只改当前行，已签发的工作主号、待遇及引用保持原期间。
func checkSignedExit78(t *testing.T, c *signedExit78, use *ent.HcmPerStaffUse, old *ent.HcmPerPay) {
	t.Helper()
	db, ctx := c.x.db.Client, c.x.ctx
	// 原工作主号保留为签发引用，离职另立从次日截止的当前片。
	origUse := db.HcmPerStaffUse.GetX(ctx, use.ID)
	if origUse.ValidUntil != nil || origUse.ReplacedBy == nil {
		t.Fatal("已签发工资片引用的工作主号被改期")
	}
	// 当前工号片必须由原工作延续，不能替代或改写原签发行。
	cur := db.HcmPerStaffUse.Query().Where(hcmperstaffuse.EmploymentID(c.m.job.ID), hcmperstaffuse.Role("WORK"), hcmperstaffuse.ReplacedByIsNil()).OnlyX(ctx)
	end := c.e.last.AddDate(0, 0, 1)
	if cur.ID == origUse.ID || cur.ValidUntil == nil || !cur.ValidUntil.Equal(end) {
		t.Fatal("离职未另立截止当前的工号片")
	}
	// 原工作引用和原签发待遇均保持原期间，不被离职改写。
	if db.HcmPerSliceProof.Query().Where(hcmpersliceproof.UseID(origUse.ID)).CountX(ctx) == 0 {
		t.Fatal("原签发工作主号引用被删除")
	}
	if pay := db.HcmPerPay.GetX(ctx, old.ID); pay.ValidUntil != nil || pay.ReplacedBy == nil {
		t.Fatal("离职改写了原签发待遇")
	}
}

// checkSignedUntouched78 已离职工作拒绝调薪后签发引用和待遇数量保持原样。
func checkSignedUntouched78(t *testing.T, m *formalMove7, use *ent.HcmPerStaffUse) {
	t.Helper()
	db, ctx := m.db.Client, m.ctx
	origUse := db.HcmPerStaffUse.GetX(ctx, use.ID)
	job := db.HcmPerEmployment.GetX(ctx, m.job.ID)
	if job.ExitRef == nil || origUse.ValidUntil != nil {
		t.Fatal("已离职工作再次调薪")
	}
	if db.HcmPerPay.Query().Where(hcmperpay.EmploymentID(m.job.ID)).CountX(ctx) != 1 {
		t.Fatal("离职后误生成新待遇")
	}
}

// TestPER0079JointAttendanceReissue 实到后经独立终止关闭原单，再重开的新单独立于原记录。
func TestPER0079JointAttendanceReissue(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: followupHandleExtend})
	a := x.waiting0043(t)
	report := a.arrivalRow42(t, a.report42(t, a.before.BusinessDate.Format(time.DateOnly), "45"))
	x.closeAttendance78(t, a, x.attendance0043(t, a, report))
	b := a.blocked0043(t)
	q := endRequest(b)
	q["reason"] = "已到店但未生效，原经办绑定永久结束"
	x.closed0043(t, a, q)
	// 原独立终止人再获重开与核对资格，其他账号不能代为重开。
	id := x.db.Client.User.Query().Where(user.Username(a.officer.login["username"].(string))).OnlyIDX(x.ctx)
	perDirect(t, x.fixture, id, "verify")
	old := x.db.Client.HcmPerDocket.GetX(x.ctx, a.docket.ID)
	reissueAttendance78(t, x, a.officer, old)
	if x.db.Client.HcmPerArrival.Query().Where(hcmperarrival.CaseID(a.docket.CaseID), hcmperarrival.Kind("REPORT")).CountX(x.ctx) != 1 {
		t.Fatal("实到记录未保留")
	}
}

// closeAttendance78 绑定结束前由当日登记的责任人核清出勤，原单终止不能替代本人办结。
func (x *formal0037) closeAttendance78(t *testing.T, a *registeredExecution, id int64) {
	t.Helper()
	perDirect(t, x.fixture, float64(x.maker.User.UserID), "handle")
	item := findItem43(t, x.reader, a.docket.CaseID, id)
	q := object{"caseId": fmt.Sprint(a.docket.CaseID), "followupId": item["id"], "expectedEdition": item["edition"],
		"expectedVersion": item["version"], "proofRef": "attendance-confirmed", "requestId": rand.Text()}
	if postFollowup38(t, x.reader, followupCall38{"close", q}, 200)["status"] != "CLOSED" {
		t.Fatal("报到的出勤交接未办结")
	}
}

// reissueAttendance78 原经办绑定已结束，由获重开资格的处置人按原单结束版另发新单。
func reissueAttendance78(t *testing.T, x *formal0037, other *fixture, old *ent.HcmPerDocket) {
	t.Helper()
	q := reissueRequest43(old)
	q["endVersion"] = fmt.Sprint(old.Version - 1)
	other.call(t, reissuePath43, q, 409)
	q = reissueRequest43(old)
	x.checker.call(t, reissuePath43, q, 403)
	got := other.call(t, reissuePath43, q, 200)
	if again := other.call(t, reissuePath43, reissueRequest43(old), 200); again["newCaseId"] != got["newCaseId"] {
		t.Fatal("重开连点重复建单")
	}
	x.verifyReissue43(t, old, got)
}

// TestPER0079JointCancelBeforeBlock 已启锁未登记受阻仍可双人取消，登记受阻后旧取消确认失效。
func TestPER0079JointCancelBeforeBlock(t *testing.T) {
	t.Run("首签后启锁仍可取消", cancelWhileLocked78)
	t.Run("受阻后旧确认失效", blockWinsCancel78)
}

// cancelWhileLocked78 首签后企业锁启用但未登记受阻，双人取消仍完成且不解锁。
func cancelWhileLocked78(t *testing.T) {
	a := move0017(t)
	waiting := approvalConfirm(t, a.checker, cancel0017(a.ready, "CANCEL"))
	a.lock(t)
	a.cancelWhileLocked(t, waiting)
}

// blockWinsCancel78 实际登记受阻后待生效取消作废，不能凭旧确认关单。
func blockWinsCancel78(t *testing.T) {
	a := move0017(t)
	waiting := approvalConfirm(t, a.checker, cancel0017(a.ready, "CANCEL"))
	stale := pendingAction(t, a.officer, cancel0017(waiting, "CONFIRM_CANCEL"))
	a.lock(t)
	blocked := approvalConfirm(t, a.officer, entryAction(waiting, "BLOCK"))
	a.blocked(t, blocked)
	a.officer.call(t, approvalPath+"change", stale, 409)
	ctx := viewer.NewSystemViewerContext(t.Context())
	if a.db.Client.HcmPerDecision.Query().OnlyX(ctx).State != "INVALID" {
		t.Fatal("受阻后未作废待生效取消")
	}
}
