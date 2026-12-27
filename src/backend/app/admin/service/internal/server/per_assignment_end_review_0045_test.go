// 评审补齐提前结束的跨日首次提交、重提保留原提交日及正式配置锁期。
package server_test

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
)

// endLaterSetup45 建一份自然止日晚于首次提交日的兼岗并在次日后停在第 2 天。
func endLaterSetup45(t *testing.T) (*formalMove7, string) {
	t.Helper()
	a := beginMove7(t, formalApplicant0037{})
	a.post7(t, 4001, true)
	a.assignment7(t, false)
	a.advance7(t, 1)
	in := a.partInput7(true)
	in["lastDay"] = a.date7(7)
	a.apply7(t, a.send7(t, postChange45, in))
	a.advance7(t, 2)
	return a, a.segment7("PART_TIME").SegmentNo
}

// returnEnd45 以普通退回自动新稿并核对修订递增。
func (a *formalMove7) returnEnd45(t *testing.T, sent object) object {
	t.Helper()
	back := approvalAction(sent, "RETURN")
	back["reason"] = "请按最新安排重新提交"
	returned := approvalConfirm(t, a.checker, back)
	if returned["state"] != "DRAFT" || returned["revisionNo"] != "2" {
		t.Fatal("退回未生成新稿", returned["state"], returned["revisionNo"])
	}
	return returned
}

// TestPER0045FormalEndDraftLater 建稿后跨日首次提交刷新摘要，退回重提不覆盖首次提交日。
func TestPER0045FormalEndDraftLater(t *testing.T) {
	a, segment := endLaterSetup45(t)
	draft := a.reader.call(t, postEnd45, a.end45(segment, a.date7(4)), 200)
	a.advance7(t, 3)
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	if sent["state"] != "PENDING" {
		t.Fatal("跨日首次提交未进入审批", sent["state"], sent["issue"])
	}
	// 普通退回自动新稿，之后在所选末日已过时重提仍保留首次提交日。
	returned := a.returnEnd45(t, sent)
	a.advance7(t, 5)
	again := approvalConfirm(t, a.reader, approvalAction(returned, "SUBMIT"))
	if again["state"] != "PENDING" {
		t.Fatal("退回重提覆盖了首次提交日或摘要", again["state"], again["issue"])
	}
}

// revoke7 通过真实管理入口撤销某个门店动作直授，供两侧权限缺失验证。
func (a *formalMove7) revoke7(t *testing.T, actor *fixture, action, store string) {
	t.Helper()
	id := a.db.Client.User.Query().Where(user.Username(actor.login["username"].(string))).OnlyIDX(a.ctx)
	g, err := a.db.Client.HcmDirectGrant.Query().Where(hcmdirectgrant.TenantID(1), hcmdirectgrant.UserID(int64(id)),
		hcmdirectgrant.ItemID("per."+action), hcmdirectgrant.ObjectID(store), hcmdirectgrant.RevokedAtIsNil()).Only(a.ctx)
	ensure(t, err)
	q := directRequest(t, a.fixture, id, "REVOKE")
	q["recordId"], q["recordVersion"] = g.ID, g.Version
	directCommit(t, a.fixture, q)
}

// TestPER0045FormalEndBothStores 发起与审批都同时要求原主职店与接收店对应权限。
func TestPER0045FormalEndBothStores(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{})
	_, sup := a.partSupportSetup45(t)
	// 发起：只有原店主职权限、缺接收店权限时必须拒绝，且与查无此段同样隐藏。
	a.revoke7(t, a.reader, "secondment", "b")
	a.reader.call(t, postEndPreview45, a.end45(sup.SegmentNo, a.date7(4)), 404)
	a.grant7(t, a.reader, "secondment", "b")
	a.revoke7(t, a.reader, "secondment", "a")
	a.reader.call(t, postEndPreview45, a.end45(sup.SegmentNo, a.date7(4)), 403)
	a.grant7(t, a.reader, "secondment", "a")
	sent := a.send7(t, postEnd45, a.end45(sup.SegmentNo, a.date7(4)))
	if sent["state"] != "PENDING" {
		t.Fatal("正常提交未进入审批", sent["state"], sent["issue"])
	}
	// 审批：原店审批权限仍在但接收店审批权缺失时不能批准。
	a.revoke7(t, a.checker, "secondment_approve", "b")
	a.checker.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 403)
}

// TestPER0045FormalEndApprovalSource 审批时只有接收店权限、缺原主职店权限也拒绝。
func TestPER0045FormalEndApprovalSource(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{})
	_, sup := a.partSupportSetup45(t)
	sent := a.send7(t, postEnd45, a.end45(sup.SegmentNo, a.date7(4)))
	if sent["state"] != "PENDING" {
		t.Fatal("正常提交未进入审批", sent["state"], sent["issue"])
	}
	a.revoke7(t, a.checker, "secondment_approve", "a")
	a.checker.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 403)
}

// TestPER0045FormalEndExecuteStores 执行时两侧执行权限缺一不可，缺任一侧都不能派发。
func TestPER0045FormalEndExecuteStores(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{})
	_, sup := a.partSupportSetup45(t)
	sent := a.send7(t, postEnd45, a.end45(sup.SegmentNo, a.date7(4)))
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	// 接收店执行权缺失时拒绝；恢复后只因未到日返回冲突。
	a.revoke7(t, a.officer, "secondment_execute", "b")
	a.officer.call(t, approvalPath+"preview", entryAction(ready, "DISPATCH"), 403)
	a.grant7(t, a.officer, "secondment_execute", "b")
	a.officer.call(t, approvalPath+"preview", entryAction(ready, "DISPATCH"), 409)
	// 原主职店执行权缺失时拒绝；恢复后仍只因未到日返回冲突。
	a.revoke7(t, a.officer, "secondment_execute", "a")
	a.officer.call(t, approvalPath+"preview", entryAction(ready, "DISPATCH"), 403)
	a.grant7(t, a.officer, "secondment_execute", "a")
	a.officer.call(t, approvalPath+"preview", entryAction(ready, "DISPATCH"), 409)
}
