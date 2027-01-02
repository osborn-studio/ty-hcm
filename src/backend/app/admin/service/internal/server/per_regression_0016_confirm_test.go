// PRD 第 475 行和 P94 要求交接后原经办回避，现经办持专项权确认，审批由另一人办理。
package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0016P94Confirm 转正和离职撤回后换人重送，原经办保留执行和审批资格。
func TestPER0016P94Confirm(t *testing.T) {
	for form, permission := range map[string]string{"term": "regularize", "exit": "exit"} {
		t.Run(form, func(t *testing.T) {
			a := setupTermCatalog(t, revisions46)
			// 登记离职必须有待截止的工作主号和继续保留的公司主号。
			if form == "exit" {
				originalUse0033(t, a)
				perDirect(t, a.fixture, a.userID, "confirm_exit")
				require.Equal(t, 2, a.db.Client.HcmPerStaffUse.Query().CountX(viewer.NewSystemViewerContext(t.Context())))
			}
			next := a.approvalAgent(t, permission, form+"_takeover", form+"_approve")
			reasonVault0016(t, next)
			approved := a.independent94(t, next, a.replaced94(t, next, form, permission))
			// 仅给接手者增加执行权，不改变其他资格或批准。
			perDirect(t, a.fixture, a.nextID94(t, next), form+"_execute")
			if form == "exit" {
				a.confirmExit94(t, next, approved)
			} else {
				a.confirmOwner94(t, next, approved, "DISPATCH")
				a.statusAt(t, 0, "REGULAR")
			}
		})
	}
}

// replaced94 原人具备本单执行权，撤销办理权交接后再恢复原办理权，保持两个账号有效。
func (a *termEnv) replaced94(t *testing.T, next *fixture, form, permission string) object {
	t.Helper()
	perDirect(t, a.fixture, a.userID, form+"_execute")
	perDirect(t, a.fixture, a.userID, form+"_approve")
	perDirect(t, a.fixture, a.userID, form+"_withdraw")
	draft := a.draft22(t, form)
	d := a.legacyDocket94(t, form)
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	fresh := a.revise46(t, sent, "WITHDRAW")
	// 原单转交后原人不能借恢复的办理权限继续操作。
	q := a.takeDraft46(t, d, fresh, permission)
	if form == "exit" {
		checkOfficer56(t, next, "exits")
	}
	got := approvalConfirm(t, next, q)
	perDirect(t, a.fixture, a.userID, permission)
	return approvalConfirm(t, next, approvalAction(got, "SUBMIT"))
}

// legacyDocket94 旧离职单已有人员依据，批准时由冻结雇佣号补齐工作主键。
func (a *termEnv) legacyDocket94(t *testing.T, form string) *ent.HcmPerDocket {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	p := db.HcmPerPerson.Query().OnlyX(ctx)
	d := docket0015(t, a.approvalEnv, form, p.PersonKey)
	if form == "exit" {
		legacyExitInventory(t, a.fixture)
		db.HcmPerDocket.UpdateOneID(d.ID).SetPersonID(p.ID).AddVersion(1).ExecX(ctx)
	}
	return d
}

// independent94 现任及原经办都有审批授权，均不能审批自己的原单。
func (a *termEnv) independent94(t *testing.T, next *fixture, sent object) object {
	t.Helper()
	for _, f := range []*fixture{a.reader, next} {
		f.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 403)
	}
	approved := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	require.Equal(t, "APPROVED", approved["state"])
	// 接手者还没有专项执行权。旧经办虽有执行权，仍不是本次办理人。
	next.call(t, approvalPath+"preview", entryAction(approved, "DISPATCH"), 403)
	t.Run("原经办不得确认", func(t *testing.T) {
		a.reader.call(t, approvalPath+"preview", entryAction(approved, "DISPATCH"), 403)
	})
	return approved
}

// confirmExit94 登记离职不允许通用派发，停权后按独立确认权复核历任经办。
func (a *termEnv) confirmExit94(t *testing.T, next *fixture, approved object) {
	t.Helper()
	next.call(t, approvalPath+"preview", entryAction(approved, "DISPATCH"), 409)
	c := &closing0017{termEnv: a, officer: next}
	c.actualCut51(t)
	next.call(t, approvalPath+"preview", entryAction(approved, "CONFIRM_EXIT"), 403)
	c.grantConfirm51(t)
	// 原经办仍有同一专项权限，不得再办理接手后的单据。
	c.deniedFormer16(t, entryAction(approved, "CONFIRM_EXIT"))
	a.confirmOwner94(t, next, approved, "CONFIRM_EXIT")
	a.closedJob94(t)
}

