// 清点前兼容原有日常访问，已到截止的人员单独核实工作依据。
package server_test

import (
	"crypto/rand"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/data/ent"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/pkg/entgo/viewer"
)

// unverifyExitInventory 只在隔离库模拟整企清点缺失，仍保留正式保护和已有原件。
func (a *formalExit52) unverifyExitInventory(t *testing.T) {
	t.Helper()
	n := a.db.Client.HcmEvent.Delete().Where(ev.TenantID(a.job.TenantID), ev.EventCode("PER_GRANTS_VERIFIED")).ExecX(a.ctx)
	require.Equal(t, 1, n)
}

// TestPERExitCutInventoryRead 原会话最后日仍能用，次日零点不等停权即拒绝，刷新也不绕过。
func TestPERExitCutInventoryRead(t *testing.T) {
	a := newFormalExit52(t, formalApplicant0037{})
	user, login, tokens := a.readerSession(t)
	a.issue52(t)
	a.unverifyExitInventory(t)
	checkPERProjection(t, user.call(t, perCapabilitiesPath, nil, 200), "roster")
	a.choose0037(t, a.last.AddDate(0, 0, 1).Format(time.DateOnly))
	user.call(t, perCapabilitiesPath, nil, 403)
	// 同样核对换发凭据与重新登录，不能沿用旧工作。
	renew := object{"grant_type": "refresh_token", "refresh_token": tokens["refresh_token"]}
	user.token = user.call(t, "refresh-token", renew, 200)["access_token"].(string)
	user.call(t, perCapabilitiesPath, nil, 403)
	fresh, _ := a.loginHTTP(t, login)
	fresh.call(t, perCapabilitiesPath, nil, 403)
}

// TestPERExitCutInventoryIssue 未完成清点不能新建正式离职，说明补办条件且不写原单。
func TestPERExitCutInventoryIssue(t *testing.T) {
	a := newFormalExit52(t, formalApplicant0037{})
	a.unverifyExitInventory(t)
	q := object{"requestId": rand.Text(), "objectId": "a", "employmentNo": a.job.EmploymentNo,
		"expectedVersion": fmt.Sprint(a.job.Version), "lastDay": a.last.Format(time.DateOnly), "reason": "CONTRACT_END", "explanation": "合成到期说明"}
	before := a.db.Client.HcmPerDocket.Query().CountX(a.ctx)
	got := a.reader.call(t, issuePath50, q, 409)
	require.Contains(t, got["message"], "授权来源清点")
	require.Equal(t, before, a.db.Client.HcmPerDocket.Query().CountX(a.ctx))
}

// TestPERExitCutInventoryTask 调度与直接领取均须拒绝，保持待办和原有账号代次。
func TestPERExitCutInventoryTask(t *testing.T) {
	a := newExitCut52(t)
	a.issue52(t)
	cut, task := a.exitTask(t, a.job.ID)
	a.unverifyExitInventory(t)
	a.choose0037(t, a.last.AddDate(0, 0, 1).Format(time.DateOnly))
	count, err := directory.RunDueExitCuts(a.ctx, a.db.Client, task.NextAt)
	require.ErrorContains(t, err, "授权来源清点")
	require.Zero(t, count)
	require.ErrorContains(t, a.runCut(t, task), "授权来源清点")
	assertPreviewUnchanged(t, a, cut, task)
}

// legacyExitInventory 旧单夹具只安装原迁移的来源约束，补齐合成清点凭据，保留旧政策和原断言。
func legacyExitInventory(t *testing.T, f *fixture) {
	t.Helper()
	db, _ := guardDB14(t, f)
	ctx := viewer.NewSystemViewerContext(t.Context())
	ddl, err := os.ReadFile("../data/migrations/per_action_references.sql")
	ensure(t, err)
	_, rest, ok := strings.Cut(string(ddl), "DO $scope$")
	require.True(t, ok)
	scope, _, ok := strings.Cut(rest, "END $scope$;")
	require.True(t, ok)
	_, err = db.ExecContext(ctx, "DO $scope$"+scope+"END $scope$;")
	ensure(t, err)
	// 正式场景由 guardDocket14 真实安装和验收，不使用旧单合成凭据。
	f.db.Client.HcmEvent.Create().SetTenantID(1).SetTraceID(rand.Text()).SetActorKey("PER_INSTALL").
		SetObjectKey("0011").SetEventCode("PER_GRANTS_VERIFIED").SetOutcome("COMPLETED").SetDetails([]byte("{}")).ExecX(ctx)
}

