// 禁止登录和撤回连接权限都不会自动关闭已经连入的旧写者。
package migrations

import (
	"github.com/lib/pq"
	"testing"
)

// TestPER0003UnlistedSession 退役清单漏列的活跃会话也要按实际权限阻断。
func TestPER0003UnlistedSession(t *testing.T) {
	l := fenceLabDB(t)
	old, role := perOldWriter(t, l.admin)
	scope := " ON SCHEMA " + pq.QuoteIdentifier(l.schema)
	mustExec(t, l.admin, "GRANT USAGE, CREATE"+scope+" TO "+pq.QuoteIdentifier(role))
	defer mustExec(t, l.admin, "REVOKE USAGE, CREATE"+scope+" FROM "+pq.QuoteIdentifier(role))
	// 已禁止再次登录，原连接仍能实际建表。
	mustExec(t, old, "CREATE TABLE "+pq.QuoteIdentifier(l.schema)+".residual(id int)")
	mustExec(t, old, "DROP TABLE "+pq.QuoteIdentifier(l.schema)+".residual")
	l.requireState(t, role, fenceState{exists: true, sessions: 1})
	var installer string
	checkOK(t, l.admin.QueryRowContext(t.Context(), "SELECT session_user").Scan(&installer))
	f := PERFence{Installer: installer, Version: "0010", Frozen: true, Retired: []string{l.noLoginRole(t)}}
	fenceRejected(t, l.admin, f)
	checkOK(t, old.Close())
	waitPERDrain(t, l.admin, role)
	fenceAccepted(t, l.admin, f)
}
