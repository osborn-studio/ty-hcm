// 用同一套真实原件对比旧 SQL 和批量来源，比较所有公开字段及行次序。
package server_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmdelegation"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPERPage0004Source 无角色直授在授权期、到期瞬间、跨账套及撤销后均须一致。
func TestPERPage0004Source(t *testing.T) {
	f := approvedProfile(t)
	id, _ := bindEditor(t, f)
	q := directRequest(t, f, id, "GRANT")
	grantDocument(t, directApproval(t, f, q))
	reply := directCommit(t, f, q)
	row := f.db.Client.HcmDirectGrant.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	require.Equal(t, 1, compareDirect(t, f, row.BookID, time.Now()))
	require.Zero(t, compareDirect(t, f, row.BookID, row.ValidUntil))
	require.Zero(t, compareDirect(t, f, row.BookID+1, time.Now()))
	// 真实撤销后同一读者不能沿用原有结论。
	revoke := directRequest(t, f, id, "REVOKE")
	revoke["recordId"], revoke["recordVersion"] = reply["id"], reply["version"]
	directCommit(t, f, revoke)
	require.Zero(t, compareDirect(t, f, row.BookID, time.Now()))
}

// compareDirect 本人及团队取同一来源，外层仍按企业、账套和有效期过滤。
func compareDirect(t *testing.T, f *fixture, book int64, at time.Time) int {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	q := f.db.Client.HcmDirectGrant.Query().Where(d.TenantID(1), d.BookID(book), d.ValidFromLTE(at), d.ValidUntilGT(at),
		d.Or(d.RevokedAtIsNil(), d.RevokedAtGT(at))).Order(ent.Asc(d.FieldID))
	old := q.Clone().Where(grantbasis.Allowed(grantbasis.Direct, at)).AllX(ctx)
	rows, err := grantbasis.DirectRows(ctx, q, at)
	require.NoError(t, err)
	sameSources(t, old, rows)
	return len(old)
}

// compareDelegates 版本替换和委托提前停用后只取当前有效原件。
func compareDelegates(t *testing.T, f *fixture, at time.Time) int {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	q := f.db.Client.HcmDelegation.Query().Where(g.TenantID(1), g.ValidFromLTE(at), g.ValidUntilGT(at),
		g.Or(g.RevokedAtIsNil(), g.RevokedAtGT(at))).Order(ent.Asc(g.FieldID))
	old := q.Clone().Where(grantbasis.Allowed(grantbasis.Delegation, at)).AllX(ctx)
	rows, err := grantbasis.Delegates(ctx, q, at)
	require.NoError(t, err)
	sameSources(t, old, rows)
	return len(old)
}

// sameSources 实体内部持有驱动与额外核验列，只比对完整业务字段。
func sameSources(t *testing.T, old, rows any) {
	t.Helper()
	before, err := json.Marshal(old)
	require.NoError(t, err)
	after, err := json.Marshal(rows)
	require.NoError(t, err)
	require.True(t, string(before) == string(after), "新旧授权结果不一致")
}
