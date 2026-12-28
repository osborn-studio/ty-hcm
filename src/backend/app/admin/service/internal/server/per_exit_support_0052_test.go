// 改期和取消沿用两店已批准的派出关系，不能修改支援的自然止日。
package server_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	g "go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/pkg/entgo/viewer"
)

// supportCatalog52 组合两店接收和各项离职动作，不改变动作本身的字段资格。
func supportCatalog52(items []object) []object {
	rows := loanItems(slices.Clone(items))
	for _, it := range exitCatalog53(slices.Clone(items)) {
		if strings.Contains(it["action"].(string), "exit") {
			it["objects"] = rows[0]["objects"]
			rows = append(rows, it)
		}
	}
	return rows
}

// supportExit52 先在原工作建立支援，再送审原离职。
func supportExit52(t *testing.T) *closing0017 {
	t.Helper()
	a := &transferEnv{termEnv: prepareTermCatalog(t, supportCatalog52)}
	guardSlices51(t, a.fixture)
	a.priorJob(t)
	a.receivingOrg(t)
	a.allowPeriod(t, "", "")
	for _, store := range []string{"a", "b"} {
		a.exitStoreGrant(t, a.userID, "secondment", store)
		a.exitStoreGrant(t, a.account, "secondment_approve", store)
	}
	// 接收店名册查阅独立授权。
	a.exitStoreGrant(t, a.account, "roster", "b")
	a.call(t, loanPath+"publish", a.crossRule15(t, "secondment", "b"), 200)
	spec := a.loanSpec(t)
	spec["last"] = a.day.AddDate(0, 0, 3).Format(time.DateOnly)
	a.loanApply(t, spec)
	// 支援到第四天，原离职日比支援自然止日早两天。
	a.day = a.day.AddDate(0, 0, 2)
	return a.reviewSupport52(t)
}

// reviewSupport52 主岗、支援店均授权；名册仍只查本店。
func (a *transferEnv) reviewSupport52(t *testing.T) *closing0017 {
	t.Helper()
	originalUse0033(t, a.termEnv)
	officer := a.approvalAgent(t, "exit_execute", "exit_terminate")
	for _, store := range []string{"a", "b"} {
		for _, action := range []string{"exit", "reschedule_exit", "cancel_exit", "exit_withdraw"} {
			a.exitStoreGrant(t, a.userID, action, store)
		}
		a.exitStoreGrant(t, a.account, "exit_approve", store)
	}
	a.call(t, exitPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	// 通过正式建稿同时登记离职，不手工补原单。
	installPool0015(t, a.fixture)
	legacyExitInventory(t, a.fixture)
	issueVault50(t, a.reader, officer, a.checker)
	c := &closing0017{termEnv: a.termEnv, officer: officer}
	draft := a.reader.call(t, issuePath50, c.issueInput50(t), 200)
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	c.row = a.db.Client.HcmRevision.Query().Where(r.FormKey("exit")).OnlyX(viewer.NewSystemViewerContext(t.Context()))
	c.ready = approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	c.readySupport52(t)
	return c
}

// readySupport52 确认人须另有接收店确认权。
func (a *closing0017) readySupport52(t *testing.T) {
	t.Helper()
	a.grantConfirm51(t)
	agent := a.db.Client.HcmDirectGrant.Query().Where(g.ItemID("per.confirm_exit")).OnlyX(viewer.NewSystemViewerContext(t.Context()))
	(&transferEnv{termEnv: a.termEnv}).exitStoreGrant(t, agent.UserID, "confirm_exit", "b")
	a.extendWindow52(t)
	a.visibleLoan52(t, -1, 1)
	a.visibleLoan52(t, 0, 0)
}

// visibleLoan52 以仅获接收店权限的账号核查支援在指定日是否仍可见。
func (a *closing0017) visibleLoan52(t *testing.T, offset, want int) {
	t.Helper()
	q := object{"day": a.day.AddDate(0, 0, offset).Format(time.DateOnly), "grain": "SEGMENT"}
	rows := rosterQuery(t, a.checker, q)
	if sizeOf(rows["items"]) != want || want == 1 && oneRoster(t, rows)["kind"] != "SECONDMENT" {
		t.Fatal("支援日期或接收范围错误", q["day"], rows["total"])
	}
}
