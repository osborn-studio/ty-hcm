// 本人办理验收复核回归，业务操作均由正式 HTTP 入口发起。
package server_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
)

// TestPER0035CommandHTTP 按登录代次受理，归单后仍逐项比对原页面和文件元数据。
func TestPER0035CommandHTTP(t *testing.T) {
	x := startFormal0037(t)
	x.prepareApplicant0037(t, formalApplicant0037{})
	v, f := x.selfOpen0035(t, x.register0037(t))
	body := v.selfBody0037(t, x.person.details0037())
	f.call(t, "my-entry/save", body, 200)
	a := v.db.Client.HcmPerEntryAccess.Query().Where(hcmperentryaccess.CaseID(v.d.CaseID), hcmperentryaccess.State("WRITABLE")).OnlyX(v.ctx)
	cmd := v.db.Client.HcmCommand.Query().Where(hcmcommand.RequestKey(body["requestId"].(string))).OnlyX(v.ctx)
	require.Equal(t, fmt.Sprintf("u:%d:m:%d:b:%d:e:%d", a.UserID, a.MemberID, *a.BindingID, a.Epoch), cmd.ActorKey)
	// 只改回放意图中的一个字段，最后再重发原参数。
	base := v.selfPhoto0037(t, f, "ID_BOTH")
	for k, value := range objectChanges0035() {
		q := selfPhase0037(base, "ATTACH")
		q[k] = value
		f.call(t, "my-entry/photo", q, 409)
	}
	f.call(t, "my-entry/photo", selfPhase0037(base, "ATTACH"), 200)
}

// objectChanges0035 每次仅改变一项已受理的意图。
func objectChanges0035() object {
	return object{"version": "99999", "epoch": "99999", "extension": "jpg"}
}
