// 页面发单使用真实授权、命令、加密仓储和独立测试库。
package server_test

import (
	"crypto/rand"
	"github.com/stretchr/testify/require"
	"testing"
)

// TestPERPage0002Issue 单独发起无须自编登记号，重试与冲突都不得新增记录。
func TestPERPage0002Issue(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	db, ctx := x.db.Client, x.ctx
	users, regs, cases := db.User.Query().CountX(ctx), db.HcmPerRegistration.Query().CountX(ctx), db.HcmCase.Query().CountX(ctx)
	// 直接发起并回放原请求。
	q := issueBody34(x, "")
	delete(q, "registration")
	got := x.reader.call(t, issuePath, q, 200)
	require.Regexp(t, "^[1-9][0-9]+$", got["registration"])
	require.Equal(t, got, x.reader.call(t, issuePath, q, 200))
	// 同号异义和重复开户均拒绝。
	q["terms"].(object)["amount"] = "6400"
	x.reader.call(t, issuePath, q, 409)
	q["requestId"] = rand.Text()
	x.reader.call(t, issuePath, q, 409)
	require.Equal(t, users+1, db.User.Query().CountX(ctx))
	require.Equal(t, regs+1, db.HcmPerRegistration.Query().CountX(ctx))
	require.Equal(t, cases+1, db.HcmCase.Query().CountX(ctx))
}

// TestPERPage0002Login 没有办理权不查账号，其他人占用不回传任何用户资料。
func TestPERPage0002Login(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	const path = "enterprise-personnel/drafts/login"
	q := object{"store": "4001", "login": x.person.Login}
	// 无权门店也不能通过发单试探。
	bad := issueBody34(x, "")
	delete(bad, "registration")
	bad["terms"].(object)["store"] = "4999"
	x.reader.call(t, issuePath, bad, 403)
	q["store"] = "4999"
	x.reader.call(t, path, q, 403)
	// 有权的调用只返回枚举。
	q["store"] = "4001"
	require.Equal(t, object{"state": "NONE"}, x.reader.call(t, path, q, 200))
	q["login"] = managerLogin23(t, x)
	require.Equal(t, object{"state": "TAKEN"}, x.reader.call(t, path, q, 200))
}
