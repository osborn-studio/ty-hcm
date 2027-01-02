// 原账套平台办理在兼容期不因缺少工作清单失效，缺证不得捏造工作。
package server_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpergrantbasis"
	"go-wind-admin/pkg/entgo/viewer"
)

// pendingSource 只核对该类原授权，不接受同号的另一张表。
func pendingSource(t *testing.T, f *fixture, kind string, id int64) *ent.HcmPerGrantBasis {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	b, err := f.db.Client.HcmPerGrantBasis.Query().Where(hcmpergrantbasis.GrantRowID(id), hcmpergrantbasis.SourceKey(kind)).Only(ctx)
	require.NoError(t, err)
	require.Equal(t, "PENDING", b.State)
	require.Nil(t, b.AccessLinkID)
	require.NotEmpty(t, b.ProofRef)
	return b
}

// TestPERGrantAssignment 旧授予、预约换版、撤销与重授各有独立历史。
func TestPERGrantAssignment(t *testing.T) {
	c := newAllocationCase(t)
	m := c.hire(t, "m1")
	c.save(t, 0, choice("view", "a"))
	c.save(t, m.id, choice("view", "a"))
	m.expect(t, c.roleID, "view/a")
	ctx := viewer.NewSystemViewerContext(t.Context())
	row := c.db.Client.HcmAssignment.Query().Where(hcmassignment.RoleID(int64(c.roleID))).OnlyX(ctx)
	first := pendingSource(t, c.fixture, "ASSIGNMENT", row.ID)
	require.Equal(t, *row.BindingID, first.BindingID)
	require.Nil(t, first.EndAt)
	// 预约不提前开权，撤销后原分配、对应依据都不复活。
	c.rescheduleGrant(t, m, first)
}

// rescheduleGrant 以同一账号验证新原件和预约取消。
func (c *allocationCase) rescheduleGrant(t *testing.T, m storeMember, first *ent.HcmPerGrantBasis) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	in := c.input(t, m.id, choice("view", "a"))
	in["from"] = time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	cmd := c.review(t, in)
	r := c.call(t, allocationChange, cmd, 200)
	require.Equal(t, r, c.call(t, allocationChange, cmd, 200))
	db := c.db.Client
	require.NotNil(t, db.HcmPerGrantBasis.GetX(ctx, first.ID).EndAt)
	row := db.HcmAssignment.Query().Where(hcmassignment.RoleID(int64(c.roleID)), hcmassignment.RevokedAtIsNil()).OnlyX(ctx)
	next := pendingSource(t, c.fixture, "ASSIGNMENT", row.ID)
	require.NotEqual(t, first.GrantRowID, next.GrantRowID)
	// 预约撤销早于生效时刻也不能违反数据库期间约束。
	c.save(t, m.id)
	require.NotNil(t, db.HcmPerGrantBasis.GetX(ctx, next.ID).EndAt)
	m.expect(t, c.roleID)
}

// TestPERGrantDirect 缺证的兼容直授只记一次，旧会话仍可使用。
func TestPERGrantDirect(t *testing.T) {
	f := templateFixture(t)
	id, login := bindEditor(t, f)
	q := directRequest(t, f, id, "GRANT")
	r := directCommit(t, f, q)
	ctx := viewer.NewSystemViewerContext(t.Context())
	row := f.db.Client.HcmDirectGrant.Query().OnlyX(ctx)
	b := pendingSource(t, f, "DIRECT_GRANT", row.ID)
	require.Equal(t, row.BindingID, b.BindingID)
	require.Nil(t, b.EndAt)
	directLogin(t, f, login).call(t, accessRoot+"mine", nil, 200)
	// 撤销不变更历史链接或新造工作。
	revoke := directRequest(t, f, id, "REVOKE")
	revoke["recordId"], revoke["recordVersion"] = r["id"], r["version"]
	directCommit(t, f, revoke)
	require.NotNil(t, f.db.Client.HcmPerGrantBasis.GetX(ctx, b.ID).EndAt)
	require.Zero(t, f.db.Client.HcmPerAccessLink.Query().CountX(ctx))
}

// TestPERGrantBatch 预览不得留下来源，确认的两条原件保持各自的命令。
func TestPERGrantBatch(t *testing.T) {
	f := templateFixture(t)
	catalog(t, f, "two")
	first, second := enterpriseMemberRole(t, f), secondEditorRole(t, f)
	in, _ := soleLinkInput(t, f)
	in["allocations"] = []object{editorAllocation(first, "a"), editorAllocation(second, "b")}
	f.call(t, editorPath+"/preview", in, 200)
	ctx := viewer.NewSystemViewerContext(t.Context())
	q := f.db.Client.HcmPerGrantBasis.Query().Where(hcmpergrantbasis.State("PENDING"))
	require.Zero(t, q.Clone().CountX(ctx))
	// 同一请求号的多个角色不能串用其中一个命令。
	f.call(t, editorPath+"/apply", in, 200)
	f.call(t, editorPath+"/apply", in, 200)
	rows := q.AllX(ctx)
	require.Len(t, rows, 2)
	require.NotEqual(t, rows[0].GrantRowID, rows[1].GrantRowID)
	require.NotEqual(t, rows[0].ProofRef, rows[1].ProofRef)
}
