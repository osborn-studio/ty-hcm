// 评审补齐提前结束的跨日首次提交、重提保留原提交日及正式配置锁期。
package server_test

import (
	"context"
	"crypto/rand"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbookorg"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperiodlock"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
)

// endLaterSetup45 建一份自然止日晚于首次提交日的兼岗并在次日后停在第 2 天。
func endLaterSetup45(t *testing.T) (*formalMove7, string) {
	t.Helper()
	return endLaterWithCatalog45(t, moveCatalog7, false, nil)
}

// endLockSetup45 在第 0 天正式核准锁，再建立跨日在途提前结束场景。
func endLockSetup45(t *testing.T) (*formalMove7, string) {
	t.Helper()
	configure := func(a *formalMove7) { a.lock45(t, a.date7(3), a.date7(5), a.lockActivation45(t, a.date7(3))) }
	return endLaterWithCatalog45(t, moveCatalog7, false, configure)
}

// endLaterWithCatalog45 允许撤回和锁配置等独立动作进入同一正式提前结束场景。
func endLaterWithCatalog45(t *testing.T, extend func([]object) []object, withdraw bool, configure func(*formalMove7)) (*formalMove7, string) {
	t.Helper()
	a := beginMoveWithCatalog45(t, formalApplicant0037{}, extend)
	if configure != nil {
		configure(a)
	}
	if withdraw {
		a.grant7(t, a.reader, "secondment_withdraw", "a")
	}
	// 岗位、兼岗和审批继续走真实配置与生效链。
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

// endWithdrawCatalog45 在提前结束目录中增加独立撤回动作。
func endWithdrawCatalog45(items []object) []object {
	items = moveCatalog7(items)
	stores := items[0]["objects"].([]object)
	return moveCatalogAdd(items, stores, "secondment_withdraw", approvalProfile("withdraw", moveFields7("assignment")))
}

// TestPER0045FormalEndWithdrawLater 撤回后跨日重提保留首次提交日，末日已过仍可恢复原审批。
func TestPER0045FormalEndWithdrawLater(t *testing.T) {
	a, segment := endLaterWithCatalog45(t, endWithdrawCatalog45, true, nil)
	draft := a.reader.call(t, postEnd45, a.end45(segment, a.date7(4)), 200)
	a.advance7(t, 3)
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	withdrawn := approvalConfirm(t, a.reader, approvalAction(sent, "WITHDRAW"))
	if withdrawn["state"] != "DRAFT" || withdrawn["revisionNo"] != "2" {
		t.Fatal("撤回未生成新稿", withdrawn["state"], withdrawn["revisionNo"])
	}
	a.advance7(t, 5)
	again := approvalConfirm(t, a.reader, approvalAction(withdrawn, "SUBMIT"))
	if again["state"] != "PENDING" {
		t.Fatal("撤回重提覆盖了首次提交日或摘要", again["state"], again["issue"])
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

// setPrimaryStore45 改变当前主职门店以模拟同公司调店已生效，不改本提前结束原单。
func (a *formalMove7) setPrimaryStore45(t *testing.T, changed bool) {
	t.Helper()
	org := int64(4001)
	if changed {
		org = int64(a.db.Client.OrgUnit.Query().Where(orgunit.Code("A")).OnlyIDX(a.ctx))
	}
	a.db.Client.HcmPerSegment.UpdateOneID(a.segment7("PRIMARY").ID).SetOrgID(org).ExecX(a.ctx)
}

// noPrimarySegment45 目标段读取后模拟当前 PRIMARY 已消失，不改持久行业务事实。
func noPrimarySegment45(n *atomic.Int32) ent.Interceptor {
	return ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			if n.Add(1) == 2 {
				return []*ent.HcmPerSegment{}, nil
			}
			return next.Query(ctx, q)
		})
	})
}

// cutBook45 临时在所选末日截断原主职门店的主核算映射，返回恢复函数。
func (a *formalMove7) cutBook45(t *testing.T) func() {
	t.Helper()
	return a.cutBookOn45(t, a.date7(2))
}

