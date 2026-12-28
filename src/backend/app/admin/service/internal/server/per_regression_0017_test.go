// PRD P22 校验审批后的执行资格、受阻恢复和独立重审。
package server_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpereffect"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0017P22Disabled 预览后停用执行账号，即使重新启用，原令牌也不能使用旧批准。
func TestPER0017P22Disabled(t *testing.T) {
	for action, setup := range map[string]func(*testing.T) *closing0017{"term_execute": move0017, "exit_execute": exit0017} {
		t.Run(action, func(t *testing.T) {
			a := setup(t)
			ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
			q := a.disabledPreview22(t, action)
			id := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per." + action)).OnlyX(ctx).UserID
			// 两次使用同一待提交凭证，对照原审批和任职事实。
			for _, change := range []string{"DISABLE", "ENABLE"} {
				editorAction(t, a.fixture, float64(id), change)
				out := a.officer.call(t, approvalPath+"change", q, 401)
				require.NotContains(t, out, "execution")
				a.unchanged22(t, "READY")
			}
		})
	}
}

// disabledPreview22 离职必须按已完成停权的专用确认取得凭证，不能借通用派发生效。
func (a *closing0017) disabledPreview22(t *testing.T, permission string) object {
	t.Helper()
	action := "DISPATCH"
	if permission == "exit_execute" {
		// 终审已按实际截止停权，确认权限仍须独立授予。
		a.officer.call(t, approvalPath+"preview", entryAction(a.ready, action), 409)
		a.grantConfirm51(t)
		action = "CONFIRM_EXIT"
	}
	return pendingAction(t, a.officer, entryAction(a.ready, action))
}

// unchanged22 原发起人、审批依据和已有在职工作不动，不能产生本单生效记录。
func (a *closing0017) unchanged22(t *testing.T, state string) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	e := db.HcmExecution.Query().Where(hcmexecution.RevisionID(a.row.ID)).OnlyX(ctx)
	require.Equal(t, state, e.State)
	require.Zero(t, e.AttemptNo)
	require.Equal(t, a.row.OwnerBindingID, e.InitiatorBindingID)
	r := db.HcmRevision.GetX(ctx, a.row.ID)
	require.Equal(t, a.row.Snapshot, r.Snapshot)
	require.Equal(t, a.row.AcceptNo, r.AcceptNo)
	require.Nil(t, db.HcmPerEmployment.Query().OnlyX(ctx).ExitRef)
	require.Zero(t, db.HcmPerEffect.Query().Where(hcmpereffect.RevisionID(a.row.ID)).CountX(ctx))
}

// TestPER0017P22Rebind 发起人换绑事务已写未提交时发出恢复请求，旧批准不能随新绑定继续执行。
func TestPER0017P22Rebind(t *testing.T) {
	for business, setup := range map[string]func(*testing.T) *closing0017{"MOVE": move0017, "EXIT": exit0017} {
		t.Run(business, func(t *testing.T) {
			a := setup(t)
			lock := a.lockBusiness(t, business, a.day)
			b := approvalConfirm(t, a.officer, entryAction(a.ready, "BLOCK"))
			a.blocked(t, b)
			ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
			db.HcmPerPeriodLock.UpdateOne(lock).SetRevokedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
			// 取到真实恢复凭证后再换绑，旧请求和新的派发预览均不得继续。
			q := pendingAction(t, a.officer, entryAction(b, "RESTORE"))
			a.raceRestore22(t, q)
			a.officer.call(t, approvalPath+"preview", entryAction(b, "DISPATCH"), 409)
			a.unchanged22(t, "BLOCKED")
			a.blocked(t, b)
		})
	}
}

// newBinding22 同一人重建一段绑定，仅更换绑定代次，保留事务直至收到恢复请求。
func (a *closing0017) newBinding22(t *testing.T) *ent.Tx {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	old := exportBinding(t, a.approvalEnv)
	require.Equal(t, a.row.OwnerBindingID, old.ID)
	tx, err := db.Tx(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { cleanup.Finish(tx.Rollback) })
	at := time.Now().UTC()
	tx.HcmPersonBinding.UpdateOneID(old.ID).SetEndedAt(at).AddVersion(1).ExecX(ctx)
	tx.HcmPersonBinding.Create().SetUserID(old.UserID).SetPersonKey(old.PersonKey).SetEvidenceRef(old.EvidenceRef).SetBoundAt(at).ExecX(ctx)
	return tx
}

