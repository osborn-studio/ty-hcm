// PRD P94 接手后旧经办的原件链接、下载中凭证与迟到回执全部失效。
package data

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperviewlog"
	"go-wind-admin/app/admin/service/internal/per"
)

// TestPER0021P94Owner 两个办理人使用不同账号、成员和绑定，处理同一张单同一版照片。
func TestPER0021P94Owner(t *testing.T) {
	f := originals21(t)
	f.set.Files = f.set.Files[:1]
	f.grant.Route = ordinary21("OWNER")
	old := f.start(t, 0)
	_, err := f.repo.Continue(f.ctx, old)
	require.NoError(t, err)
	// 由上游核权夹具切换当前经办，保持原单和文件版本不变。
	f.grant.Route.OwnerEpoch++
	f.grant.Route.User, f.grant.Route.Binding, f.grant.Member = 17, 19, 13
	f.repo.Store.Session.UserID, f.repo.Store.Session.MembershipID = 17, 13
	f.denied(t, old.Request)
	f.rejectPrevious94(t, old)
	fresh := f.start(t, 0)
	require.NotEqual(t, old.ReadKey, fresh.ReadKey)
	require.Equal(t, old.Request.Asset, fresh.Request.Asset)
	require.NoError(t, f.repo.Returned(f.ctx, fresh))
	// 接手后新方实际查阅有效，旧链接仍然无权。
	f.denied(t, old.Request)
	f.rejectPrevious94(t, old)
}

// rejectPrevious94 旧请求不得续传或签收，接手人用自己的新身份套旧键也无效。
func (f *fixture21) rejectPrevious94(t *testing.T, old per.ViewTicket) {
	t.Helper()
	_, err := f.repo.Continue(f.ctx, old)
	require.Error(t, err)
	require.Error(t, f.repo.Returned(f.ctx, old))
	old.Request = f.request(0)
	_, err = f.repo.Continue(f.ctx, old)
	require.Error(t, err)
	require.Error(t, f.repo.Returned(f.ctx, old))
	db := f.repo.Store.DB
	// 失败可能补拒绝记录，但不能为旧键新增已交付或已核看凭证。
	logs := db.HcmPerViewLog.Query().Where(hcmperviewlog.ReadKey(old.ReadKey), hcmperviewlog.PhaseIn("RETURNED", "VIEWED"))
	require.Zero(t, logs.CountX(f.ctx))
}
