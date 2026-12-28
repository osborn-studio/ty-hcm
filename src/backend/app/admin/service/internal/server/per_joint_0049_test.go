// P118 由正式入职工作出发，逐类核对双人发布锁、独立终止及后续再办。
package server_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmperclaim"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdecision"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmpernumberhold"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
)

// catalog49 终止和执行分别授权。跨公司处置须同时覆盖两个公司叶子。
func catalog49(items []object) []object {
	rows := formalExitCatalog52(reservationCatalog44(items))
	rows = moveCatalogAdd(rows, rows[0]["objects"].([]object), "term_terminate", moveExec7("term"))
	for _, row := range rows {
		if row["action"] == "transfer_execute" {
			return moveCatalogAdd(rows, row["objects"].([]object), "transfer_terminate", moveExec7("assignment"))
		}
	}
	panic("缺少调动执行目录")
}

// facts49 保存所有正式工作、岗位、待遇、主号和实占，防止跨公司或跨岗部分生效。
func (a *formalMove7) facts49(t *testing.T) string {
	db, ctx := a.db.Client, a.ctx
	rows := []any{
		db.HcmPerEmployment.Query().Order(ent.Asc("id")).AllX(ctx),
		db.HcmPerSegment.Query().Order(ent.Asc("id")).AllX(ctx),
		db.HcmPerTerm.Query().Order(ent.Asc("id")).AllX(ctx),
		db.HcmPerPay.Query().Order(ent.Asc("id")).AllX(ctx),
		db.HcmPerStaffUse.Query().Order(ent.Asc("id")).AllX(ctx),
		db.HcmPerSeat.Query().Where(u.State("USED")).Order(ent.Asc("id")).AllX(ctx),
	}
	body, err := json.Marshal(rows)
	require.NoError(t, err)
	return string(body)
}

// prepare49 启用前送审，第三日当地零时起生效，调入只锁调出侧。
func (a *formalMove7) prepare49(t *testing.T, form string) {
	a.grant7(t, a.officer, form+"_terminate", "a")
	from, until := a.date7(3), a.date7(5)
	at := a.lockActivation45(t, from)
	if form == "transfer" {

		q := a.publication11(t, "APPROVAL", "LOCK", object{"businessCode": "TRANSFER", "activatedAt": at})
		q.Draft.Key, q.Draft.From, q.Draft.Until = "period-lock", from, until
		a.confirmDraft11(t, a.maker, a.checkerHR, q)
	} else {
		a.lock45(t, from, until, at)
	}
	a.advance7(t, 1)
}

// terminate49 无锁时拒绝异常关闭，受阻后才允许独立终止和同请求重放。
func (a *formalMove7) terminate49(t *testing.T, sent object, before string) {
	t.Helper()
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	a.officer.call(t, approvalPath+"preview", endRequest(ready), 409)
	rev := a.lockDocket45(t, fmt.Sprint(sent["caseId"])).RevisionID
	a.advance7(t, 3)
	b := a.blockLockedEnd45(t, ready)
	require.Equal(t, before, a.facts49(t))
	// 原工作不释放，只有本次预留随终止退回。
	db, ctx := a.db.Client, a.ctx
	seats := db.HcmPerSeat.Query().Where(u.RevisionID(rev), u.State("HELD")).IDsX(ctx)
	numbers := db.HcmPerNumberHold.Query().Where(h.RevisionID(rev), h.State("RESERVED")).IDsX(ctx)
	q := endRequest(b)
	q["reason"] = "核准锁期内尚未执行，凭本次受阻依据终止"
	done := approvalConfirm(t, a.officer, q)
	require.Equal(t, "TERMINATED", done["execution"])
	require.Equal(t, done["executionVersion"], a.officer.call(t, approvalPath+"change", q, 200)["executionVersion"])
	a.closed49(t, rev, seats, numbers)
	require.Equal(t, before, a.facts49(t))
}

// closed49 独立关单决定、释放的在办、被退回的预占和号额均精确对应本修订。
func (a *formalMove7) closed49(t *testing.T, rev int64, seats, numbers []int64) {
	db, ctx := a.db.Client, a.ctx
	claim := db.HcmPerClaim.Query().Where(c.RevisionID(rev)).OnlyX(ctx)
	require.Equal(t, "RELEASED", claim.State)
	require.NotNil(t, claim.ClosedAt)
	decision := db.HcmPerDecision.Query().Where(d.RevisionID(rev), d.State("COMPLETED")).OnlyX(ctx)
	require.NotNil(t, decision.ReasonRef)
	// 重放不能再建预留或退回其他修订的号额。
	rows := db.HcmPerSeat.Query().Where(u.RevisionID(rev)).AllX(ctx)
	require.Len(t, rows, len(seats))
	for _, seat := range rows {
		require.Contains(t, seats, seat.ID)
		require.Equal(t, "RELEASED", seat.State)
	}
	holds := db.HcmPerNumberHold.Query().Where(h.RevisionID(rev)).AllX(ctx)
	require.Len(t, holds, len(numbers))
	for _, hold := range holds {
		require.Contains(t, numbers, hold.ID)
		require.Equal(t, "RETURNED", hold.State)
	}
}

// TestPER0049FormalTermination 同一关单路径分别核对会改待遇、状态、任职和编制的申请。
func TestPER0049FormalTermination(t *testing.T) {
	for _, act := range []string{"pay_change", "regularize", "promote", "relation_change"} {
		t.Run(act, func(t *testing.T) { term49(t, act) })
	}
	// 跨公司、跨门店、换组和增减岗位分别准备各自的在职事实。
	for _, kind := range []string{"company", "store", "group"} {
		t.Run(kind, func(t *testing.T) { transfer49(t, kind) })
	}
	for _, kind := range []string{"add", "end", "exempt", "endExempt", "support", "endSupport"} {
		t.Run(kind, func(t *testing.T) { assignment49(t, kind) })
	}
}

// term49 调薪清退后再办离职，试用、职级、用工类型终止后原期间不能改变。
func term49(t *testing.T, act string) {
	a := beginMoveWithCatalog45(t, formalApplicant0037{TrialDays: 1}, catalog49)
	a.term7(t, act)
	var exit *formalExit52
	if act == "pay_change" {
		exit = a.jointExit45(t, 5)
	}
	a.prepare49(t, "term")
	before := a.facts49(t)
	path, q := a.termRequest49(act)
	a.terminate49(t, a.send7(t, path, q), before)
	// 不改原工作版本，应能以同一工作办理正常离职并由后台收权。
	if exit != nil {
		exit.issue52(t)
		exit.confirm51(t)
		job := a.db.Client.HcmPerEmployment.GetX(a.ctx, a.job.ID)
		require.NotNil(t, job.ExitRef)
		require.Equal(t, a.date7(6), job.ValidUntil.Format("2006-01-02"))
	}
}

// termRequest49 均以锁期首日为生效日。
func (a *formalMove7) termRequest49(act string) (string, object) {
	q := a.action7(3)
	switch act {
	case "pay_change":
		q["kind"], q["amount"] = "PAY", "12947.58"
	case "regularize":
		q["kind"] = "PROBATION"
	case "promote":
		q["kind"], q["target"] = "GRADE", object{"grade": "rank-3"}
	case "relation_change":
		q["relation"], q["occupy"], q["exemptReason"] = "LABOR", false, "核准免占"
		return relationChange46, q
	}
	return movePath44, q
}