// cutBookOn45 临时在指定日截断原主职门店的主核算映射，返回恢复函数。
func (a *formalMove7) cutBookOn45(t *testing.T, day string) func() {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	link := db.HcmBookOrg.Query().Where(hcmbookorg.BookID(a.book.ID), hcmbookorg.Business("HR"),
		hcmbookorg.Purpose("PRIMARY"), hcmbookorg.OrgID(4001)).OnlyX(ctx)
	loc, err := time.LoadLocation(a.book.TimeZone)
	ensure(t, err)
	cut, err := time.ParseInLocation(time.DateOnly, day, loc)
	ensure(t, err)
	old := link.ValidUntil
	db.HcmBookOrg.UpdateOneID(link.ID).SetValidUntil(cut).ExecX(ctx)
	return func() { a.restoreBook45(t, link.ID, old) }
}

// restoreBook45 恢复原主核算映射的开放止期或原止期。
func (a *formalMove7) restoreBook45(t *testing.T, id int64, old *time.Time) {
	t.Helper()
	u := a.db.Client.HcmBookOrg.UpdateOneID(id)
	if old == nil {
		u.ClearValidUntil().ExecX(a.ctx)
		return
	}
	u.SetValidUntil(*old).ExecX(a.ctx)
}

// TestPER0045FormalEndStaleAuthority 审批和执行重查当前主职门店与核算主账，变化必须拒绝。
func TestPER0045FormalEndStaleAuthority(t *testing.T) {
	a, segment := endReady45(t)
	sent := a.send7(t, postEnd45, a.end45(segment, a.date7(2)))
	// 审批前主职门店变化即拒绝，恢复后核算主账变化也拒绝。
	a.setPrimaryStore45(t, true)
	a.checker.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 403)
	a.setPrimaryStore45(t, false)
	restore := a.cutBook45(t)
	a.checker.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 403)
	restore()
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	// 执行前任一事实再次变化都不能派发，恢复后才按原单生效。
	a.setPrimaryStore45(t, true)
	a.officer.call(t, approvalPath+"preview", entryAction(ready, "DISPATCH"), 409)
	a.setPrimaryStore45(t, false)
	restore = a.cutBook45(t)
	a.officer.call(t, approvalPath+"preview", entryAction(ready, "DISPATCH"), 409)
	restore()
	if got := approvalConfirm(t, a.officer, entryAction(ready, "DISPATCH")); got["execution"] != "APPLIED" {
		t.Fatal("恢复原主职与主账后未按原单生效", got["execution"], got["issue"])
	}
}

// TestPER0045FormalEndCurrentBookAfterLastDay 末日后执行仍须核对当天主账，旧账不得沿用历史覆盖。
func TestPER0045FormalEndCurrentBookAfterLastDay(t *testing.T) {
	a, segment := endReady45(t)
	sent := a.send7(t, postEnd45, a.end45(segment, a.date7(2)))
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	a.advance7(t, 3)
	// 所选末日第 2 天仍有旧账覆盖，执行当天第 3 天已无该主账。
	restore := a.cutBookOn45(t, a.date7(3))
	a.officer.call(t, approvalPath+"preview", entryAction(ready, "DISPATCH"), 409)
	restore()
}

// sameEndReply45 忽略跟踪元数据，拒绝内容必须与不存在完全一致。
func sameEndReply45(t *testing.T, left, right object) {
	t.Helper()
	delete(left, "metadata")
	delete(right, "metadata")
	if left["reason"] != "PER_FORBIDDEN" || !reflect.DeepEqual(left, right) {
		t.Fatal("无权与不存在的提前结束结果可区分", left, right)
	}
}

// sameEndHiddenReply45 有原店权限时，无权与不存在也必须返回同一 PER_NOT_FOUND。
func sameEndHiddenReply45(t *testing.T, left, right object) {
	t.Helper()
	delete(left, "metadata")
	delete(right, "metadata")
	if left["reason"] != "PER_NOT_FOUND" || !reflect.DeepEqual(left, right) {
		t.Fatal("有原店权限时仍可探测提前结束关系", left, right)
	}
}

