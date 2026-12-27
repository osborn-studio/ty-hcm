// 使用核准目录变更验证一人查验权必须包括本单证件原件。
package server_test

import (
	"crypto/rand"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0040ArrivalFields 预览后收回查验必看原件，不能继续执行。
func TestPER0040ArrivalFields(t *testing.T) {
	a := execution0017(t)
	authorizeOnboard(t, a.approvalEnv, a.spec)
	a.inspectOther16(t)
	q := entryAction(a.ready, "DISPATCH")
	q["proof"] = a.officer.call(t, approvalPath+"preview", q, 200)["proof"]
	q["requestId"] = rand.Text()
	removeArrivalPhoto40(t)
	a.officer.call(t, approvalPath+"change", q, 403)
	a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "DISPATCH"), 403)
	// 已有亲验及确认保留，不能重签或生成执行尝试。
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	require.Equal(t, 1, db.HcmPerArrivalCheck.Query().CountX(ctx))
	require.Equal(t, "READY", db.HcmExecution.Query().OnlyX(ctx).State)
	require.Zero(t, db.HcmPerEffect.Query().CountX(ctx))
}

// removeArrivalPhoto40 只收回到岗证件照片的原件用途，其他授权不变。
func removeArrivalPhoto40(t *testing.T) {
	t.Helper()
	catalogs := payrollCatalogs(t)
	found := false
	for _, c := range catalogs {
		for i := range c.Items {
			item := c.Items[i]
			if item.Action == "execute" && item.Profile != nil {
				found = true
				setOriginalUse15(item.Profile.Fields, false)
			}
		}
	}
	require.True(t, found)
	publishPayrollCatalog(t, catalogs)
}
