// 独立管理必须来自真实办理的管理范围，不能把普通成员的工作当成管理授权。
package server_test

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpergrantbasis"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// TestPERGrantFirst 首管绑定前无凭空产生的绑定，绑定后沿用原批准的管理分配。
func TestPERGrantFirst(t *testing.T) {
	c, in := firstLinkCase(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := c.db.Client
	require.Zero(t, db.HcmPerGrantBasis.Query().CountX(ctx))
	a := db.HcmAssignment.Query().OnlyX(ctx)
	c.call(t, changePath, firstLinkPreview(t, c.fixture, in), 200)
	b, err := db.HcmPerGrantBasis.Query().Only(ctx)
	require.NoError(t, err)
	require.Equal(t, "INDEPENDENT", b.State)
	require.Equal(t, a.ID, b.GrantRowID)
	require.Equal(t, db.HcmPersonBinding.Query().OnlyIDX(ctx), b.BindingID)
}

// TestPERGrantAdmin 新增管理员保留独立证明，未绑定的首管先留原批准记录。
func TestPERGrantAdmin(t *testing.T) {
	f := templateFixture(t)
	id, login := bindEditor(t, f)
	ctx := viewer.NewSystemViewerContext(t.Context())
	in := editExisting(t, f, id)
	in["administrator"] = object{"action": "ADD", "until": managerState(t, f, 0)["gapAt"]}
	f.call(t, editorPath+"/preview", in, 200)
	f.call(t, editorPath+"/apply", in, 200)
	a := f.db.Client.HcmAssignment.Query().Where(hcmassignment.BindingIDNotNil()).OnlyX(ctx)
	b, err := f.db.Client.HcmPerGrantBasis.Query().Where(hcmpergrantbasis.GrantRowID(a.ID), hcmpergrantbasis.SourceKey("ASSIGNMENT")).Only(ctx)
	require.NoError(t, err)
	require.Equal(t, "INDEPENDENT", b.State)
	require.Equal(t, *a.BindingID, b.BindingID)
	// 真实交接后管理可以延续，期间不会为管理员建工作。
	require.Nil(t, b.AccessLinkID)
	require.NotEmpty(t, b.ProofRef)
	checkEditorHandover(t, f, id, login)
}
