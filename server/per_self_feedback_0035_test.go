// 本人入口通过正式 HTTP 办理，数据库仅核对落账结果。
package server_test

import (
	"fmt"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperchange"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperviewlog"
	"testing"
)

// TestPER0035FeedbackHTTP 缺项提示、未配规则和查阅留痕均由真实本人请求触发。
func TestPER0035FeedbackHTTP(t *testing.T) {
	x := startFormal0037(t)
	x.prepareApplicant0037(t, formalApplicant0037{})
	v, f := x.selfOpen0035(t, x.register0037(t))
	body := v.selfBody0037(t, x.person.details0037())
	f.call(t, "my-entry/save", body, 200)
	f.call(t, "my-entry/save", body, 200)
	t.Run("audit", func(t *testing.T) { v.auditSelf0035(t, f, body) })

}

// auditSelf0035 同一命令重试不重复写账，本人读值有独立用途记录。
func (v *intake0035) auditSelf0035(t *testing.T, f *fixture, body object) {
	t.Helper()
	view := v.selfRead0037(t, f)
	logs := v.db.Client.HcmPerViewLog.Query().Where(hcmperviewlog.CaseID(v.d.CaseID), hcmperviewlog.Purpose("ENTRY_SELF"), hcmperviewlog.Phase("GRANTED")).AllX(v.ctx)
	require.GreaterOrEqual(t, len(logs), 5)
	for _, key := range []string{"identity.number", "bank.number"} {
		require.NotContains(t, fmt.Sprint(logs), view["values"].(object)[key])
	}
	cmd := v.db.Client.HcmCommand.Query().Where(hcmcommand.RequestKey(body["requestId"].(string))).OnlyX(v.ctx)
	event := v.db.Client.HcmEvent.Query().Where(hcmevent.CommandID(cmd.ID)).OnlyX(v.ctx)
	require.NotNil(t, event.NewVersion)
	require.Equal(t, v.d.Version, *event.NewVersion)
	require.Equal(t, 1, v.db.Client.HcmPerChange.Query().Where(hcmperchange.CommandID(cmd.ID), hcmperchange.EventID(event.ID)).CountX(v.ctx))
}
