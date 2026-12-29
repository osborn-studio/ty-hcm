// 正式切换验收只使用同一工作真实入职后的资料，旧审批和外部来源始终停用。
package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/server"
)

// formalMove7 一次真实到岗后继续办理多种异动，工作号及版本始终取自入职结果。
type formalMove7 struct {
	*formal0037
	job     *ent.HcmPerEmployment // 此次入职的工作
	officer *fixture              // 与送审人、审批人独立的执行人
	entry   time.Time             // 入职业务日
}

// moveCatalog7 只追加本批权限，原有登记和到岗权限不变。
func moveCatalog7(items []object) []object {
	stores := items[0]["objects"].([]object)
	stores[1]["key"] = "4002"
	items = moveCatalogAdd(items, stores, "relation_change", moveEdit7("term", false))
	items = moveCatalogAdd(items, stores, "pay_change", moveEdit7("term", true))
	items = moveCatalogAdd(items, stores, "secondment", moveEdit7("assignment", false))
	// 操作和审批分别授权，普通审批不具备金额查看权。
	items = moveCatalogAdd(items, stores, "term_approve", approvalProfile("approve", moveFields7("term")))
	items = moveCatalogAdd(items, stores, "term_withdraw", approvalProfile("withdraw", moveFields7("term")))
	items = moveCatalogAdd(items, stores, "secondment_approve", approvalProfile("approve", moveFields7("assignment")))
	items = moveCatalogAdd(items, stores, "secondment_return", approvalProfile("return", moveFields7("assignment")))
	items = moveCatalogAdd(items, stores, "pay_approve", approvalProfile("approve", movePayFields7()))
	items = moveCatalogAdd(items, stores, "term_execute", moveExec7("term"))
	items = moveCatalogAdd(items, stores, "secondment_execute", moveExec7("assignment"))
	// 提前结束与原支援共用同一表单，取消、复核和终止分别授权。
	for _, action := range []string{"secondment_cancel", "secondment_cancel_confirm", "secondment_terminate"} {
		items = moveCatalogAdd(items, stores, action, moveExec7("assignment"))
	}
	return receptionItems15(items, "secondment")
}

// moveCatalogAdd 只追加一个人员动作授权项。
func moveCatalogAdd(items, stores []object, action string, profile object) []object {
	return append(items, object{"id": "per." + action, "name": "异动" + action, "action": action, "objects": stores, "resource": "personnel", "profile": profile})
}

// movePayFields7 调薪审批另需查看前后工资。
func movePayFields7() object {
	fields := moveFields7("term")
	fields["salary"], fields["history.salary"] = []string{"read"}, []string{"read"}
	return fields
}

// moveFields7 终审和到期确认读取本次核准字段。
func moveFields7(key string) object {
	return object{"employmentNo": []string{"read"}, "effectiveOn": []string{"read"}, key: []string{"read"}}
}

// moveEdit7 只有调薪申请可填写工资，原金额仅可查看。
func moveEdit7(field string, salary bool) object {
	f := moveFields7(field)
	f[field] = []string{"write"}
	if salary {
		f["salary"], f["history.salary"] = []string{"read", "write"}, []string{"read"}
	}
	return object{"fields": f, "states": []string{"DRAFT"}, "flow": "submit", "node": "submit"}
}

// moveExec7 只有已排期或需核查的原单可供执行人确认。
func moveExec7(field string) object {
	return object{"fields": moveFields7(field), "node": "execute", "flow": "confirm", "states": []string{"READY", "CHECKING", "BLOCKED"}}
}

// beginMove7 先从正式目录完成发单、签署、核验、审批及到岗，再推进账套业务日。
func beginMove7(t *testing.T, opts formalApplicant0037) *formalMove7 {
	t.Helper()
	return beginMoveWithCatalog45(t, opts, moveCatalog7)
}

// beginMoveWithCatalog45 允许用例追加独立权限项，不改变正式入园和到岗流程。
func beginMoveWithCatalog45(t *testing.T, opts formalApplicant0037, extend func([]object) []object) *formalMove7 {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Extend: extend})
	return x.beginFormalMove45(t, opts)
}