// TestPERExitCutInventoryOther 同一自然人另一公司的工作有完整依据，清点未完成也应保留该项授权。
func TestPERExitCutInventoryOther(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: formalExitCatalog52})
	first := x.employ0037(t, formalApplicant0037{})
	second := x.employ0037(t, formalApplicant0037{Company: "co2", Existing: first.PersonID})
	a := x.prepareExit52(t, x.db.Client.HcmPerEmployment.GetX(x.ctx, first.ID))
	user, _, _ := a.readerSession(t, second.ID)
	a.issue52(t)
	a.unverifyExitInventory(t)
	a.choose0037(t, a.last.AddDate(0, 0, 1).Format(time.DateOnly))
	checkPERProjection(t, user.call(t, perCapabilitiesPath, nil, 200), "roster")
}

// exitStoreGrant 沿用副店和业务日设置，清点后的离职夹具还须提供该笔申请的独立批准。
func (a *transferEnv) exitStoreGrant(t *testing.T, id any, action, store string) {
	t.Helper()
	q := directRequest(t, a.fixture, id, "GRANT")
	q["objectId"], q["itemId"], q["dateFrom"] = store, "per."+action, a.day.AddDate(0, 0, -15).Format(time.DateOnly)
	grantDocument(t, directApproval(t, a.fixture, q))
	directCommit(t, a.fixture, q)
}

// exitDelegate 旧委托夹具直接创建原件，按同一批准引用附上受托人的独立依据。
func (a *approvalEnv) exitDelegate(t *testing.T) *ent.HcmDelegation {
	t.Helper()
	row := a.approveDelegate(t, "a")
	a.db.Client.HcmPerGrantBasis.Create().SetTenantID(row.TenantID).SetBookID(row.BookID).
		SetBindingID(row.DelegateBindingID).SetGrantRowID(row.ID).SetSourceKey("DELEGATION").
		SetKind("INDEPENDENT").SetState("INDEPENDENT").SetProofRef(row.ApprovedRef).
		SetStartAt(time.Now()).ExecX(viewer.NewSystemViewerContext(t.Context()))
	return row
}

// TestPERExitCutInventoryMerged 归并只改变人员归属，离职仍引用原档案的工作。
func TestPERExitCutInventoryMerged(t *testing.T) {
	t.Run("待核直授", func(t *testing.T) { mergedInventorySession(t, false) })
	t.Run("另一份工作", func(t *testing.T) { mergedInventorySession(t, true) })
}

// mergedExitReader 两份档案都从正式入职产生，离职批准后模拟清点时已有的历史归并。
func mergedExitReader(t *testing.T) (*formalExit52, *formalExit52) {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Extend: formalExitCatalog52})
	old := x.employ0037(t, formalApplicant0037{})
	root := x.employ0037(t, formalApplicant0037{Company: "co2"})
	require.NotEqual(t, old.PersonID, root.PersonID)
	a := x.prepareExit52(t, x.db.Client.HcmPerEmployment.GetX(x.ctx, old.ID))
	a.issue52(t)
	people := x.db.Client.HcmPerPerson
	mergePeople0034(t, x.db.Client, people.GetX(x.ctx, old.PersonID), people.GetX(x.ctx, root.PersonID))
	return a, &formalExit52{formal0037: x, job: root, last: a.last}
}

// mergedInventorySession 保留档已有工作不能自动放行无依据的授权。
func mergedInventorySession(t *testing.T, proven bool) {
	t.Helper()
	a, root := mergedExitReader(t)
	id, login := root.newExitReader(t)
	want := 403
	if proven {
		root.readerGrant(t, id, []int64{root.job.ID})
		want = 200
	}
	a.unverifyExitInventory(t)
	if !proven {
		root.pendingReaderGrant(t, id)
	}
	// 只推进业务时钟，确认授权投影不依赖异步任务。
	user, tokens := a.loginHTTP(t, login)
	checkPERProjection(t, user.call(t, perCapabilitiesPath, nil, 200), "roster")
	a.choose0037(t, a.last.AddDate(0, 0, 1).Format(time.DateOnly))
	assertInventorySession(t, &futureCut{user: user, login: login, a: a}, tokens, want)
}

// assertInventorySession 旧会话、刷新和重新登录均按同一时刻识别本人。
func assertInventorySession(t *testing.T, f *futureCut, tokens object, want int) {
	t.Helper()
	f.user.call(t, perCapabilitiesPath, nil, want)
	renew := object{"grant_type": "refresh_token", "refresh_token": tokens["refresh_token"]}
	f.user.token = f.user.call(t, "refresh-token", renew, 200)["access_token"].(string)
	f.user.call(t, perCapabilitiesPath, nil, want)
	f.freshSession(t).call(t, perCapabilitiesPath, nil, want)
}
