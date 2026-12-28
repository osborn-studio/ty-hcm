// 真实发单后由当前经办预览、确认取消，原单永远不再开放办理。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperexclusion"
	sec "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
)

// TestPER0043CancelHTTP 每一步都通过真实填写、退补或审批取得，不直接写状态。
func TestPER0043CancelHTTP(t *testing.T) {
	for _, stage := range []string{"FILL", "VERIFY", "SUPPLEMENT", "RETURNED"} {
		t.Run(stage, func(t *testing.T) {
			f := openFilling71(t)
			f.prepareCancel43(t, stage)
			q := f.cancelInput43(t)
			// 本人账号和独立审批人均不能冒充经办。
			f.x.checker.call(t, approvalPath+"preview", q, 403)
			f.self.call(t, approvalPath+"preview", q, 401)
			f.x.approvalAgent(t, "entry", "verify").call(t, approvalPath+"preview", q, 403)
			f.checkCancel43(t, q)
		})
	}
}

// cancelInput43 使用审批页同样的修订和版本，填写代次由服务端绑定预览。
func (f filling71) cancelInput43(t *testing.T) object {
	t.Helper()
	f.v.refresh0037(t)
	r := f.x.db.Client.HcmRevision.GetX(f.x.ctx, f.v.d.RevisionID)
	return object{"caseId": fmt.Sprint(r.CaseID), "revisionNo": fmt.Sprint(r.RevisionNo), "expectedVersion": fmt.Sprint(r.Version), "action": "CANCEL", "reason": "合成取消说明"}
}

// prepareCancel43 退补和审批退回分别经过核验和审批人决定。
func (f filling71) prepareCancel43(t *testing.T, stage string) {
	t.Helper()
	v := f.v
	if stage != "FILL" {
		v.selfDeclare0037(t, f.self, v.selfRead0037(t, f.self))
		v.readDraft0037(t)
	}
	// 退补只点名手机号，原有资料仍留给本单。
	if stage == "SUPPLEMENT" {
		req := itemRequest36(itemTarget36(t, v.originals21), "phone", 1)
		delete(req, "pass")
		delete(req, "verified")
		req["explanation"] = "请补交合成电话"
		v.reader.call(t, verifyPath+"item/verify", req, 200)
	} else if stage == "RETURNED" {
		f.returnEntry43(t)
	}
	v.refresh0037(t)
	require.Equal(t, stage, v.d.Stage)
}

// returnEntry43 在审不能取消，退回后只能取消新修订。
func (f filling71) returnEntry43(t *testing.T) {
	t.Helper()
	v := f.v
	v.verifyAllEntries37(t)
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	q := approvalAction(sent, "CANCEL")
	q["reason"] = "审批中不能取消"
	v.reader.call(t, approvalPath+"preview", q, 409)
	v.view(t, v.checker, sent)
	back := approvalAction(sent, "RETURN")
	back["reason"] = "请重新核验"
	approvalConfirm(t, v.checker, back)
}

// checkCancel43 旧请求只读原回执，新请求不得二次关闭或刷新期限。
func (f filling71) checkCancel43(t *testing.T, q object) {
	t.Helper()
	v := f.v
	q["reason"] = "  "
	v.reader.call(t, approvalPath+"preview", q, 400)
	q["reason"] = "合成取消说明"
	stage := v.d.Stage
	out := approvalConfirm(t, v.reader, q)
	require.Equal(t, "CANCELLED", out["state"])
	require.Equal(t, out, v.reader.call(t, approvalPath+"change", q, 200))
	q["requestId"] = rand.Text()
	v.reader.call(t, approvalPath+"change", q, 409)
	f.closedEntry43(t, stage)
	// 仅保留员工进度，不泄露原因与旧内容。
	page := v.selfRead0037(t, f.self)
	require.Equal(t, "CANCELLED", page["stage"])
	require.Contains(t, page["message"], "已取消")
	require.Empty(t, page["values"])
	require.Empty(t, page["actions"])
}

// closedEntry43 原单版本只推进一次，解占并启动计期，重开保留旧单终态。
func (f filling71) closedEntry43(t *testing.T, stage string) {
	t.Helper()
	db, ctx, row := f.x.db.Client, f.x.ctx, f.v.d
	old := db.HcmPerDocket.GetX(ctx, row.ID)
	require.Equal(t, row.Version+1, old.Version)
	require.Equal(t, "CANCELLED", old.Stage)
	require.False(t, db.HcmPerExclusion.Query().Where(e.CaseID(row.CaseID), e.ClosedAtIsNil()).ExistX(ctx))
	access := db.HcmPerEntryAccess.Query().Where(a.CaseID(row.CaseID), a.State("CANCELLED")).OnlyX(ctx)
	require.NotNil(t, access.ExpiresAt)
	// 完整原件取消后重开，重新核验。
	if stage == "VERIFY" {
		f.x.checkCancelledUse43(t, old)
		got := f.v.reader.call(t, reissuePath43, reissueRequest43(old), 200)
		next := db.HcmPerDocket.Query().Where(d.Kind("ENTRY"), d.CaseIDNEQ(row.CaseID)).OnlyX(ctx)
		require.Equal(t, fmt.Sprint(next.CaseID), got["newCaseId"])
		require.Equal(t, "VERIFY", next.Stage)
		require.Equal(t, "CANCELLED", db.HcmPerDocket.GetX(ctx, row.ID).Stage)
	}
}