// raceRestore22 请求进入服务时换绑尚未提交，不依赖睡眠或请求执行速度。
func (a *closing0017) raceRestore22(t *testing.T, q object) {
	t.Helper()
	arrived := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(arrived)
		a.officer.http.ServeHTTP(w, r)
	}))
	defer srv.Close()
	tx := a.newBinding22(t)
	result := make(chan int, 1)
	go func() { code, _ := personnelPost(srv, a.officer.token, approvalPath+"change", q); result <- code }()
	// 换绑已写入且锁定旧段，恢复不能借用新的发起人绑定。
	select {
	case <-arrived:
		require.NoError(t, tx.Commit())
	case code := <-result:
		t.Fatalf("恢复未进入服务，状态 %d", code)
	}
	require.Equal(t, 409, <-result)
	require.NotEqual(t, a.row.OwnerBindingID, exportBinding(t, a.approvalEnv).ID)
}

// TestPER0017P22Reapprove 独立终止后同一异动另建新单，必须重新经过待审和批准。
func TestPER0017P22Reapprove(t *testing.T) {
	a := move0017(t)
	lock := a.lock(t)
	blocked := approvalConfirm(t, a.officer, entryAction(a.ready, "BLOCK"))
	approvalConfirm(t, a.officer, endRequest(blocked))
	a.closed(t)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	db.HcmPerPeriodLock.UpdateOne(lock).SetRevokedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	// 解除锁定不解封旧指令，新受理不能沿用之前的决定。
	draft := a.reader.call(t, termPath+"create", a.termSource(t, "STATUS", "REGULAR", 0), 200)
	d := docket0015(t, a.approvalEnv, "term", db.HcmPerPerson.Query().OnlyX(ctx).PersonKey)
	require.NotEqual(t, a.row.CaseID, d.CaseID)
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	require.Equal(t, "PENDING", sent["state"])
	a.statusAt(t, 0, "PROBATION")
	require.NotEqual(t, a.row.AcceptNo, db.HcmRevision.GetX(ctx, d.RevisionID).AcceptNo)
	approved := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	result := approvalConfirm(t, a.officer, entryAction(approved, "DISPATCH"))
	require.Equal(t, "APPLIED", result["execution"])
	a.statusAt(t, 0, "REGULAR")
	a.unchanged22(t, "TERMINATED")
}

// TestPER0017P22Delegate 候选代理有另一账号，确认与发起人为同一人后须立即回避。
func TestPER0017P22Delegate(t *testing.T) {
	for _, form := range []string{"term", "exit"} {
		t.Run(form, func(t *testing.T) {
			a := setupTermCatalog(t, exitClosingItems)
			other := a.approvalAgent(t, form+"_approve")
			a.approveDelegate(t, "a")
			draft := a.draft22(t, form)
			ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
			d := docket0015(t, a.approvalEnv, form, db.HcmPerPerson.Query().OnlyX(ctx).PersonKey)
			sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
			pending := poolPending0015(t, other, sent)
			// 原代理已经看过待办且预览成功，合并后再确认不得写入审批。
			a.mergeAgent22(t, d.RevisionID)
			other.call(t, approvalPath+"change", pending, 403)
			other.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 403)
			require.Equal(t, "PENDING", db.HcmRevision.GetX(ctx, d.RevisionID).ApprovalState)
			require.Zero(t, db.HcmExecution.Query().Where(hcmexecution.RevisionID(d.RevisionID)).CountX(ctx))
		})
	}
}

// draft22 两类单据的委托人均为独立审批人，原提交人为另一账号。
func (a *termEnv) draft22(t *testing.T, form string) object {
	t.Helper()
	a.allowPeriod(t, "", "")
	if form == "term" {
		a.publishTerms(t)
		return a.reader.call(t, termPath+"create", a.termSource(t, "STATUS", "REGULAR", 0), 200)
	}
	perDirect(t, a.fixture, a.userID, "exit")
	perDirect(t, a.fixture, a.account, "exit_approve")
	a.call(t, exitPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	return a.reader.call(t, exitPath+"create", a.exitSource(t, exitList()), 200)
}

// mergeAgent22 在隔离库登记经办和代理是同一自然人，两账号的委托和授权保持不变。
func (a *termEnv) mergeAgent22(t *testing.T, revision int64) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	root := db.HcmPerPerson.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(revision).
		SetPersonKey("m1").SetPersonNo("P2201").SetDisplayName("经办人").SetProofRef("verified").SetState("ACTIVE").SaveX(ctx)
	db.HcmPerPerson.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(revision).
		SetPersonKey("m3").SetPersonNo("P2203").SetDisplayName("经办人旧号").SetProofRef("verified").SetState("MERGED").SetCanonicalID(root.ID).ExecX(ctx)
}
