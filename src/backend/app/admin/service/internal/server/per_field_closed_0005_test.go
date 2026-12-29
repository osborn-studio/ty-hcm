// 取消入职保留草稿修订，用真实资料设置预览和保存检查是否仍被当作在办。
package server_test

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// TestPERPage0005FieldClosed 只改变办理登记的阶段，未送审取消不改审批修订。
func TestPERPage0005FieldClosed(t *testing.T) {
	l := newFieldLab13(t)
	l.appoint13(t)
	l.initMatrix13(t)
	l.waiting13(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	d := l.db.Client.HcmPerDocket.Query().OnlyX(ctx)
	d.Update().SetStage("FILL").ExecX(ctx)
	q := form13(t, l.reader, 4001)
	matrixCells13(q, "storeView")["salary"] = "read"
	require.Equal(t, float64(1), preview13(t, l.reader, q)["inProgress"])
	// 取消是该次办理的终点，资料权限变更不应再要求为旧单配备经办。
	d.Update().SetStage("CANCELLED").AddVersion(1).ExecX(ctx)
	q = form13(t, l.reader, 4001)
	matrixCells13(q, "storeView")["salary"] = "read"
	p := preview13(t, l.reader, q)
	require.Empty(t, p["inProgress"])
	require.Empty(t, p["blocked"])
	save13(t, l.reader, q)
}