// TestPER0045FormalEndWrongSourceHidesLookup 有原店权限但非实际主职门店时也不得探测工作、段或主职状态。
func TestPER0045FormalEndWrongSourceHidesLookup(t *testing.T) {
	a, segment := endReady45(t)
	existing := a.end45(segment, a.date7(2))
	missing := a.end45("missing00", a.date7(2))
	absent := a.reader.call(t, postEndPreview45, missing, 404)
	before := a.db.Client.HcmCase.Query().CountX(a.ctx)
	// 主职门店不符时，预览和正式创建都与不存在一致。
	a.setPrimaryStore45(t, true)
	seen := a.reader.call(t, postEndPreview45, existing, 404)
	sameEndHiddenReply45(t, absent, seen)
	created := a.reader.call(t, postEnd45, existing, 404)
	sameEndHiddenReply45(t, absent, created)
	if a.db.Client.HcmCase.Query().CountX(a.ctx) != before {
		t.Fatal("主职门店不符的无权创建登记了原单")
	}
	a.setPrimaryStore45(t, false)
	// 无有效主职同样不能通过 409 暴露段存在。
	var queries atomic.Int32
	a.db.Client.HcmPerSegment.Intercept(noPrimarySegment45(&queries))
	noPrimary := a.reader.call(t, postEndPreview45, existing, 404)
	sameEndHiddenReply45(t, absent, noPrimary)
}

// TestPER0045FormalEndUnauthorizedHidesLookup 先验原店发起权限，不查人和任职段，且不登记原单。
func TestPER0045FormalEndUnauthorizedHidesLookup(t *testing.T) {
	a, segment := endReady45(t)
	existing := a.end45(segment, a.date7(2))
	missingSeg := a.end45("missing00", a.date7(2))
	missingJob := a.end45(segment, a.date7(2))
	missingJob["employmentNo"] = "missing-job"
	// 终审人没有发起兼岗权限；已有段与不存在的段、工作都返回同一无权结果。
	seen := a.checker.call(t, postEndPreview45, existing, 403)
	absent := a.checker.call(t, postEndPreview45, missingSeg, 403)
	absentJob := a.checker.call(t, postEndPreview45, missingJob, 403)
	sameEndReply45(t, seen, absent)
	sameEndReply45(t, seen, absentJob)
	// 正式创建入口同样先验权且无权时不留下原单或审批。
	before := a.db.Client.HcmCase.Query().CountX(a.ctx)
	created := a.checker.call(t, postEnd45, existing, 403)
	missing := a.checker.call(t, postEnd45, missingSeg, 403)
	sameEndReply45(t, created, missing)
	if a.db.Client.HcmCase.Query().CountX(a.ctx) != before {
		t.Fatal("无权发起登记了原单")
	}
}

// TestPER0045FormalEndNormalReturnSameReason 普通退回理由同文也不能被当成系统强制退回。
func TestPER0045FormalEndNormalReturnSameReason(t *testing.T) {
	a, segment := endReady45(t)
	sent := a.send7(t, postEnd45, a.end45(segment, a.date7(2)))
	back := approvalAction(sent, "RETURN")
	// 自然止日尚未越过，普通退回只是理由文字与系统强制理由相同。
	back["reason"] = "已越过原自然止日，提前结束申请退回"
	returned := approvalConfirm(t, a.checker, back)
	if returned["state"] != "DRAFT" || returned["revisionNo"] != "2" {
		t.Fatal("普通退回未生成新稿", returned["state"], returned["revisionNo"])
	}
	resubmitted := approvalConfirm(t, a.reader, approvalAction(returned, "SUBMIT"))
	if resubmitted["state"] != "PENDING" {
		t.Fatal("普通退回新稿未进入审批", resubmitted["state"], resubmitted["issue"])
	}
	approved := approvalConfirm(t, a.checker, approvalAction(resubmitted, "APPROVE"))
	if approved["state"] != "APPROVED" || approved["revisionNo"] != "2" {
		t.Fatal("普通退回理由同文被误判为系统强制退回", approved["state"], approved["revisionNo"], approved["issue"])
	}
}

