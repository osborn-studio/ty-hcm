// 按业务日回查真实密封金额、币种和单位，不从新申请或审批回显推断正式待遇。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	c "go-wind-admin/app/admin/service/internal/data/ent/hcmperchange"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperexclusion"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpay"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/pkg/entgo/viewer"
)

// amount47 在同一业务日同一原件中必须一致的待遇组合。
type amount47 struct {
	unit, currency, value string // 真实单位、币种及原值
}

// readAt47 按实际排他期间读本人唯一待遇并核回其受控金额。
func (s *salary47) readAt47(t *testing.T, offset int, want amount47) {
	t.Helper()
	db, ctx := s.db.Client, viewer.NewSystemViewerContext(t.Context())
	day := s.day.AddDate(0, 0, offset)
	row := db.HcmPerPay.Query().Where(p.TenantID(1), p.EmploymentID(s.old.EmploymentID), p.ReplacedByIsNil(), p.ValidFromLTE(day), p.Or(p.ValidUntilIsNil(), p.ValidUntilGT(day))).OnlyX(ctx)
	r := db.HcmPerSecret.GetX(ctx, row.AmountID)
	raw, err := s.vault.Open(per.SecretRef{Tenant: 1, UID: r.UID, Item: "SALARY", Version: r.KeyVersion}, *r.Cipher)
	defer clear(raw)
	if err != nil || (amount47{row.UnitKey, row.Currency, string(raw)}) != want {
		t.Fatal("业务日待遇组合或实际金额错误")
	}
}

// TestPER0047NoOffer 现行异动入口不接招聘转占用，既有原单、占用和工号不变。
func TestPER0047NoOffer(t *testing.T) {
	s := paySetup47(t)
	db, ctx := s.db.Client, viewer.NewSystemViewerContext(t.Context())
	cases := db.HcmCase.Query().CountX(ctx)
	seat := db.HcmPerSeat.Query().OnlyX(ctx)
	q := s.moveInput44(t, 0)
	q["kind"], q["targetKey"], q["targetVersion"] = "OFFER", "offer-1", "1"
	s.reader.call(t, movePath44, q, 400)
	if db.HcmCase.Query().CountX(ctx) != cases || db.HcmPerDocket.Query().ExistX(ctx) || db.HcmPerNumberHold.Query().ExistX(ctx) || db.HcmPerSeat.Query().OnlyX(ctx).ID != seat.ID {
		t.Fatal("伪造录用留下单据或占用")
	}
}

// TestPER0047NotApproved 未批和已退回单据即使由真实执行人确认也不能落薪。
func TestPER0047NotApproved(t *testing.T) {
	s := salaryCatalog47(t, func(items []object) []object {
		rows := payItems47(items)
		fields := object{"employmentNo": []string{"read"}, "effectiveOn": []string{"read"}, "term": []string{"read"}}
		return append(rows, object{"id": "per.term_return", "resource": "personnel", "action": "term_return", "name": "退回异动", "objects": rows[0]["objects"], "profile": approvalProfile("return", fields)})
	})
	perDirect(t, s.fixture, s.account, "pay_approve")
	perDirect(t, s.fixture, s.account, "term_return")
	sent := s.sentMove44(t, s.salaryInput47(t))
	s.rejectDispatch47(t, sent)
	q := approvalAction(sent, "RETURN")
	q["reason"] = "退回重新核实"
	back := approvalConfirm(t, s.checker, q)
	s.rejectDispatch47(t, back)
}

// rejectDispatch47 直接向确认接口提交未获批单据，随后回读正式工资。
func (s *salary47) rejectDispatch47(t *testing.T, row object) {
	t.Helper()
	q := approvalAction(row, "DISPATCH")
	q["executionVersion"], q["requestId"], q["proof"] = "1", rand.Text(), strings.Repeat("1", 64)
	s.officer.call(t, approvalPath+"change", q, 409)
	s.readAt47(t, 0, amount47{"MONTH", "CNY", "11832.26"})
}

// TestPER0047HourlyMonth P75 小时转月薪，生效前、当日及回溯日不混用单位和金额。
func TestPER0047HourlyMonth(t *testing.T) {
	s, q := groupChange47(t, "HOUR", "MONTH", "CNY")
	s.verifyChange47(t, q, amount47{"MONTH", "CNY", "12947.58"})
}

