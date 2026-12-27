// 独立管理必须来自真实办理的管理范围，不能把普通成员的工作当成管理授权。
package server_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/adminscope"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpergrantbasis"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/pkg/entgo/viewer"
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

// TestPERGrantFirstBasis 首管首次绑定的独立依据正反两面都要成立。
func TestPERGrantFirstBasis(t *testing.T) {
	t.Run("原批准事件与真实绑定同时具备才登记", checkFirstBasisWritten)
	t.Run("正式切换后无原批准的首管不再放行", checkFirstBasisRejected)
}

// checkFirstBasisWritten 原批准事件存在时，真实绑定登记一项独立来源且不认领工作。
func checkFirstBasisWritten(t *testing.T) {
	f := approvedEnterprise(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := f.db.Client
	// 未绑定前初始化事件只保留原分配，还没有可登记的人员绑定。
	require.Zero(t, db.HcmPerGrantBasis.Query().CountX(ctx))
	require.Zero(t, db.HcmPersonBinding.Query().CountX(ctx))
	// 管理时间线此刻只由原批准事件放行未绑定的首管。
	rows, err := adminscope.Timeline(ctx, db, 1, time.Now().UTC())
	require.NoError(t, err)
	require.NotEmpty(t, rows)
	bound := bindFirstLink(t, f)
	require.NotZero(t, bound)
	b, err := db.HcmPerGrantBasis.Query().Only(ctx)
	require.NoError(t, err)
	require.Equal(t, "INDEPENDENT", b.State)
	require.Equal(t, bound, b.BindingID)
	require.Equal(t, "ASSIGNMENT", b.SourceKey)
	// 独立来源没有工作链接，不能借绑定自动认领在职工作。
	require.Nil(t, b.AccessLinkID)
	require.NotEmpty(t, b.ProofRef)
}

// checkFirstBasisRejected 正式切换后原批准事件失效，未绑定的管理分配不能再放行。
func checkFirstBasisRejected(t *testing.T) {
	f := approvedEnterprise(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := f.db.Client
	// 兼容阶段原批准可用，正式切换后同一账号必须凭原批准事件通过。
	guardDocket14(t, f)
	at := time.Now().UTC()
	rows, err := adminscope.Timeline(ctx, db, 1, at)
	require.NoError(t, err)
	require.NotEmpty(t, rows)
	// 原批准事件失效后，未绑定的管理分配失去唯一依据。
	db.HcmEvent.Update().Where(hcmevent.EventCodeIn("ADMIN_INITIALIZED", "BOOK_OPENED", "ADMIN_RECOVERED")).
		SetOutcome("FAILED").ExecX(ctx)
	rows, err = adminscope.Timeline(ctx, db, 1, at)
	require.NoError(t, err)
	require.Empty(t, rows)
}

// bindFirstLink 走真实首次本人关联：受控目录只登记当前账号本人，确认后返回新绑定主键。
func bindFirstLink(t *testing.T, f *fixture) int64 {
	t.Helper()
	c := &allocationCase{fixture: f}
	// 人员核准目录和范围目录都要先按真实发布写入。
	catalog(t, f, "first")
	c.source = c.storeCatalog(t)
	c.source["managers"].([]object)[0]["personKey"] = "m1"
	c.publish(t)
	row := detail(t, f, f.call(t, "me", nil, 200))
	in := actionInput(row, "BIND")
	in["personKey"] = "m1"
	f.call(t, changePath, firstLinkPreview(t, f, in), 200)
	ctx := viewer.NewSystemViewerContext(t.Context())
	return f.db.Client.HcmPersonBinding.Query().OnlyIDX(ctx)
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