// TestPER0045FormalEndStaleApproveSameReason 普通退回同文后旧批准重放不能被误改成退回回读。
func TestPER0045FormalEndStaleApproveSameReason(t *testing.T) {
	a, segment := endReady45(t)
	sent := a.send7(t, postEnd45, a.end45(segment, a.date7(2)))
	back := approvalAction(sent, "RETURN")
	// 普通退回使用与系统强制退回相同的理由文字，并固定请求号定位旧命令。
	back["reason"] = "已越过原自然止日，提前结束申请退回"
	view := a.checker.call(t, approvalPath+"preview", back, 200)
	back["requestId"], back["proof"] = rand.Text(), view["proof"]
	returned := a.checker.call(t, approvalPath+"change", back, 200)
	if returned["state"] != "DRAFT" || returned["revisionNo"] != "2" {
		t.Fatal("普通退回未生成新稿", returned["state"], returned["revisionNo"])
	}
	// 旧批准请求不应因理由同文被改写成退回命令回读。
	stale := approvalAction(sent, "APPROVE")
	stale["requestId"], stale["proof"] = back["requestId"], back["proof"]
	a.checker.call(t, approvalPath+"change", stale, 409)
}

// lock45 经正式配置准备与独立核准发布锁期，不直接写锁记录。
func (a *formalMove7) lock45(t *testing.T, from, until, activated string) {
	t.Helper()
	spec := object{"schemaVersion": 1, "subtype": "LOCK", "companyKey": "co1", "bookScope": []int64{a.book.ID}, "orgScope": []int64{4001},
		"zone": a.book.TimeZone, "business": "PER", "basis": "lock-basis", "businessCode": "MOVE", "activatedAt": activated}
	d := a.publication11(t, "APPROVAL", "LOCK", spec)
	d.Draft.Key, d.Draft.From, d.Draft.Until = "period-lock-move", from, until
	a.confirmDraft11(t, a.maker, a.checkerHR, d)
}

// lockActivation45 返回指定业务日当地零时的带时区启用时刻。
func (a *formalMove7) lockActivation45(t *testing.T, day string) string {
	t.Helper()
	loc, err := time.LoadLocation(a.book.TimeZone)
	ensure(t, err)
	at, err := time.ParseInLocation(time.DateOnly, day, loc)
	ensure(t, err)
	return at.Format(time.RFC3339)
}

// assertConfigLock45 锁记录须来自独立双人核准的已发布配置。
func (a *formalMove7) assertConfigLock45(t *testing.T, code string) {
	t.Helper()
	lock := a.db.Client.HcmPerPeriodLock.Query().Where(hcmperperiodlock.BusinessCode(code), hcmperperiodlock.RevokedAtIsNil()).OnlyX(a.ctx)
	p := a.db.Client.HcmPerPolicy.GetX(a.ctx, lock.PolicyID)
	if p.State != "CONFIRMED" || p.MakerBindingID == nil || p.CheckerBindingID == nil || *p.MakerBindingID == *p.CheckerBindingID {
		t.Fatal("锁期未经正式双人配置核准", p.State)
	}
}

// TestPER0045FormalEndLockConfig 锁期经正式配置入口发布并在启用后阻断提前结束执行。
func TestPER0045FormalEndLockConfig(t *testing.T) {
	a, segment := endLockSetup45(t)
	// 锁期先在无在办原单时经真实配置核准，启用日落在在途审批期间。
	sent := a.send7(t, postEnd45, a.end45(segment, a.date7(4)))
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	a.advance7(t, 4)
	a.assertConfigLock45(t, "MOVE")
	a.blockLockedEnd45(t, ready)
}
