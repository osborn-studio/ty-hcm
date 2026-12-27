// 0044 转正只从同一工作试用到正式。空库正式建档、送审、审批、确认，不插期间轴。
package server_test

import (
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpay"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperterm"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/server"
)

// moveCatalog44 沿用第 7 批异动目录，另加转正与主岗变更两项独立动作。
func moveCatalog44(items []object) []object {
	rows := moveCatalog7(items)
	stores := rows[0]["objects"].([]object)
	// 转正只写状态轴，主岗变更只写调动选择，两者审批与执行分别授权。
	rows = append(rows, catalogItem44("regularize", "试用转正", termWrite44(), stores))
	return companyLeaves44(append(rows, transferItems44(stores)...))
}

// termWrite44 转正只写状态轴的送审表单。
func termWrite44() object {
	return object{"fields": object{"employmentNo": []string{"read"}, "effectiveOn": []string{"read"}, "term": []string{"write"}},
		"states": []string{"DRAFT"}, "flow": "submit", "node": "submit"}
}

// catalogItem44 组装单个动作的目录项，对象范围由调用方给出。
func catalogItem44(action, name string, profile object, stores any) object {
	return object{"id": "per." + action, "name": name, "action": action, "objects": stores, "resource": "personnel", "profile": profile}
}

// transferItems44 送审、审批和执行共用同一组门店对象。
func transferItems44(stores any) []object {
	edit := object{"fields": transferProfile44("write"), "states": []string{"DRAFT"}, "flow": "submit", "node": "submit"}
	execute := object{"fields": transferProfile44("read"), "states": []string{"READY", "CHECKING", "BLOCKED"}, "flow": "confirm", "node": "execute"}
	return []object{catalogItem44("transfer", "调岗与雇主转移", edit, stores),
		catalogItem44("transfer_approve", "调动审批", approvalProfile("approve", transferProfile44("read")), stores),
		catalogItem44("transfer_execute", "确认调动", execute, stores)}
}

// companyLeaves44 跨公司调动分别核对两家雇主，门店对象之外补公司叶子。
func companyLeaves44(rows []object) []object {
	for _, row := range rows {
		switch row["action"] {
		case "transfer", "transfer_approve", "transfer_execute":
			objects := append([]object{}, row["objects"].([]object)...)
			for co, key := range map[string]string{"co1": "4051", "co2": "4052"} {
				objects = append(objects, object{"id": "org-" + co, "name": "公司" + co, "kind": "COMPANY", "key": key, "group": ""})
			}
			row["objects"] = objects
		}
	}
	return rows
}

// transferProfile44 接收选择在送审可写、终审和执行只读。
func transferProfile44(access string) object {
	return object{"employmentNo": []string{"read"}, "effectiveOn": []string{"read"}, "assignment": []string{access}}
}

// beginMove44 先从空库完成正式入职，再按本用例目录授予各动作。
func beginMove44(t *testing.T, opts formalApplicant0037) *formalMove7 {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Extend: moveCatalog44})
	job := x.employ0037(t, opts)
	a := &formalMove7{formal0037: x, job: job, entry: job.ValidFrom}
	// 新开户没有业务权限，授予后再用新会话取得选账资格。
	a.officer = x.approvalAgent(t)
	a.grant44(t, a.officer, "term_execute", "a")
	a.grant44(t, a.officer, "transfer_execute", "a")
	a.officer = perLoginHTTP(t, x.fixture, a.officer.login)
	for _, u := range []*fixture{x.reader, x.checker, a.officer} {
		u.http = server.NewPersonnelHTTP(u.platform, x.db.Client, x.keys)
	}
	return a
}

// grant44Days 授权业务日覆盖试用期满后的办理日，不能只到录用当周。
const grant44Days = 60

// grant44 直授单个动作，业务日从到岗日起覆盖固定办理窗口。
func (a *formalMove7) grant44(t *testing.T, actor *fixture, action, store string) {
	t.Helper()
	id := a.db.Client.User.Query().Where(user.Username(actor.login["username"].(string))).OnlyIDX(a.ctx)
	q := directRequest(t, a.fixture, id, "GRANT")
	// 授权时刻与业务日分开，业务日按录用后的固定窗口延伸。
	q["until"], q["dateTo"] = time.Now().UTC().AddDate(0, 0, grant44Days+10).Format(time.RFC3339), a.date7(grant44Days)
	q["objectId"], q["itemId"], q["dateFrom"] = store, "per."+action, a.date7(0)
	// 正式企业清点后新授权须有受控批准件，不能只凭经办人自填来源。
	grantDocument(t, directApproval(t, a.fixture, q))
	directCommit(t, a.fixture, q)
}

