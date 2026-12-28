// 未签署前失权须允许经办重新分派，不能留下无人可核的开放池。
package server_test

import (
	"github.com/stretchr/testify/require"
	grant "go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	pool "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	"testing"
)

// pendingNames28 用正式登记创建一条未经签署的同名核对。
func pendingNames28(t *testing.T, x *formal0037) *intake0035 {
	a := formalApplicant0037{Name: "待核人员调整"}
	x.employ0037(t, a)
	x.prepareApplicant0037(t, a)
	v := x.fill0037(t, x.register0037(t))
	v.refresh0037(t)
	openSingleNameTask28(t, x)
	return v
}

// TestPER0028PendingLoss 无合格人暂停，补足资格后同稿由新核对人处理。
func TestPER0028PendingLoss(t *testing.T) {
	x, _ := startNameEnv28(t, nameCatalog28)
	v := pendingNames28(t, x)
	old := pendingNameReview28(t, x, v.d)
	revokeCheckName28(t, x)
	approvalConfirm(t, v.reader, approvalAction(v.draft, "REDISPATCH"))
	rows := activeNameRows28(t, x, v.d.RevisionID)
	require.Len(t, rows, 1)
	require.Equal(t, "BLOCKED", rows[0].State)
	require.False(t, x.db.Client.HcmPerTaskPool.Query().Where(pool.ReviewID(old.ID), pool.ClosedAtIsNil()).ExistX(x.ctx))
	// 经办只重派，不得代新人下结论。
	other := reviewAgent28(t, x, "m4", "checkName")
	approvalConfirm(t, v.reader, approvalAction(v.draft, "REDISPATCH"))
	page := nameTaskPage28(t, other.call(t, "enterprise-personnel/names/tasks", object{}, 200))
	require.Len(t, page.Items, 1)
	decideName28(t, other, nameTask28(t, other, page.Items[0].ReviewId))
}

// TestPER0028PendingPartial 两个合格人中仅一人撤权，另一人的来源和代次必须保留。
func TestPER0028PendingPartial(t *testing.T) {
	x, _ := startNameEnv28(t, nameCatalog28)
	g := x.db.Client.HcmDirectGrant.Query().Where(grant.ItemID("per.checkName")).OnlyX(x.ctx)
	other := reviewAgent28(t, x, "m4", "checkName")
	v := pendingNames28(t, x)
	old := pendingNameReview28(t, x, v.d)
	q := x.db.Client.HcmPerTaskPool.Query().Where(pool.ReviewID(old.ID), pool.ClosedAtIsNil())
	require.Equal(t, 2, q.Clone().CountX(x.ctx))
	// 原核对人已打开详情，撤权后不再保留其来源。
	rev := directRequest(t, x.fixture, g.UserID, "REVOKE")
	rev["recordId"], rev["recordVersion"] = g.ID, g.Version
	directCommit(t, x.fixture, rev)
	approvalConfirm(t, v.reader, approvalAction(v.draft, "REDISPATCH"))
	require.Equal(t, 1, q.Clone().CountX(x.ctx))
	require.Equal(t, old.Generation, q.OnlyX(x.ctx).Generation)
	decideName28(t, other, nameTask28(t, other, old.ID))
}

// TestPER0028ReopenCandidates 退撤后不能把旧修订核对行和新稿拼成同组。
func TestPER0028ReopenCandidates(t *testing.T) {
	x, v := reviewedEntry28(t)
	old := activeNameRows28(t, x, v.d.RevisionID)
	require.Len(t, old, 1)
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	approvalConfirm(t, v.reader, approvalAction(sent, "WITHDRAW"))
	v.refresh0037(t)
	require.Equal(t, "INVALID", x.db.Client.HcmPerReview.GetX(x.ctx, old[0].ID).State)
	task := openSingleNameTask28(t, x)
	require.Equal(t, v.d.RevisionID, task.RevisionId)
	decideName28(t, x.checker, task)
}