// beginFormalMove45 在指定到岗日的正式入职环境下独立授予异动办理权限。
func (x *formal0037) beginFormalMove45(t *testing.T, opts formalApplicant0037) *formalMove7 {
	t.Helper()
	job := x.employ0037(t, opts)
	a := &formalMove7{formal0037: x, job: job, entry: job.ValidFrom}
	// 新开户时还没有任何业务权限。真实授予后重新登录，取得有选账资格的会话。
	a.officer = x.approvalAgent(t)
	a.grant7(t, a.officer, "term_execute", "a")
	a.grant7(t, a.officer, "secondment_execute", "a")
	a.officer = perLoginHTTP(t, x.fixture, a.officer.login)
	// 复用正式工资、说明和免占密钥，不能为异动重建另一份薪资。
	for _, u := range []*fixture{x.reader, x.checker, a.officer} {
		u.http = server.NewPersonnelHTTP(u.platform, x.db.Client, x.keys)
	}
	return a
}

// advance7 改用正式测试时钟，不更新数据库中的生效日。
func (a *formalMove7) advance7(t *testing.T, n int) {
	t.Helper()
	a.choose0037(t, a.date7(n))
}

// nextDayStart7 测试次日办理时取次日零点，避免跳到中午越过当天签发的 24 小时授权。
func (a *formalMove7) nextDayStart7(t *testing.T) {
	t.Helper()
	start, err := time.ParseInLocation(time.DateOnly, a.date7(1), a.zone)
	ensure(t, err)
	a.offset.Store(int64(time.Until(start)))
	if a.today0037() != a.date7(1) {
		t.Fatal("未推进到入职次日")
	}
}

// date7 按同一账套自然日计算预期交集。
func (a *formalMove7) date7(n int) string { return a.entry.AddDate(0, 0, n).Format(time.DateOnly) }

// action7 申请只引用原工作和期望版，不附送核准依据。
func (a *formalMove7) action7(day int) object {
	return object{"requestId": rand.Text(), "objectId": "a", "employmentNo": a.job.EmploymentNo, "expectedVersion": fmt.Sprint(a.job.Version),
		"effectiveOn": a.date7(day), "reason": "根据实际工作安排办理"}
}

// rule7 使用正式双人配置核准动作与步骤。
func (a *formalMove7) rule7(t *testing.T, form, receive string) {
	t.Helper()
	d := a.routeConfig11(t, form, routeSteps11(receive))
	d.Draft.From = a.today0037()
	a.confirmDraft11(t, a.maker, a.checkerHR, d)
}

// grant7 门店资格由实际管理操作授予，接收店不能借原店的权限。
func (a *formalMove7) grant7(t *testing.T, actor *fixture, action, store string) {
	t.Helper()
	id := a.db.Client.User.Query().Where(user.Username(actor.login["username"].(string))).OnlyIDX(a.ctx)
	q := directRequest(t, a.fixture, id, "GRANT")
	q["until"], q["dateTo"] = time.Now().UTC().Add(10*24*time.Hour).Format(time.RFC3339), a.date7(8)
	q["objectId"], q["itemId"], q["dateFrom"] = store, "per."+action, a.date7(0)
	// 正式企业清点后新授权须有受控批准件，不能只凭经办人自填来源。
	grantDocument(t, directApproval(t, a.fixture, q))
	directCommit(t, a.fixture, q)
}

// send7 正式建单重放和实际提交只留一个修订。
func (a *formalMove7) send7(t *testing.T, path string, q object) object {
	t.Helper()
	d := a.reader.call(t, path, q, 200)
	if a.reader.call(t, path, q, 200)["caseId"] != d["caseId"] {
		t.Fatal("申请重放重复建单")
	}
	t.Log("正式异动提交")
	return approvalConfirm(t, a.reader, approvalAction(d, "SUBMIT"))
}

// apply7 终审与生效分两人，重放不重复扣额。
func (a *formalMove7) apply7(t *testing.T, sent object) {
	t.Helper()
	t.Log("正式异动终审")
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	dispatch := entryAction(ready, "DISPATCH")
	t.Log("正式异动到期执行")
	r := approvalConfirm(t, a.officer, dispatch)
	if r["execution"] != "APPLIED" || a.officer.call(t, approvalPath+"change", dispatch, 200)["execution"] != "APPLIED" {
		t.Fatal("原单或重放未生效", r["execution"], r["issue"])
	}
	a.formalOnly47(t)
}