// TestPER0047Currency 原13 只换币种，同一张申请必须核准新的工资金额。
func TestPER0047Currency(t *testing.T) {
	s, q := groupChange47(t, "MONTH", "MONTH", "USD")
	s.verifyChange47(t, q, amount47{"MONTH", "USD", "12947.58"})
}

// TestPER0047UnitAndCurrency P95 单位和币种一起改变时，生效切片只产生一版。
func TestPER0047UnitAndCurrency(t *testing.T) {
	s, q := groupChange47(t, "HOUR", "MONTH", "USD")
	s.verifyChange47(t, q, amount47{"MONTH", "USD", "12947.58"})
}

// verifyChange47 审批前对照同单原值，审批后仍保留原工资直到实际确认。
func (s *salary47) verifyChange47(t *testing.T, q object, next amount47) {
	t.Helper()
	perDirect(t, s.fixture, s.account, "pay_approve")
	s.reader.call(t, movePath44, q, 400)
	q["amount"] = next.value
	sent := s.sentMove44(t, q)
	before := amount47{s.old.UnitKey, "CNY", "11832.26"}
	r := s.checker.call(t, payView47, object{"caseId": sent["caseId"], "requestId": rand.Text()}, 200)
	if r["before"] != before.value || r["after"] != next.value || r["unit"] != before.unit || r["currency"] != before.currency || r["afterUnit"] != next.unit || r["afterCurrency"] != next.currency {
		t.Fatal("同一原单的工资对照错配")
	}
	// 审批、确认、重放后分别核实正式待遇。
	ready := approvalConfirm(t, s.checker, approvalAction(sent, "APPROVE"))
	s.readAt47(t, 0, before)
	s.confirmMove44(t, s.officer, ready)
	s.readAt47(t, -1, before)
	s.readAt47(t, 0, next)
}

// TestPER0047ParallelMove P75 不换工资组合的跨店调动与独立调薪允许同时送审和批准。
func TestPER0047ParallelMove(t *testing.T) {
	parallelMove47(t, false)
}

// TestPER0047ParallelSalary 先提交同组调店时，后续调薪也能独立提交。
func TestPER0047ParallelSalary(t *testing.T) {
	parallelMove47(t, true)
}

// parallelMove47 两个顺序都走真实送审和批准。
func parallelMove47(t *testing.T, moveFirst bool) {
	t.Helper()
	s := salaryBase47(t, groupItems47)
	a := &transferEnv{termEnv: s.termEnv}
	a.receivingOrg(t)
	a.allowPeriod(t, "", "")
	a.inboundGrants48(t)
	s.grant = a.secondStore47(t)
	s.seedPay47(t, "MONTH", []int64{4001, 4002})
	perDirect(t, s.fixture, s.account, "pay_approve")
	salary, sent := s.submitBoth47(t, a.sameGroup47(t), moveFirst)
	// 两笔办理要各自完成独立审批。
	received := a.receive15(t, sent)
	approved := approvalConfirm(t, a.checker, approvalAction(received, "APPROVE"))
	pay := approvalConfirm(t, s.checker, approvalAction(salary, "APPROVE"))
	if pay["caseId"] == approved["caseId"] || pay["state"] != "APPROVED" || approved["state"] != "APPROVED" {
		t.Fatal("未保留同一工作两张独立批准单")
	}
	s.readAt47(t, 0, amount47{"MONTH", "CNY", "11832.26"})
	s.finishBoth47(t, approved, pay, moveFirst)
}

// submitBoth47 两张单据各自由申请人提交，返回顺序统一为调薪、调店。
func (s *salary47) submitBoth47(t *testing.T, movement object, moveFirst bool) (object, object) {
	t.Helper()
	first, second := s.salaryInput47(t), movement
	if moveFirst {
		sent := s.sentMove44(t, second)
		return s.sentMove44(t, first), sent
	}
	pay := s.sentMove44(t, first)
	return pay, s.sentMove44(t, second)
}