// TestPER0044FormalRegularize 试用到期不自动转正，迟到确认按批准日衔接，原计划止日保留。
func TestPER0044FormalRegularize(t *testing.T) {
	a := beginMove44(t, formalApplicant0037{TrialDays: 30})
	old := a.status44(t)
	if old.ValueKey != "PROBATION" || old.PlannedUntil == nil || old.PlannedUntil.Format(time.DateOnly) != a.date7(31) || old.ValidUntil != nil {
		t.Fatal("正式到岗未形成试用状态或计划止日", old.ValueKey)
	}
	// 到期当日不产生自动转正，只能由真实异动发起。
	// 权限与审批版本在试用期满前签发，异动到期后才提交。
	a.grant44(t, a.reader, "regularize", "a")
	a.grant44(t, a.checker, "term_approve", "a")
	a.rule7(t, "term", "")
	a.advance7(t, 31)
	a.unchanged44(t, old)
	q := a.action7(32)
	q["kind"] = "PROBATION"
	sent := a.send7(t, movePath44, q)
	a.reader.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 403)
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	// 生效日未到，执行人不得提前确认。
	a.officer.call(t, approvalPath+"preview", entryAction(ready, "DISPATCH"), 409)
	a.unchanged44(t, old)
	a.advance7(t, 32)
	a.execute44(t, ready)
	a.regular44(t, old)
}

// execute44 已核准的转正由独立执行人确认，重放不再切段。
func (a *formalMove7) execute44(t *testing.T, ready object) {
	t.Helper()
	dispatch := entryAction(ready, "DISPATCH")
	r := approvalConfirm(t, a.officer, dispatch)
	if r["execution"] != "APPLIED" || a.officer.call(t, approvalPath+"change", dispatch, 200)["execution"] != "APPLIED" {
		t.Fatal("转正未按批准日生效或重放丢失", r["execution"], r["issue"])
	}
	a.formalOnly47(t)
}

// status44 转正前唯一开放的试用状态，不能取到上级或其他合成员工。
func (a *formalMove7) status44(t *testing.T) *ent.HcmPerTerm {
	t.Helper()
	return a.db.Client.HcmPerTerm.Query().Where(hcmperterm.EmploymentID(a.job.ID), hcmperterm.Axis("STATUS"), hcmperterm.ReplacedByIsNil()).OnlyX(a.ctx)
}

// unchanged44 未批准或未到日时原试用状态、计划止日和工作均不变。
func (a *formalMove7) unchanged44(t *testing.T, old *ent.HcmPerTerm) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	cur := db.HcmPerTerm.GetX(ctx, old.ID)
	job := db.HcmPerEmployment.GetX(ctx, a.job.ID)
	if cur.ValueKey != "PROBATION" || cur.ValidUntil != nil || cur.RevisionID != old.RevisionID || a.status44(t).ID != old.ID ||
		job.Version != a.job.Version || job.EmploymentNo != a.job.EmploymentNo || !job.ValidFrom.Equal(a.entry) {
		t.Fatal("未生效的转正已改写试用或工作")
	}
}

// regular44 新正式状态在批准日接续，原试用保留计划止日并截止于前一日。
func (a *formalMove7) regular44(t *testing.T, old *ent.HcmPerTerm) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	rows := db.HcmPerTerm.Query().Where(hcmperterm.EmploymentID(a.job.ID), hcmperterm.Axis("STATUS")).Order(hcmperterm.ByValidFrom()).AllX(ctx)
	if len(rows) != 2 || rows[0].ID != old.ID {
		t.Fatal("转正未形成两段状态", len(rows))
	}
	before, cur := rows[0], rows[1]
	// 原计划止日不因迟到办理被改写，实际截止日为批准日前一日。
	if before.ValueKey != "PROBATION" || before.PlannedUntil == nil || before.PlannedUntil.Format(time.DateOnly) != a.date7(31) ||
		before.ValidUntil == nil || before.ValidUntil.Format(time.DateOnly) != a.date7(32) || !before.ValidFrom.Equal(a.entry) {
		t.Fatal("原试用期间或计划止日被改写")
	}
	if cur.ValueKey != "REGULAR" || !cur.ValidFrom.Equal(*before.ValidUntil) || cur.ValidUntil != nil || cur.PlannedUntil != nil {
		t.Fatal("正式状态未在批准日正式接续")
	}
	a.regularRest44(t, cur)
}

// regularRest44 转正不重建工作、工号、任职、待遇或占用。
func (a *formalMove7) regularRest44(t *testing.T, cur *ent.HcmPerTerm) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	job := db.HcmPerEmployment.Query().Where(hcmperemployment.ID(a.job.ID)).OnlyX(ctx)
	number := db.HcmPerStaffUse.Query().Where(hcmperstaffuse.PersonID(job.PersonID), hcmperstaffuse.Role("WORK"), hcmperstaffuse.ReplacedByIsNil()).OnlyX(ctx)
	segment := db.HcmPerSegment.Query().Where(hcmpersegment.EmploymentID(job.ID), hcmpersegment.Kind("PRIMARY")).OnlyX(ctx)
	seat := db.HcmPerSeat.Query().Where(hcmperseat.SegmentID(segment.ID), hcmperseat.State("USED")).OnlyX(ctx)
	if job.ID != a.job.ID || job.EmploymentNo != a.job.EmploymentNo || !job.ValidFrom.Equal(a.entry) || job.Version != a.job.Version ||
		number.ValidUntil != nil || !number.ValidFrom.Equal(a.entry) || segment.ValidUntil != nil || seat.ValidUntil != nil ||
		db.HcmPerPay.Query().Where(hcmperpay.EmploymentID(job.ID)).CountX(ctx) != 1 ||
		fmt.Sprint(cur.RevisionID) == "0" {
		t.Fatal("转正改动了工作、工号、任职、待遇或占用")
	}
}
