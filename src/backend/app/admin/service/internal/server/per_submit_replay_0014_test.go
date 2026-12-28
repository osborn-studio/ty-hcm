// 同一原单的多次送审各有独立受理号，旧请求只能核对当时送出的修订。
package server_test

import (
	"crypto/rand"
	"maps"
	"slices"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0014SubmitReplay 撤回和退回重开后，用原号回查第一次送审。
func TestPER0014SubmitReplay(t *testing.T) {
	for _, action := range []string{"RETURN", "WITHDRAW"} {
		t.Run(action, func(t *testing.T) {
			a, draft, _ := docketTerms14(t)
			original := approvalAction(draft, "SUBMIT")
			first := approvalConfirm(t, a.reader, original)
			// 原提交人撤回或由独立审批人退回后重送。
			q, actor, state := approvalAction(first, action), a.reader, "WITHDRAWN"
			if action == "RETURN" {
				q["reason"], actor, state = "调整异动日期", a.checker, "RETURNED"
			}
			fresh := approvalConfirm(t, actor, q)
			next := approvalConfirm(t, a.reader, approvalAction(fresh, "SUBMIT"))
			if first["acceptNo"] == "" || next["revisionNo"] != "2" || first["acceptNo"] == next["acceptNo"] {
				t.Fatal("两次送审缺少独立受理")
			}
			a.checkSubmitReplay14(t, original, first, state)
		})
	}
}

// checkSubmitReplay14 核对原修订最新状态，伪造新键、同键改内容或失权都不能回读。
func (a *termEnv) checkSubmitReplay14(t *testing.T, original, first object, state string) {
	t.Helper()
	before := legacyCounts18(t, a.fixture)
	got := a.reader.call(t, approvalPath+"change", original, 200)
	if got["acceptNo"] != first["acceptNo"] || got["revisionId"] != first["revisionId"] || got["revisionNo"] != "1" || got["state"] != state {
		t.Fatalf("首次送审重放返回错误修订 %v，状态 %v", got["revisionNo"], got["state"])
	}
	// 原键改内容和新键重用旧版本均不可写。
	for key, value := range map[string]string{"requestId": rand.Text(), "expectedVersion": "99"} {
		altered := maps.Clone(original)
		altered[key] = value
		a.reader.call(t, approvalPath+"change", altered, 409)
	}
	if !slices.Equal(before, legacyCounts18(t, a.fixture)) {
		t.Fatal("回查变更了受理、任务、名额或事件")
	}
	a.revokeSubmit14(t)
	a.reader.call(t, approvalPath+"change", original, 403)
}

// revokeSubmit14 保留原账号、原绑定和审批流程，只撤回该异动发起权。
func (a *termEnv) revokeSubmit14(t *testing.T) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	grant := a.db.Client.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.regularize"), hcmdirectgrant.UserID(int64(a.userID))).OnlyX(ctx)
	q := directRequest(t, a.fixture, a.userID, "REVOKE")
	q["recordId"], q["recordVersion"] = grant.ID, grant.Version
	directCommit(t, a.fixture, q)
}

// TestPER0014SubmitReplayLegacy 旧指派手动重开也不能把第一次受理解释为新稿。
func TestPER0014SubmitReplayLegacy(t *testing.T) {
	a := approvalSetup(t)
	saved := a.completeEntry(t, true)
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	q := approvalAction(saved, "SUBMIT")
	first := approvalConfirm(t, a.reader, q)
	back := approvalAction(first, "RETURN")
	back["reason"] = "请更正到岗日"
	returned := approvalConfirm(t, a.checker, back)
	// 旧指派单独重开，随后也能再次送审。
	fresh := approvalConfirm(t, a.reader, approvalAction(returned, "REVISE"))
	approvalConfirm(t, a.reader, approvalAction(fresh, "SUBMIT"))
	got := a.reader.call(t, approvalPath+"change", q, 200)
	if got["acceptNo"] != first["acceptNo"] || got["revisionId"] != first["revisionId"] || got["state"] != "RETURNED" {
		t.Fatal("旧指派回查未定位第一笔受理")
	}
}