// sameGroup47 原工资政策同时覆盖同公司的两家店。
func (a *transferEnv) sameGroup47(t *testing.T) object {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	origin := db.HcmPerSegment.Query().OnlyX(ctx)
	dst := a.destination("co1")
	dst["payGroup"], dst["payor"], dst["currency"] = origin.PayGroup, origin.PayorKey, origin.Currency
	r := (storeRoute15{"TRANSFER", false}).source(t, a, dst)
	a.policy(t, "APPROVAL", "occ2", object{"bookId": fmt.Sprint(a.book.ID), "company": "co1", "store": "4002", "sourceKey": r["sourceKey"], "sourceVersion": "1",
		"segmentNo": "segment-02", "arrivalDate": r["effectiveOn"], "quota": "quota2", "unit": "unit2", "share": origin.ShareKey, "amount": origin.Fte, "reserve": true})
	return a.transferInput48(t, r)
}

// sharedPolicy47 原岗位和接收岗由两位独立绑定核准同一工资政策，正式办理仍重读全部范围。
func (s *salary47) sharedPolicy47(t *testing.T, spec object, from time.Time) int64 {
	t.Helper()
	db, ctx := s.db.Client, viewer.NewSystemViewerContext(t.Context())
	people := db.HcmPersonBinding.Query().IDsX(ctx)
	raw, digest := digestSpec(t, spec)
	key := "two-shops"
	if spec["position"] != nil {
		key = "second-position"
	}
	row := db.HcmPerPolicy.Create().SetTenantID(1).SetKind("APPROVAL").SetPolicyKey(key).SetRevisionNo(1).SetApprovalRef("prior-check").
		SetValidFrom(from).SetSpec(raw).SetDigest(digest).SetState("REQUESTED").SetMakerBindingID(people[0]).SaveX(ctx)
	db.HcmPerPolicy.UpdateOne(row).SetState("CONFIRMED").SetCheckerBindingID(people[1]).SetDecisionAt(time.Now()).AddVersion(1).ExecX(ctx)
	return row.ID
}

// TestPER0047ChangeConflict 换组或同时换单位都和另一笔独立调薪互斥。
func TestPER0047ChangeConflict(t *testing.T) {
	t.Run("换组在先", func(t *testing.T) {
		s, q := groupSetup47(t, "MONTH")
		s.conflict47(t, q, true)
	})
	t.Run("先调薪再换单位", func(t *testing.T) {
		s, q := groupSetup47(t, "HOUR")
		q["amount"] = "80.25"
		s.conflict47(t, q, false)
	})
}

// conflict47 两张原单都能建，第二张不得进入待审或改写正式待遇。
func (s *salary47) conflict47(t *testing.T, q object, moveFirst bool) {
	t.Helper()
	perDirect(t, s.fixture, s.account, "pay_approve")
	move := s.reader.call(t, movePath44, q, 200)
	s.conflictingSubmission47(t, move, moveFirst, 1)
}

// visibleRoster47 只给执行人名册、导出和下载资格。
func visibleRoster47(t *testing.T) *salary47 {
	t.Helper()
	s := salaryCatalog47(t, func(items []object) []object {
		rows := payItems47(slices.Clone(items))
		export := rosterExportItems(items)
		return append(rows, export[len(export)-2:]...)
	})
	db, ctx := s.db.Client, viewer.NewSystemViewerContext(t.Context())
	id := db.User.Query().Where(user.Username("approval_agent")).OnlyIDX(ctx)
	perDirect(t, s.fixture, id, "roster")
	perDirect(t, s.fixture, id, "export")
	perDirect(t, s.fixture, id, "export_download")
	return s
}

// TestPER0047Hidden 无调薪阅读权的执行人能确认，但不能从记录、名册详情或导出取得金额。
func TestPER0047Hidden(t *testing.T) {
	s := visibleRoster47(t)
	db, ctx := s.db.Client, viewer.NewSystemViewerContext(t.Context())
	// 已批准与执行后都不能通过非工资入口查得明文。
	ready := s.approved47(t)
	s.officer.call(t, payView47, object{"caseId": ready["caseId"], "requestId": rand.Text()}, 403)
	applied := approvalConfirm(t, s.officer, entryAction(ready, "DISPATCH"))
	if applied["execution"] != "APPLIED" {
		t.Fatal("没有实际调薪")
	}
	changes := db.HcmPerChange.Query().Where(c.ObjectKind("PAY")).AllX(ctx)
	if len(changes) != 2 {
		t.Fatal("缺少变动记录")
	}
	hidden47(t, []any{ready, applied, changes})
	s.hiddenRoster47(t, -1)
	s.hiddenRoster47(t, 0)
}

