// 换卡独立核对的正式入口回归，授权变化均通过平台办理。
package server_test

import (
	"context"
	"crypto/rand"
	"go-wind-admin/app/admin/service/internal/allocation"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	bind "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	pool "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// pendingAccess27 从真实上传到提交，只保留核对授权的撤回凭据。
func pendingAccess27(t *testing.T) (cardCase27, object, object) {
	t.Helper()
	c := newCardCase27(t)
	upload := c.uploadCard27(t, 1, draftImage(t))
	out := c.x.submit27(t, c.submitBody27(upload), c.person)
	item := c.x.cardItem27(t, c.x.checker, c.read, out)
	return c, item, object{"personId": item["personId"], "reviewId": item["reviewId"], "generation": item["generation"], "basis": item["basis"], "requestId": rand.Text(), "reason": "核对退回"}
}

// TestPER0027RevokedQueue 撤权后即使未尝试确认也不再看到单号和摘要。
func TestPER0027RevokedQueue(t *testing.T) {
	c, _, _ := pendingAccess27(t)
	revokeCardGrant27(t, c.x, "checker", cardGrants27{checker: c.checkGrant})
	list := c.x.checker.call(t, cardPath27+"reviews", c.read, 200)
	require.Empty(t, list["items"])
}

// TestPER0027ReturnScope 退回只允许同一人员和本次依据，撤权后原命令也不能再用。
func TestPER0027ReturnScope(t *testing.T) {
	c, _, back := pendingAccess27(t)
	for _, field := range []string{"basis", "personId"} {
		bad := clone27(back)
		bad[field] = "999999"
		c.x.checker.call(t, cardPath27+"return", bad, 409)
	}
	// 错误请求不消耗本代待核，撤权后拒绝真实依据。
	revokeCardGrant27(t, c.x, "checker", cardGrants27{checker: c.checkGrant})
	c.x.checker.call(t, cardPath27+"return", back, 403)
	row := c.x.db.Client.HcmPerReview.GetX(c.x.ctx, cardID27(t, back["reviewId"]))
	require.Equal(t, "PENDING", row.State)
}

// TestPER0027TransferRevoked 首块已放行后通过真实权限命令撤权，下一块不得继续。
func TestPER0027TransferRevoked(t *testing.T) {
	c, item, _ := pendingAccess27(t)
	req := object{"personId": item["personId"], "reviewId": item["reviewId"], "generation": item["generation"]}
	first := c.x.checker.call(t, cardPath27+"photo", req, 200)
	checks := c.revokeAfterFirst27(t, "checker")
	code, got := postCard27(c.x.checker, cardPath27+"photo", req)
	require.GreaterOrEqual(t, *checks, 2)
	require.NotEqual(t, 200, code)
	require.Empty(t, got["content"])
	require.Empty(t, got["viewKey"])
	// 撤权前已返回的完整原件也不得补记已看。
	req["viewKey"] = first["viewKey"]
	c.x.checker.call(t, cardPath27+"display", req, 403)
}

// revokeAfterFirst27 在授准与第一次续传的事务结束后触发一次撤权。
func (c cardCase27) revokeAfterFirst27(t *testing.T, lost string) *int {
	f := c.x.checker.platform
	store := f.Materials(1)
	scopes := store.Uses.Scopes
	checks := 0
	store.Uses.Scopes = func(ctx context.Context, tx *ent.Tx, links []data.SecretLink) (map[data.SecretLink]per.PurgeScope, error) {
		checks++
		// 首次续传是只读事务，在实际释放锁以后撤销授权。
		if checks == 2 {
			c.revokeOnRollback27(t, tx, lost)
		}
		return scopes(ctx, tx, links)
	}
	f.Materials = func(int64) data.SecretRepo { return store }
	return &checks
}

// revokeOnRollback27 先释放本块事务，再走独立 HTTP 撤权命令。
func (c cardCase27) revokeOnRollback27(t *testing.T, tx *ent.Tx, lost string) {
	tx.OnRollback(func(next ent.Rollbacker) ent.Rollbacker {
		return ent.RollbackFunc(func(ctx context.Context, tx *ent.Tx) error {
			if err := next.Rollback(ctx, tx); err != nil {
				return err
			}
			revokeCardGrant27(t, c.x, lost, cardGrants27{checker: c.checkGrant, maker: c.makerGrant})
			return nil
		})
	})
}

// TestPER0027NoEligible 核对来源只剩经办时必须提示，补足授权后可直接重试。
func TestPER0027NoEligible(t *testing.T) {
	c := newCardCase27(t)
	x := c.x
	perDirect(t, x.fixture, x.maker.User.UserID, "card_check")
	revokeCardGrant27(t, x, "checker", cardGrants27{checker: c.checkGrant})
	body := c.submitBody27(c.uploadCard27(t, 1, draftImage(t)))
	before := x.db.Client.HcmPerReview.Query().CountX(x.ctx)
	code, reply := postCard27(x.reader, cardPath27+"submit", body)
	require.Equal(t, 409, code)
	require.Contains(t, reply["message"], "没有合格的核对人")
	require.Equal(t, before, x.db.Client.HcmPerReview.Query().CountX(x.ctx))
	// 原件保留在草稿，授权补齐后同键可办。
	perDirect(t, x.fixture, x.account, "card_check")
	require.Equal(t, "PENDING", x.reader.call(t, cardPath27+"submit", body, 200)["state"])
}

// TestPER0027Redispatch 原核对人失权，在已有替补和稍后补权两种情况下均能换代接办。
func TestPER0027Redispatch(t *testing.T) {
	t.Run("立即派发", func(t *testing.T) { redispatch27(t, false) })
	t.Run("受阻恢复", func(t *testing.T) { redispatch27(t, true) })
}

// redispatch27 旧人完成核看后撤权，替补必须重新核看自己的原照。
func redispatch27(t *testing.T, later bool) {
	c, item, _ := pendingAccess27(t)
	x := c.x
	x.viewCard27(t, item, c.read)
	revokeCardGrant27(t, x, "checker", cardGrants27{checker: c.checkGrant})
	// 分别覆盖撤权时已有替补和挂起后再补权。
	var other *fixture
	if !later {
		other = x.approvalAgent(t, "card_check")
	}
	x.checker.call(t, cardPath27+"confirm", cardConfirm27(c.read, item), 409)
	row := x.db.Client.HcmPerReview.GetX(x.ctx, cardID27(t, item["reviewId"]))
	// 两种情形都不得复用第一代。
	require.Equal(t, int32(2), row.Generation)
	if later {
		require.Equal(t, "BLOCKED", row.State)
		other = x.approvalAgent(t, "card_check")
	} else {
		require.Equal(t, "PENDING", row.State)
	}
	c.adoptReassigned27(t, other, item)
}

// adoptReassigned27 迟到确认和沿用上一代核看均失败，替补看过当前原件后才可采用。
func (c cardCase27) adoptReassigned27(t *testing.T, other *fixture, old object) {
	x := c.x
	next := x.cardItem27(t, other, c.read, old)
	require.Equal(t, float64(2), next["generation"])
	x.checker.call(t, cardPath27+"confirm", cardConfirm27(c.read, old), 409)
	other.call(t, cardPath27+"confirm", cardConfirm27(c.read, next), 409)
	x.checker = other
	x.viewCard27(t, next, c.read)
	require.Equal(t, "APPLIED", other.call(t, cardPath27+"confirm", cardConfirm27(c.read, next), 200)["state"])
	x.assertCardAdopted27(t, c.old, c.person)
}

// TestPER0027AbsentChecker 原人离开后无需其再操作，替补打开待核即可接续。
func TestPER0027AbsentChecker(t *testing.T) {
	c, item, _ := pendingAccess27(t)
	revokeCardGrant27(t, c.x, "checker", cardGrants27{checker: c.checkGrant})
	other := c.x.approvalAgent(t, "card_check")
	c.adoptReassigned27(t, other, item)
}

// delegateChecker27 委托只有平台内部受理入口，双方权限、换卡及原照均走正式 HTTP。
func delegateChecker27(t *testing.T, x *formal0037, principal uint32) {
	t.Helper()
	s, actor := sourceStore(t, x.fixture)
	begin := time.Now().UTC().Add(-time.Minute)
	binding := x.db.Client.HcmPersonBinding.Query().Where(bind.UserID(int64(principal)), bind.EndedAtIsNil()).OnlyX(x.ctx)
	fact := allocation.DelegationFact{Key: rand.Text(), Principal: allocation.GrantParty{User: principal, Binding: binding.ID}, Delegate: grantParty(t, x.fixture, "m3"),
		Business: "PER", Node: "card", Scope: []string{"a"}, From: begin, Until: begin.Add(time.Hour), Source: rand.Text(), Edition: "v1", Approval: rand.Text(),
		Evidence: grantbasis.Evidence{Independent: true, Proof: rand.Text()}}
	_, err := s.ReceiveDelegation(t.Context(), actor, fact)
	require.NoError(t, err)
}

// TestPER0027DelegatedChecker 同人直授和受托均保留，来自经办的委托不计入池。
func TestPER0027DelegatedChecker(t *testing.T) {
	c := newCardCase27(t)
	x := c.x
	other := x.approvalAgent(t, "card_check")
	perDirect(t, x.fixture, x.maker.User.UserID, "card_check")
	delegateChecker27(t, x, x.checkerHR.User.UserID)
	delegateChecker27(t, x, x.maker.User.UserID)
	out := x.submit27(t, c.submitBody27(c.uploadCard27(t, 1, draftImage(t))), c.person)
	// 校验真实委托来源，不能把受托人自己的直授误计成代理。
	rows := x.db.Client.HcmPerTaskPool.Query().Where(pool.ReviewID(cardID27(t, out["reviewId"])), pool.ActorKey("m3"), pool.PrincipalKeyNotNil()).AllX(x.ctx)
	require.Len(t, rows, 1)
	require.Equal(t, "m2", *rows[0].PrincipalKey)
	item := x.cardItem27(t, other, c.read, out)
	x.checker = other
	x.viewCard27(t, item, c.read)
	require.Equal(t, "APPLIED", other.call(t, cardPath27+"confirm", cardConfirm27(c.read, item), 200)["state"])
}

// TestPER0027BlockedReplacement 暂无人核对时经办换照，受阻旧单及占用同样必须失效。
func TestPER0027BlockedReplacement(t *testing.T) {
	c := newCardCase27(t)
	first, out := c.firstCard27(t)
	x := c.x
	item := x.cardItem27(t, x.checker, c.read, out)
	revokeCardGrant27(t, x, "checker", cardGrants27{checker: c.checkGrant})
	x.checker.call(t, cardPath27+"confirm", cardConfirm27(c.read, item), 409)
	id := cardID27(t, out["reviewId"])
	require.Equal(t, "BLOCKED", x.db.Client.HcmPerReview.GetX(x.ctx, id).State)
	// 替换无需等待旧核对人恢复，后续新单沿用更高代次。
	second := c.replaceCard27(t, first)
	c.assertReplacementVoided27(t, id, first, item)
	perDirect(t, x.fixture, x.account, "card_check")
	next := x.submit27(t, c.submitBody27(second), c.person)
	require.Equal(t, float64(3), next["generation"])
	c.viewAndAdoptReplaced27(t, next, second)
}

// TestPER0027QueueBlocksLast 待核读取已发现最后一份授权失效时，无须原人再点确认。
func TestPER0027QueueBlocksLast(t *testing.T) {
	c, item, _ := pendingAccess27(t)
	revokeCardGrant27(t, c.x, "checker", cardGrants27{checker: c.checkGrant})
	require.Empty(t, c.x.checker.call(t, cardPath27+"reviews", c.read, 200)["items"])
	id := cardID27(t, item["reviewId"])
	row := c.x.db.Client.HcmPerReview.GetX(c.x.ctx, id)
	require.Equal(t, "BLOCKED", row.State)
	require.Equal(t, int32(2), row.Generation)
	// 只有新的合格来源可恢复，补权后仍能按当前代次退回。
	other := c.x.approvalAgent(t, "card_check")
	next := c.x.cardItem27(t, other, c.read, item)
	back := object{"reviewId": next["reviewId"], "personId": next["personId"], "generation": next["generation"], "basis": next["basis"], "requestId": rand.Text(), "reason": "退回核实"}
	require.Equal(t, "RETURNED", other.call(t, cardPath27+"return", back, 200)["state"])
}