// confirmOwner94 经办人预览成功后，旧经办不能借用确认请求，接手人重复提交也只生效一次。
func (a *termEnv) confirmOwner94(t *testing.T, next *fixture, approved object, action string) {
	t.Helper()
	q := pendingAction(t, next, entryAction(approved, action))
	a.reader.call(t, approvalPath+"change", q, 403)
	for range 2 {
		out := next.call(t, approvalPath+"change", q, 200)
		require.Equal(t, "APPLIED", out["execution"])
		require.Equal(t, approved["revisionId"], out["revisionId"])
	}
	// 同一受理代次执行且只发起一次。
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	docket := db.HcmPerDocket.Query().OnlyX(ctx)
	e := db.HcmExecution.Query().Where(hcmexecution.RevisionID(docket.RevisionID)).OnlyX(ctx)
	require.Equal(t, docket.OwnerBindingID, e.InitiatorBindingID)
	require.EqualValues(t, 1, e.AttemptNo)
	require.Equal(t, "APPLIED", e.State)
}

// closedJob94 只验证本批已有的登记原单，回读实际离职日与交接。
func (a *termEnv) closedJob94(t *testing.T) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	job := db.HcmPerEmployment.Query().OnlyX(ctx)
	require.NotNil(t, job.ExitRef)
	require.NotNil(t, job.ValidUntil)
	require.True(t, job.ValidUntil.Equal(a.day))
	require.Equal(t, len(exitList()), db.HcmPerHandoff.Query().CountX(ctx))
	// 仅该次工作主号截止，公司主号仍归原人。
	(&closing0017{termEnv: a}).exitNumber0030(t, job)
}

// nextID94 使用接手人登录账号查实当前用户编号。
func (a *termEnv) nextID94(t *testing.T, next *fixture) uint32 {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	return a.db.Client.User.Query().Where(user.Username(next.login["username"].(string))).OnlyIDX(ctx)
}

// TestPER0016P94Transfer 跨店调动的接收与终审均由独立人办理，确认还须同时具备两侧专项执行权。
func TestPER0016P94Transfer(t *testing.T) {
	a := routeTeam15(t)
	next := a.approvalAgent(t, "approve")
	reasonVault0016(t, next)
	id := a.nextID94(t, next)
	got := a.transferOwner94(t, next, id)
	submitted := approvalConfirm(t, next, approvalAction(got, "SUBMIT"))
	received := a.receive15(t, submitted)
	approved := a.independent94(t, next, received)
	// 只有派出门店执行权仍不能预览，补接收店后可确认。
	a.transferGrant(t, id, "transfer_execute", "a")
	next.call(t, approvalPath+"preview", entryAction(approved, "DISPATCH"), 403)
	a.transferGrant(t, id, "transfer_execute", "b")
	a.confirmOwner94(t, next, approved, "DISPATCH")
	a.contiguous(t)
}

// transferOwner94 原经办暂失派出店范围时接手，之后恢复其办理权，不改变本次交接。
func (a *transferEnv) transferOwner94(t *testing.T, next *fixture, id uint32) object {
	t.Helper()
	grant := a.transferGrant(t, a.userID, "transfer", "a")
	a.transferGrant(t, a.userID, "transfer", "b")
	a.publishCrossPool15(t)
	for _, store := range []string{"a", "b"} {
		a.transferGrant(t, a.userID, "transfer_execute", store)
		a.transferGrant(t, a.userID, "transfer_approve", store)
		for _, action := range []string{"transfer", "transfer_takeover", "transfer_approve"} {
			a.transferGrant(t, id, action, store)
		}
	}
	// 跨店登记保存真实接收店，不能把调动简化成单店许可。
	draft := a.reader.call(t, transferPath+"create", a.source(t, "co1", a.day), 200)
	q := a.takeTransfer94(t, draft, grant)
	got := approvalConfirm(t, next, q)
	a.transferGrant(t, a.userID, "transfer", "a")
	return got
}

// takeTransfer94 原门店失权后经办代次才允许切换，两侧均由同一位接手人负责。
func (a *transferEnv) takeTransfer94(t *testing.T, draft, grant object) object {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	d := docket0015(t, a.approvalEnv, "transfer", db.HcmPerPerson.Query().OnlyX(ctx).PersonKey)
	db.HcmPerDocket.UpdateOne(d).SetOtherOrgID(4002).AddVersion(1).ExecX(ctx)
	revoke := directRequest(t, a.fixture, a.userID, "REVOKE")
	revoke["recordId"], revoke["recordVersion"] = grant["id"], grant["version"]
	directCommit(t, a.fixture, revoke)
	target := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.transfer_takeover"), hcmdirectgrant.ObjectID("a")).OnlyX(ctx)
	q := approvalAction(draft, "TAKEOVER")
	q["takeoverMemberId"], q["reason"] = target.MembershipID, "派出门店范围已撤销"
	return q
}