// hidden47 检查实际返回和下载的所有字段。
func hidden47(t *testing.T, result any) {
	t.Helper()
	raw, err := json.Marshal(result)
	ensure(t, err)
	if strings.Contains(string(raw), "11832.26") || strings.Contains(string(raw), "12947.58") {
		t.Fatal("泄露调薪前后金额")
	}
}

// hiddenRoster47 昨日和今日分别查询、申请文件并解码实际下载。
func (s *salary47) hiddenRoster47(t *testing.T, offset int) {
	t.Helper()
	f := s.officer
	q := object{"day": s.day.AddDate(0, 0, offset).Format(time.DateOnly)}
	page := rosterQuery(t, f, q)
	q["snapshot"] = page["snapshot"]
	row := oneRoster(t, page)
	detail := f.call(t, rosterPath+"detail", object{"query": q, "key": row["key"]}, 200)
	hidden47(t, []any{page, detail})
	// 未开放工资列的普通名册，只导出页面准许的工号和姓名。
	srv := httptest.NewServer(f.http)
	defer srv.Close()
	denied := rosterExportBody(q, []string{"staffNo", "salary"})
	rosterExportStatus(t, exportPost(srv, f.token, exportCreatePath, denied), 400, "工资列")
	created := rosterExportCreate(t, srv, f.token, q)
	file := rosterExportDownload(t, srv, f.token, created)
	rosterExportCheckWorkbook(t, file, created)
	hidden47(t, rosterExportSheets(t, file))
}

// TestPER0047CrossConflict 跨公司沿用月薪和币种，仍不能和原公司的调薪同时在办。
func TestPER0047CrossConflict(t *testing.T) {
	t.Run("先调薪", func(t *testing.T) { crossConflict47(t, false) })
	t.Run("先调入", func(t *testing.T) { crossConflict47(t, true) })
}

// crossConflict47 两份独立草稿共用同一原工作，调入单另有接收公司的发号和编制依据。
func crossConflict47(t *testing.T, moveFirst bool) {
	t.Helper()
	s := salaryCatalog47(t, groupItems47)
	a := &transferEnv{termEnv: s.termEnv}
	a.receivingOrg(t)
	a.allowPeriod(t, "", "")
	a.inboundGrants48(t)
	seedMatrix12(t, a.approvalEnv, "co2")
	perDirect(t, s.fixture, s.account, "pay_approve")
	q := a.transferInput48(t, a.source(t, "co2", a.day))
	q["payPolicyKey"] = s.inboundPolicy48(t)
	// 先建调入，按原件核准接收公司资源。
	move := s.reader.call(t, movePath44, q, 200)
	db, ctx := s.db.Client, viewer.NewSystemViewerContext(t.Context())
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	series0037(t, a.approvalEnv, db.HcmRevision.GetX(ctx, d.RevisionID), "co2")
	receiving0033(t, a)
	originalUse0033(t, a.termEnv)
	s.conflictingSubmission47(t, move, moveFirst, 2)
}

// conflictingSubmission47 一方在办时，调入占两侧，单独调薪只占发起方。
func (s *salary47) conflictingSubmission47(t *testing.T, move object, moveFirst bool, want int) {
	t.Helper()
	pay := s.reader.call(t, movePath44, s.salaryInput47(t), 200)
	if !moveFirst {
		move, pay = pay, move
		want = 1
	}
	approvalConfirm(t, s.reader, approvalAction(move, "SUBMIT"))
	s.reader.call(t, approvalPath+"preview", approvalAction(pay, "SUBMIT"), 409)
	db, ctx := s.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmPerExclusion.Query().Where(e.ClosedAtIsNil()).CountX(ctx) != want || db.HcmPerEmployment.Query().OnlyX(ctx).ValidUntil != nil {
		t.Fatal("互斥调薪重复占位或原公司雇佣被修改")
	}
	s.readAt47(t, 0, amount47{"MONTH", "CNY", "11832.26"})
}
