// 离职清单只在核查依据真的变了时，才请原经办补记核查结果。
package server_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/data/ent"
	pf "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	gs "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
)

// recheckStep 一次资料或日期变化，变化后须重新补记。
type recheckStep struct {
	name   string           // 变化说明
	change func(*testing.T) // 实际改动
}

// TestPERPageRecheckDay 送审当天不用补记，跨日、换卡或工作变化才用，补记完就不再提示。
func TestPERPageRecheckDay(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: pageExitCatalog1})
	a := x.prepareExit52(t, x.employ0037(t, formalApplicant0037{}))
	a.issue52(t)
	cut, task := a.exitTask(t, a.job.ID)
	q := entryAction(a.ready, "CANCEL_EXIT")
	q["reason"] = "双方同意继续在岗"
	sent := approvalConfirm(t, a.reader, q)
	a.recheckOffer52(t, false)
	// 原截止已过且已实际停权，批准前要核当天的卡和全部工作。
	next := cut.LastDay.AddDate(0, 0, 1)
	a.recheckSteps52(t, sent, []recheckStep{
		{"跨日", func(t *testing.T) {
			a.choose0037(t, next.Format(time.DateOnly))
			ensure(t, a.runCut(t, task))
		}},
		{"换卡", a.swapCard52},
		{"工作变化", a.touchWork52},
		{"再跨一日", func(t *testing.T) { a.choose0037(t, next.AddDate(0, 0, 1).Format(time.DateOnly)) }},
	})
	approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
}

// TestPERPageRecheckRestore 已离职更正从送审起就核当前卡，同一天换卡也要补记。
func TestPERPageRecheckRestore(t *testing.T) {
	a, done := correctedExit5(t)
	sent := approvalConfirm(t, a.reader, correction53(done, ""))
	a.recheckOffer52(t, false)
	a.recheckSteps52(t, sent, []recheckStep{{"换卡", a.swapCard52}})
	approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
}

// TestPERPageRecheckHistory 只补过去日期的更正不核现卡，换卡不影响批准也不提示补记。
func TestPERPageRecheckHistory(t *testing.T) {
	a, done := correctedExit5(t)
	a.choose0037(t, a.last.AddDate(0, 0, 3).Format(time.DateOnly))
	sent := approvalConfirm(t, a.reader, correction53(done, a.last.AddDate(0, 0, 1).Format(time.DateOnly)))
	a.recheckOffer52(t, false)
	a.swapCard52(t)
	a.recheckOffer52(t, false)
	approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
}

// TestPERPageRecheckPeople 同一张清单里，一个人换卡只提示这个人的单据。
func TestPERPageRecheckPeople(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: pageExitCatalog1})
	first := x.prepareExit52(t, x.employ0037(t, formalApplicant0037{}))
	second := &formalExit52{formal0037: x, job: x.secondJoiner52(t), last: first.last}
	cases := map[string]bool{}
	for _, a := range []*formalExit52{first, second} {
		a.issue52(t)
		cases[a.overdueCancel52(t)] = a == second
	}
	// 回到两人补记的那一天，随后只有第二人换卡。
	x.choose0037(t, first.last.AddDate(0, 0, 1).Format(time.DateOnly))
	second.swapCard52(t)
	for _, v := range x.reader.call(t, "enterprise-personnel/exits/list", object{}, 200)["items"].([]any) {
		link := v.(object)["linked"].([]any)[0].(object)
		due, ok := cases[link["caseId"].(string)]
		require.True(t, ok)
		require.Equal(t, due, hasRecheck52(link))
		delete(cases, link["caseId"].(string))
	}
	require.Empty(t, cases)
}

// secondJoiner52 另一名员工，证件、手机和银行卡都和第一人不同。
func (x *formal0037) secondJoiner52(t *testing.T) *ent.HcmPerEmployment {
	t.Helper()
	return x.employ0037(t, formalApplicant0037{Name: "合成第二人", Subject: "verified-joiner-2", Login: "joiner2",
		Identity: document0037(2), Phone: "+8613900000001", Card: "000012345679"})
}

// overdueCancel52 原截止当天提出取消，次日停权后补记一次，再拨回今天给下一个人用。返回取消单号。
func (a *formalExit52) overdueCancel52(t *testing.T) string {
	t.Helper()
	cut, task := a.exitTask(t, a.job.ID)
	q := entryAction(a.ready, "CANCEL_EXIT")
	q["reason"] = "双方同意继续在岗"
	sent := approvalConfirm(t, a.reader, q)
	a.choose0037(t, cut.LastDay.AddDate(0, 0, 1).Format(time.DateOnly))
	ensure(t, a.runCut(t, task))
	approvalConfirm(t, a.reader, approvalAction(sent, "RECHECK_EXIT"))
	a.choose0037(t, "")
	return sent["caseId"].(string)
}

// recheckSteps52 每次变化后清单和批准入口同时要求补记，补记后两处同时放行。
func (a *formalExit52) recheckSteps52(t *testing.T, sent object, steps []recheckStep) {
	t.Helper()
	for _, s := range steps {
		t.Log(s.name)
		s.change(t)
		a.recheckOffer52(t, true)
		out := a.checker.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 409)
		require.Contains(t, out["message"], "核查", s.name)
		approvalConfirm(t, a.reader, approvalAction(sent, "RECHECK_EXIT"))
		a.recheckOffer52(t, false)
		pendingAction(t, a.checker, approvalAction(sent, "APPROVE"))
	}
}

// recheckOffer52 清单上的动作和提示文字必须一致，原经办仍可撤回或等批准。
func (a *formalExit52) recheckOffer52(t *testing.T, due bool) {
	t.Helper()
	row := pageList1(t, a.reader, "exits", object{})
	require.Len(t, row["linked"], 1)
	require.Equal(t, due, hasRecheck52(row["linked"].([]any)[0].(object)))
	if due {
		require.Contains(t, row["situation"], "补核")
		return
	}
	require.NotContains(t, row["situation"], "补核")
	require.Contains(t, row["situation"], "关联申请办理中")
}

// hasRecheck52 关联单是否给了补记入口，没有任何动作时后端省略该字段。
func hasRecheck52(link object) bool {
	actions, _ := link["actions"].([]any)
	for _, v := range actions {
		if v == "RECHECK_EXIT" {
			return true
		}
	}
	return false
}

// swapCard52 关闭当前卡并换成新版本，只改引用，不写任何号码。
func (a *formalExit52) swapCard52(t *testing.T) {
	t.Helper()
	db, at := a.db.Client, time.Now().UTC().Truncate(time.Microsecond)
	old := db.HcmPerProfile.Query().Where(pf.PersonID(a.job.PersonID), pf.FieldCodeIn("CARD", "BANK_CARD"), pf.ActiveUntilIsNil()).OnlyX(a.ctx)
	db.HcmPerProfile.UpdateOne(old).SetActiveUntil(at).AddVersion(1).ExecX(a.ctx)
	next := db.HcmPerProfile.Create().SetTenantID(1).SetPersonID(old.PersonID).SetFieldCode(old.FieldCode).SetEdition(old.Edition + 1)
	next.SetActiveFrom(at).SetCommandID(old.CommandID).ExecX(a.ctx)
}

// touchWork52 当前工作段换版，相当于办理期间任职范围有变。
func (a *formalExit52) touchWork52(t *testing.T) {
	t.Helper()
	n := a.db.Client.HcmPerSegment.Update().Where(gs.EmploymentID(a.job.ID), gs.ReplacedByIsNil()).AddVersion(1).SaveX(a.ctx)
	require.Positive(t, n)
}
