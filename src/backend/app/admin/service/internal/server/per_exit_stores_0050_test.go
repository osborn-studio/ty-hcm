// 对已派发的兼岗和支援主动离职，副店也须独立核权。
package server_test

import (
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// additionalExit0050 同一雇佣跨店支援或兼岗，离职在实际生效之后。
func additionalExit0050(t *testing.T, kind string) *transferEnv {
	t.Helper()
	a := setupTransferItems(t, true, func(rows []object) []object {
		return addReplacementItems0054(confirmItems51(addExitItems(loanItems(rows))))
	})
	a.allowPeriod(t, "", "")
	for _, store := range []string{"a", "b"} {
		a.exitStoreGrant(t, a.userID, "secondment", store)
		a.exitStoreGrant(t, a.account, "secondment_approve", store)
	}
	a.call(t, loanPath+"publish", a.crossRule15(t, "secondment", "b"), 200)
	a.applyWork0050(t, kind)
	a.day = a.day.AddDate(0, 0, 1)
	return a
}

// applyWork0050 先由双方正式接收、审批和派发。
func (a *transferEnv) applyWork0050(t *testing.T, kind string) {
	t.Helper()
	spec := a.loanSpec(t)
	// 兼岗有独立编制，支援使用原主岗占用。
	if kind == "PART_TIME" {
		delete(spec, "parentOccupancy")
		delete(spec, "parentSegment")
		spec["amount"], spec["share"], spec["axis"] = "0.25", "extra", kind
		q := a.loanSource(t, spec)
		a.partTimeSeat(t, q, "0.25")
		a.applyAdditional(t, spec, q)
	} else {
		a.loanApply(t, spec)
	}
}

// TestPER0050Stores 副店经办权缺失不能建稿，补齐后原段在确认前不动。
func TestPER0050Stores(t *testing.T) {
	for _, kind := range []string{"SECONDMENT", "PART_TIME"} {
		t.Run(kind, func(t *testing.T) {
			a := additionalExit0050(t, kind)
			a.exitStoreGrant(t, a.userID, "exit", "a")
			installPool0015(t, a.fixture)
			legacyExitInventory(t, a.fixture)
			issueVault50(t, a.reader)
			q := (&closing0017{termEnv: a.termEnv}).issueInput50(t)
			a.reader.call(t, issuePath50, q, 403)
			a.exitStoreGrant(t, a.userID, "exit", "b")
			draft := a.reader.call(t, issuePath50, q, 200)
			// 预览和审批均须复核副店。
			a.exitStoreGrant(t, a.account, "exit_approve", "a")
			a.call(t, exitPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
			a.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 409)
			a.exitStoreGrant(t, a.account, "exit_approve", "b")
			sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
			approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
			a.checkOriginal0050(t, kind)
		})
	}
}

// checkOriginal0050 生效前保留副岗原止日。
func (a *transferEnv) checkOriginal0050(t *testing.T, kind string) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	row := db.HcmPerSegment.Query().Where(hcmpersegment.Kind(kind)).OnlyX(ctx)
	if row.ValidUntil == nil || row.ValidUntil.Format(time.DateOnly) != a.day.AddDate(0, 0, 2).Format(time.DateOnly) {
		t.Fatal("提前改写原止日")
	}
}

// TestPER0050LegacySide 未登记旧单的通用派发只关闭主岗，不得在副岗仍有效时新办。
func TestPER0050LegacySide(t *testing.T) {
	a := additionalExit0050(t, "SECONDMENT")
	for _, store := range []string{"a", "b"} {
		a.exitStoreGrant(t, a.userID, "exit", store)
	}
	a.reader.call(t, exitPath+"create", a.exitSource(t, exitList()), 409)
	a.checkOriginal0050(t, "SECONDMENT")
}
