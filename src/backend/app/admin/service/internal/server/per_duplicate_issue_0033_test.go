// 同人同公司重复发单必须按在办冲突提示，不能误报服务不可用。
package server_test

import (
	"crypto/rand"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperexclusion"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
)

// TestPER0033DuplicateIssueHTTP 两笔不同登记即使选不同登录名，也只能保留一份在办。
func TestPER0033DuplicateIssueHTTP(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	first := issueBody34(x, seedRegistration23(t, x))
	other := "entry" + rand.Text()
	second := issueBody34(x, seedRegistration23For(t, x, other, x.person.Name))
	second["login"] = other
	// 相同请求仍按原命令回查。不同登记应指引本店原经办去核对其原单。
	got := x.reader.call(t, issuePath, first, 200)
	require.Equal(t, got, x.reader.call(t, issuePath, first, 200))
	out := x.reader.call(t, issuePath, second, 409)
	require.Equal(t, "PER_CONFLICT", out["reason"])
	require.Contains(t, out["message"], "入职单")
	require.Contains(t, out["message"], got["caseId"])
	x.hiddenIssue33(t, second)
	// 冲突请求不得留下待激活账号、受理记录或第二张在办单。
	db := x.db.Client
	require.False(t, db.User.Query().Where(user.Username(other)).ExistX(x.ctx))
	require.Equal(t, 1, db.HcmCommand.Query().Where(hcmcommand.ActionCode("PER_ENTRY_ISSUE")).CountX(x.ctx))
	require.Equal(t, 1, db.HcmPerEntryAccess.Query().CountX(x.ctx))
	require.Equal(t, 1, db.HcmPerExclusion.Query().Where(hcmperexclusion.Kind("ENTRY"), hcmperexclusion.ClosedAtIsNil()).CountX(x.ctx))
}

// hiddenIssue33 用异店原单模拟范围外的在办，只给通用转办提示。
func (x *formal0037) hiddenIssue33(t *testing.T, second object) {
	t.Helper()
	(&transferEnv{termEnv: &termEnv{approvalEnv: x.approvalEnv}}).receivingOrg(t)
	doc := x.db.Client.HcmPerDocket.Query().Where(d.Kind("ENTRY")).OnlyX(x.ctx)
	x.db.Client.HcmPerDocket.UpdateOne(doc).SetOrgID(4002).ExecX(x.ctx)
	second["requestId"] = rand.Text()
	out := x.reader.call(t, issuePath, second, 409)
	require.Equal(t, "PER_CONFLICT", out["reason"])
	require.Equal(t, "请联系有权限的 HR 办理", out["message"])
}
