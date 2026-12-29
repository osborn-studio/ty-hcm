// 按原审批和生效流程核对换组、单位变化、用工类型和晋升显示。
package server_test

import (
	"crypto/rand"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
	"time"
)

// TestPERPage0005RelationPay 业务权限与金额权限分别复核，生效后同日切换两条轴。
func TestPERPage0005RelationPay(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{Relation: "LABOR"})
	a.term7(t, "relation_change")
	a.hourly5(t)
	a.advance7(t, 1)
	q := a.action7(1)
	q["relation"], q["occupy"], q["payGroup"], q["amount"] = "FULL_TIME", true, "pay3", "12947.58"
	a.reader.call(t, relationChange46, q, 403)
	// 原审批资格不能再用于批准新单位的工资。
	a.grant7(t, a.reader, "pay_change", "a")
	draft := a.reader.call(t, relationChange46, q, 200)
	a.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 409)
	a.grant7(t, a.checker, "pay_approve", "a")
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	view := a.checker.call(t, payView47, object{"caseId": sent["caseId"], "requestId": rand.Text()}, 200)
	require.Equal(t, "12947.58", view["after"])
	a.apply7(t, sent)
	a.appliedGroup5(t)
}

// hourly5 独立发布从次日起适用的第二个工资组和小时单位。
func (a *formalMove7) hourly5(t *testing.T) {
	t.Helper()
	duty := dutyBody44("co1")
	duty["group"] = "pay3"
	d := a.publication11(t, "APPROVAL", "DUTY", duty)
	d.Draft.Key, d.Draft.From = "duty-hourly", a.date7(1)
	a.confirmDraft11(t, a.maker, a.checkerHR, d)
	pay := object{"group": "pay3", "payor": "co1", "currency": "CNY", "unit": "HOUR", "responsibilityVersion": 1}
	r := a.publication11(t, "APPROVAL", "PAYROLL", pay)
	r.Draft.Key, r.Draft.From = "pay-hourly", d.Draft.From
	a.confirmDraft11(t, a.maker, a.checkerHR, r)
}

// appliedGroup5 用真实生效期间与密封的工资核对结果。
func (a *formalMove7) appliedGroup5(t *testing.T) {
	t.Helper()
	pay := a.pay7()
	require.Equal(t, "pay3", pay.PayGroup)
	require.Equal(t, "HOUR", pay.UnitKey)
	require.Equal(t, "pay3", a.activePrimary5().PayGroup)
	require.Equal(t, "FULL_TIME", a.axis7("RELATION").ValueKey)
	require.Equal(t, pay.RevisionID, a.axis7("RELATION").RevisionID)
	require.Equal(t, a.date7(1), pay.ValidFrom.Format(time.DateOnly))
	r := a.db.Client.HcmPerSecret.GetX(a.ctx, pay.AmountID)
	raw, err := a.keys.Reader(1, "SALARY", r.KeyVersion).Open(per.SecretRef{Tenant: 1, UID: r.UID, Item: "SALARY", Version: r.KeyVersion}, *r.Cipher)
	defer clear(raw)
	require.NoError(t, err)
	require.Equal(t, "12947.58", string(raw))
}

// TestPERPage0005Promotion 晋升保留调岗的受理动作，列表及审批和实际履历按原意显示。
func TestPERPage0005Promotion(t *testing.T) {
	ext := func(rows []object) []object { return detailCatalog3(transferActions47(moveCatalog7(rows))) }
	a := beginMoveWithCatalog45(t, formalApplicant0037{Name: "合成晋升"}, ext)
	a.transferRule47(t)
	a.grant7(t, a.officer, "transfer_execute", "a")
	a.grant7(t, a.reader, "handle", "a")
	a.post7(t, 4001, true)
	a.advance7(t, 1)
	q := a.action7(1)
	q["kind"], q["promotion"] = "TRANSFER", true
	q["target"] = object{"company": "co1", "objectId": "a", "position": "post2", "departmentId": "4001", "relation": "FULL_TIME", "payGroup": "pay2", "occupy": true, "transferType": "INTERNAL"}
	// 晋升筛选必须找到这条调岗原件。
	row := a.reader.call(t, movePath44, q, 200)
	a.promotionViews5(t, row)
	require.Equal(t, "post2", a.activePrimary5().PositionKey)
	in := object{"day": a.date7(1), "tab": "ACTIVE", "search": "合成晋升"}
	page := a.reader.call(t, dailyPath61+"list", in, 200)
	in["snapshot"], in["key"] = page["snapshot"], page["items"].([]any)[0].(object)["key"]
	item := a.reader.call(t, dailyPath61+"detail", in, 200)["items"].([]any)[0].(object)
	require.Equal(t, "晋升", item["events"].([]any)[0].(object)["moveType"])
}

// promotionViews5 送审后仍走原审批，不以草稿的判断代替终审。
func (a *formalMove7) promotionViews5(t *testing.T, row object) {
	t.Helper()
	found := pageList1(t, a.reader, "moves", object{"moveType": "晋升"})
	require.Equal(t, "晋升", found["moveType"])
	draft := a.reader.call(t, comparePath, revisionBody(found), 200)
	require.True(t, draft["draft"].(object)["move"].(object)["promotion"].(bool))
	sent := approvalConfirm(t, a.reader, approvalAction(row, "SUBMIT"))
	out := a.checker.call(t, comparePath, compareQuery(sent), 200)
	require.Equal(t, "晋升", out["comparison"].(object)["moveType"])
	a.apply7(t, sent)
	// 生效后原单对照必须与审批时的逐岗变动一致。
	current := pageList1(t, a.reader, "moves", object{"moveType": "晋升"})
	detail := a.reader.call(t, comparePath, revisionBody(current), 200)["comparison"].(object)
	require.Equal(t, "晋升", detail["moveType"])
	require.Len(t, detail["posts"], 2)
}

// activePrimary5 换岗换组后原段仍保留，断言应取接续的当前主岗。
func (a *formalMove7) activePrimary5() *ent.HcmPerSegment {
	return a.db.Client.HcmPerSegment.Query().Where(s.EmploymentID(a.job.ID), s.Kind("PRIMARY"), s.ValidUntilIsNil(), s.ReplacedByIsNil()).OnlyX(a.ctx)
}

// TestPERPage0005RelationCarry 同单位与币种只换组时沿用原金额，不要求额外填薪。
func TestPERPage0005RelationCarry(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{Relation: "LABOR"})
	a.term7(t, "relation_change")
	day, err := time.Parse(time.DateOnly, a.date7(1))
	require.NoError(t, err)
	a.nextGroup47(t, day)
	a.advance7(t, 1)
	old := a.pay7()
	q := a.action7(1)
	q["relation"], q["occupy"], q["payGroup"] = "FULL_TIME", true, "pay3"
	a.apply7(t, a.send7(t, relationChange46, q))
	// 工资依据切换，金额原件沿用。
	require.Equal(t, "pay3", a.pay7().PayGroup)
	require.Equal(t, old.AmountID, a.pay7().AmountID)
	require.Equal(t, "FULL_TIME", a.axis7("RELATION").ValueKey)
}
