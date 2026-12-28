// 支援提前结束和离职同日送审的真实申请与在办冲突。
package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
)

// jointExit45 由正式到岗的工作取得离职资格，生效日与异动共用同一个业务时钟。
func (a *formalMove7) jointExit45(t *testing.T, day int) *formalExit52 {
	e := a.prepareExit52(t, a.job)
	e.grant52(t, a.account, "confirm_exit")
	e.last = a.entry.AddDate(0, 0, day)
	return e
}

// exitDraft45 同工作先留离职草稿，独立检查两单送审次序。
func (a *formalExit52) exitDraft45(t *testing.T) object {
	q := object{"requestId": rand.Text(), "objectId": "a", "employmentNo": a.job.EmploymentNo,
		"expectedVersion": fmt.Sprint(a.job.Version), "lastDay": a.last.Format(time.DateOnly), "reason": "CONTRACT_END", "explanation": "合成到期说明"}
	return a.reader.call(t, issuePath50, q, 200)
}

// compete45 两张均已能预览的草稿，后提交的一张在锁内被拒。
func (a *formalMove7) compete45(t *testing.T, first, second object) object {
	other := pendingAction(t, a.reader, approvalAction(second, "SUBMIT"))
	sent := approvalConfirm(t, a.reader, approvalAction(first, "SUBMIT"))
	a.reader.call(t, approvalPath+"change", other, 409)
	a.reader.call(t, approvalPath+"preview", approvalAction(second, "SUBMIT"), 409)
	return sent
}

// TestPER0045FormalEndExit 支援的最后一天和离职末日相同，只有先送者可生效。
func TestPER0045FormalEndExit(t *testing.T) {
	t.Run("离职先送", func(t *testing.T) { endExit45(t, true) })
	t.Run("提前结束先送", func(t *testing.T) { endExit45(t, false) })
}

// endExit45 先正式派出再发起两个独立原单，支援不单独占编。
func endExit45(t *testing.T, exitFirst bool) {
	a := beginMoveWithCatalog45(t, formalApplicant0037{}, signedExitCatalog78)
	e := a.jointExit45(t, 2)
	a.receivePolicies45(t)
	a.assignment7(t, true)
	a.grant7(t, a.reader, "exit", "b")
	a.grant7(t, a.checker, "exit_approve", "b")
	a.grant7(t, a.checker, "confirm_exit", "b")
	// 两单都须在支援已经实际生效后发起。
	a.advance7(t, 1)
	a.createSupport45(t, a.segment7("PRIMARY"))
	a.advance7(t, 2)
	seg := a.segment7("SECONDMENT")
	end := a.reader.call(t, postEnd45, a.end45(seg.SegmentNo, a.date7(2)), 200)
	exit := e.exitDraft45(t)
	if exitFirst {
		e.approved52(t, a.compete45(t, exit, end))
		e.confirm51(t)
	} else {
		a.apply7(t, a.compete45(t, end, exit))
	}
	a.endExitResult45(t, exitFirst)
}

// endExitResult45 单独结束保留父岗，离职才关闭主岗且只释放一次。
func (a *formalMove7) endExitResult45(t *testing.T, exitFirst bool) {
	support, main := a.segment7("SECONDMENT"), a.segment7("PRIMARY")
	db, ctx := a.db.Client, a.ctx
	if support.ValidUntil == nil || support.ValidUntil.Format(time.DateOnly) != a.date7(3) || db.HcmPerSeat.Query().Where(hcmperseat.SegmentID(support.ID)).ExistX(ctx) {
		t.Fatal("支援末日或占用不符")
	}
	seat := db.HcmPerSeat.Query().Where(hcmperseat.SegmentID(main.ID)).OnlyX(ctx)
	// 只有离职会关闭主岗并退还原实占。
	if !exitFirst {
		if main.ValidUntil != nil || seat.State != "USED" || seat.ValidUntil != nil || db.HcmPerExitCurrent.Query().ExistX(ctx) {
			t.Fatal("提前结束支援误办离职或退额")
		}
		return
	}
	if main.ValidUntil == nil || !main.ValidUntil.Equal(*support.ValidUntil) || seat.State != "RELEASED" || seat.ValidUntil == nil || !seat.ValidUntil.Equal(*main.ValidUntil) {
		t.Fatal("离职未按同一截止退额")
	}
}
