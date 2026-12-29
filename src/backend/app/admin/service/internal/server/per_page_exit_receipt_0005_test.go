// 离职申请、保存及删除的回查只读本人受理命令。
package server_test

import (
	"crypto/rand"
	"github.com/stretchr/testify/require"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// TestPERPage0005ExitReceipt 离职建稿后按工作和请求号回读，不增加命令或原单。
func TestPERPage0005ExitReceipt(t *testing.T) {
	a := pageExitEnv(t)
	in := a.issueInput50(t)
	draft := a.reader.call(t, issuePath50, in, 200)
	q := object{"resultAction": "CREATE", "requestId": in["requestId"], "employmentNo": in["employmentNo"]}
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := a.db.Client
	commands, cases := db.HcmCommand.Query().CountX(ctx), db.HcmCase.Query().CountX(ctx)
	// 不向其他办理人提供回执或申请正文。
	a.checker.call(t, comparePath, q, 403)
	out := a.reader.call(t, comparePath, q, 200)
	require.Equal(t, draft["caseId"], out["result"].(object)["caseId"])
	require.NotContains(t, out, "draft")
	require.Equal(t, out, a.reader.call(t, comparePath, q, 200))
	q["requestId"] = rand.Text()
	a.reader.call(t, comparePath, q, 403)
	require.Equal(t, commands, db.HcmCommand.Query().CountX(ctx))
	require.Equal(t, cases, db.HcmCase.Query().CountX(ctx))
}

// TestPERPage0005ExitRevision 保存按内层请求号查询，删除按外层请求号查询。
func TestPERPage0005ExitRevision(t *testing.T) {
	a := pageExitEnv(t)
	row := a.reader.call(t, issuePath50, a.issueInput50(t), 200)
	edit := a.issueInput50(t)
	edit["reason"] = "PERSONAL"
	save := revisionBody(row)
	save["exit"] = edit
	saved := a.reader.call(t, pageRevisionPath+"save", save, 200)
	a.checkExitRevision(t, saved, "SAVE", edit["requestId"])
	// 删除之后只允许回查，不提供已删除的草稿。
	remove := revisionBody(saved)
	remove["confirm"], remove["requestId"] = true, rand.Text()
	closed := a.reader.call(t, pageRevisionPath+"void", remove, 200)
	a.checkExitRevision(t, closed, "VOID", remove["requestId"])
}

// checkExitRevision 每次查证都必须同时核对经办人、动作、版本和状态。
func (a *closing0017) checkExitRevision(t *testing.T, row object, action string, id any) {
	q := revisionBody(row)
	delete(q, "expectedVersion")
	q["resultAction"], q["requestId"] = action, id
	a.checker.call(t, comparePath, q, 403)
	out := a.reader.call(t, comparePath, q, 200)
	require.Equal(t, row["version"], out["result"].(object)["version"])
	require.Equal(t, row["state"], out["result"].(object)["state"])
	require.NotContains(t, out, "draft")
}
