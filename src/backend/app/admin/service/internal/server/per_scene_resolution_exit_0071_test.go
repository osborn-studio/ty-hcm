// P70 使用真实离职确认和归属申请，分别核实两种提交顺序。
package server_test

import (
	"crypto/rand"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// exitPair70 保留离职确认原件和两份独立档案的永久号。
type exitPair70 struct {
	*formalExit52        // 原工作与离职确认。
	done          object // 已确认的离职回执。
	left          string // 离职人员号。
	other         string // 另一公司重复档案号。
}

// pairExit70 沿用正式离职流程，另在乙公司建立一份同卡档案。
func pairExit70(t *testing.T) *exitPair70 {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Extend: func(rows []object) []object {
		return pairCatalog29(formalExitCatalog52(rows))
	}})
	// 两份工作使用同卡，排除卡号不一致造成的拒绝。
	a := x.prepareExit52(t, x.employ0037(t, formalApplicant0037{}))
	b := x.employ0037(t, formalApplicant0037{Company: "co2", Card: x.person.Card})
	require.NotEqual(t, a.job.PersonID, b.PersonID)
	// 让合拆与离职许可覆盖停权和历史补正日，原工作按核准截止实际收权。
	pairOffice29(t, x)
	a.grant52(t, a.account, "confirm_exit")
	a.grant52(t, a.maker.User.UserID, "restore_exit")
	a.grant52(t, a.account, "restore_exit_approve")
	a.extend71(a.last)
	a.issue52(t)
	done := a.confirm51(t)
	people := a.db.Client.HcmPerPerson
	return &exitPair70{a, done, people.GetX(a.ctx, a.job.PersonID).PersonNo, people.GetX(a.ctx, b.PersonID).PersonNo}
}

// request70 撤销必须以已执行的合并为前件，并严格反向归还。
func (x *exitPair70) request70(t *testing.T, kind string) object {
	t.Helper()
	q := object{"kind": "MERGE", "fromNumber": x.left, "toNumber": x.other, "objectId": "a", "reason": "合成归属核对", "requestId": rand.Text()}
	// 合并本身必须能够办成，不能用错误修订制造拒绝。
	if kind == "SPLIT" {
		applied := pairApply29(t, x.formal0037, q)
		require.Equal(t, "APPLIED", applied["execution"])
		q["kind"], q["fromNumber"], q["toNumber"] = kind, x.other, x.left
		q["requestId"], q["mergeRevisionId"] = rand.Text(), applied["revisionId"]
	}
	// 在原末日后第二天办理，延后一天只补已结束的历史。
	x.choose0037(t, x.last.AddDate(0, 0, 2).Format(time.DateOnly))
	return q
}

// correction70 预览和实际提交均引用同一份离职确认及新末日。
func (x *exitPair70) correction70() object {
	return correction53(x.done, x.last.AddDate(0, 0, 1).Format(time.DateOnly))
}

// refused70 检查业务原因，并从数据库核对后单未落地、原截止和雇佣期间未变。
func (x *exitPair70) refused70(t *testing.T, path string, q object) object {
	t.Helper()
	db := x.db.Client
	before := db.HcmPerDocket.Query().CountX(x.ctx)
	reply := x.reader.call(t, path, q, 409)
	require.Equal(t, "PER_CONFLICT", reply["reason"])
	// 离职日期含末日，工作区间右端为次日。
	require.Equal(t, before, db.HcmPerDocket.Query().CountX(x.ctx))
	cut := db.HcmPerExitCurrent.Query().OnlyX(x.ctx)
	require.Equal(t, "CONFIRMED", cut.State)
	require.Equal(t, x.done["assignmentLast"], cut.LastDay.Format(time.DateOnly))
	until := db.HcmPerEmployment.GetX(x.ctx, x.job.ID).ValidUntil
	require.NotNil(t, until)
	require.True(t, until.Equal(x.last.AddDate(0, 0, 1)))
	return reply
}

// TestPER0071CorrectionBeforePair 更正在审时，合并和撤销合并都不能另开一单。
func TestPER0071CorrectionBeforePair(t *testing.T) {
	// 合并与撤销合并各自使用独立企业，避免前件互相影响。
	for _, kind := range []string{"MERGE", "SPLIT"} {
		t.Run(kind, func(t *testing.T) {
			x := pairExit70(t)
			q := x.request70(t, kind)
			sent := approvalConfirm(t, x.reader, x.correction70())
			require.Equal(t, "PENDING", sent["state"])
			x.refused70(t, pairPath29+"open", q)
		})
	}
}

// pairFirst70 未提交草稿不拦更正，送审后预览与持原签名的提交都必须拒绝。
func pairFirst70(t *testing.T, kind string) {
	t.Helper()
	x := pairExit70(t)
	q := x.request70(t, kind)
	draft := x.reader.call(t, pairPath29+"open", q, 200)
	signed := pendingAction(t, x.reader, x.correction70())
	// 仅改变合拆单的送审状态，沿用原确认回执和拟更正日期。
	sent := pairReview29(t, x.reader, draft, "SUBMIT")
	require.Equal(t, "PENDING", sent["state"])
	x.refused70(t, approvalPath+"preview", x.correction70())
	x.refused70(t, approvalPath+"change", signed)
}

// TestPER0071PairBeforeCorrection 合并在审时拒绝原离职更正。
func TestPER0071PairBeforeCorrection(t *testing.T) {
	pairFirst70(t, "MERGE")
}

// TestPER0071SplitBeforeCorrection 撤销合并在审时拒绝原离职更正。
func TestPER0071SplitBeforeCorrection(t *testing.T) {
	pairFirst70(t, "SPLIT")
}
