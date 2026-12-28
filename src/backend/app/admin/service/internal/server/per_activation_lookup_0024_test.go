// 匿名设密不得在验明票据归属前访问命令表，也不能借其他企业的同摘要命令重放。
package server_test

import (
	"crypto/rand"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/usercredential"
)

// TestPER0024ActivationTicketFirst 无会话错误票不查命令，正确票只查本企业本账号。
func TestPER0024ActivationTicketFirst(t *testing.T) {
	x := startFormal0037(t)
	user := pendingScoped24(t, x, "ticketfirst")
	no, token := issue24(t, x.fixture, user, rand.Text())
	primary := x.db.Client.UserCredential.Query().Where(usercredential.UserID(user), usercredential.IsPrimary(true)).OnlyX(x.ctx)
	primary.Update().SetExtraInfo(`{"existing":true}`).ExecX(x.ctx)
	guest := *x.fixture
	guest.token = ""
	key := rand.Text()
	digest := consumeDigest24(no, token, encoded24(t, &guest, "Jx7!mQ2#pL9a"), key)
	seedOtherTenantCommand24(t, x.fixture, key, digest)
	checkTicketLookup24(t, &guest, consumeCall24{no: no, token: token, request: key, want: 200})
	// 主凭据清票后仅能重放，已有扩展属性须保留。
	after := x.db.Client.UserCredential.GetX(x.ctx, primary.ID)
	require.Nil(t, after.ActivateTokenHash)
	require.NotNil(t, after.ExtraInfo)
	require.Contains(t, *after.ExtraInfo, "existing")
}

// checkTicketLookup24 只统计真实 HTTP 办理触发的命令查询，排除夹具准备。
func checkTicketLookup24(t *testing.T, guest *fixture, in consumeCall24) {
	var reads atomic.Int32
	guest.db.Client.HcmCommand.Intercept(countNameQueries28(&reads))
	wrong := refusedTicket24(t, guest, consumeCall24{no: in.no, token: rand.Text(), request: in.request})
	badNo := refusedTicket24(t, guest, consumeCall24{no: "99", token: in.token, request: in.request})
	require.Equal(t, wrong, badNo)
	require.Zero(t, reads.Load())
	// 正确请求消费一次，重放同一结果，改请求号与错误票完全同答。
	replayConsumed24(t, guest, in)
	replayConsumed24(t, guest, in)
	require.Positive(t, reads.Swap(0))
	in.request = rand.Text()
	require.Equal(t, wrong, refusedTicket24(t, guest, in))
	require.Zero(t, reads.Load())
}

// refusedTicket24 每次追踪编号独立生成，只规范该值，其他拒绝字段须完全一致。
func refusedTicket24(t *testing.T, guest *fixture, in consumeCall24) object {
	in.want = 403
	out := consume24(t, guest, in)
	meta := out["metadata"].(object)
	require.NotEmpty(t, meta["traceId"].(string))
	delete(meta, "traceId")
	return out
}