// TestPER0043CancelRaceHTTP 两份有效预览或声明同时提交，必须只有一份生效。
func TestPER0043CancelRaceHTTP(t *testing.T) {
	for _, stage := range []string{"FILL", "VERIFY"} {
		t.Run(stage, func(t *testing.T) {
			f := openFilling71(t)
			f.prepareCancel43(t, stage)
			v := f.v
			actor, path, body := f.self, "my-entry/declare", v.selfChangeBody0035(t, nil, rand.Text())
			body["truth"] = true
			// 已核验齐全才有有效的送审预览。
			if stage == "VERIFY" {
				v.verifyAllEntries37(t)
				actor, path, body = v.reader, approvalPath+"change", approvalAction(v.draft, "SUBMIT")
				body["proof"] = actor.call(t, approvalPath+"preview", body, 200)["proof"]
				body["requestId"] = rand.Text()
			}
			f.raceCancel43(t, fillingPost71{actor, path, marshalCancel43(t, body)})
		})
	}
}

// marshalCancel43 在线程启动前完成请求序列化。
func marshalCancel43(t *testing.T, q object) []byte {
	t.Helper()
	b, err := json.Marshal(q)
	ensure(t, err)
	return b
}

// raceCancel43 经同一服务用独立 HTTP 请求提交。
func (f filling71) raceCancel43(t *testing.T, other fillingPost71) {
	t.Helper()
	q := f.cancelInput43(t)
	q["proof"] = f.v.reader.call(t, approvalPath+"preview", q, 200)["proof"]
	q["requestId"] = rand.Text()
	cancel := fillingPost71{f.v.reader, approvalPath + "change", marshalCancel43(t, q)}
	result := make(chan int, 2)
	go func() { result <- cancel.post() }()
	go func() { result <- other.post() }()
	require.ElementsMatch(t, []int{200, 409}, []int{<-result, <-result})
}

// TestPER0043CancelTakeoverHTTP 先由原经办取得预览，接手后恢复其权限也不能确认。
func TestPER0043CancelTakeoverHTTP(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: handoverCatalog16})
	next := x.approvalAgent(t, "entry", "verify")
	perDirect(t, x.fixture, x.account, "takeover")
	reasonVault0016(t, x.checker)
	doc := x.register0037(t)
	rev := x.db.Client.HcmRevision.GetX(x.ctx, doc.RevisionID)
	q := object{"action": "CANCEL", "caseId": fmt.Sprint(doc.CaseID), "revisionNo": fmt.Sprint(rev.RevisionNo), "expectedVersion": fmt.Sprint(rev.Version), "reason": "合成取消记录"}
	q["proof"] = x.reader.call(t, approvalPath+"preview", q, 200)["proof"]
	q["requestId"] = rand.Text()
	// 旧经办失权、交接、恢复权限，指派只改变当前办理人。
	a := &takeoverSample{x.approvalEnv, x.checker, doc, rev, q}
	a.cancelAsNext43(t, x, next)
}

// cancelAsNext43 新经办通过本店入职权限在未激活前取消，实际处置记录沿用原取消动作。
func (a *takeoverSample) cancelAsNext43(t *testing.T, x *formal0037, next *fixture) {
	t.Helper()
	q := a.in
	move := object{"caseId": q["caseId"], "revisionNo": q["revisionNo"], "expectedVersion": q["expectedVersion"], "action": "TAKEOVER",
		"takeoverMemberId": configActor11(t, next).User.MembershipID, "reason": "门店范围变更"}
	a.revokeEntry0016(t)
	approvalConfirm(t, x.checker, move)
	perDirect(t, x.fixture, float64(x.maker.User.UserID), "entry")
	x.reader.call(t, approvalPath+"change", q, 403)
	// 旧预览不得转交给新经办。
	next.call(t, approvalPath+"change", q, 409)
	delete(q, "proof")
	delete(q, "requestId")
	q["expectedVersion"] = fmt.Sprint(x.db.Client.HcmRevision.GetX(x.ctx, a.docket.RevisionID).Version)
	got := approvalConfirm(t, next, q)
	require.Equal(t, got, next.call(t, approvalPath+"change", q, 200))
	a.cancelLog43(t, x, got)
}

// cancelLog43 同一命令只写一次处置事件和密封原因，专号只计一次期限。
func (aCase *takeoverSample) cancelLog43(t *testing.T, x *formal0037, got object) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	doc := db.HcmPerDocket.GetX(ctx, aCase.docket.ID)
	cmd := db.HcmCommand.Query().Where(c.RequestKey(aCase.in["requestId"].(string))).OnlyX(ctx)
	require.Equal(t, "PER_CANCEL", cmd.ActionCode)
	event := db.HcmEvent.Query().Where(ev.CommandID(cmd.ID)).OnlyX(ctx)
	require.Equal(t, cmd.ActorKey, event.ActorKey)
	require.False(t, cmd.CreatedAt.IsZero())
	require.NotContains(t, string(event.Details), aCase.in["reason"])
	// 密文和命令关联，重开使用的结束版与回执相同。
	require.True(t, db.HcmPerSecret.Query().Where(sec.CommandID(cmd.ID), sec.Item("DECISION_REASON")).ExistX(ctx))
	require.Equal(t, fmt.Sprint(doc.Version), got["version"])
	access := db.HcmPerEntryAccess.Query().Where(a.CaseID(doc.CaseID), a.State("CANCELLED")).OnlyX(ctx)
	require.True(t, doc.UpdatedAt.Add(30*24*time.Hour).Equal(*access.ExpiresAt))
}

// TestPER0043CancelArrivalHTTP 待到岗不再接受无执行版本的直接取消。
func TestPER0043CancelArrivalHTTP(t *testing.T) {
	x, a := approved0043(t)
	q := approvalAction(a.ready, "CANCEL")
	q["reason"] = "待到岗不能直接取消"
	x.reader.call(t, approvalPath+"preview", q, 409)
	require.Equal(t, "ARRIVAL", x.db.Client.HcmPerDocket.GetX(x.ctx, a.docket.ID).Stage)
}
