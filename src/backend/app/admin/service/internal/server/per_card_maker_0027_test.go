// 原核对授权未变时，仍须按当前经办资格重评申请，并在同一事务内释放原占用。
package server_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	cmd "go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	ex "go-wind-admin/app/admin/service/internal/data/ent/hcmperexclusion"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestPER0027PendingMakerLost 仅撤销经办授权，原核对人打开列表就要结束旧单，允许其他经办重提。
func TestPER0027PendingMakerLost(t *testing.T) {
	c, item, _ := pendingAccess27(t)
	x := c.x
	id := cardID27(t, item["reviewId"])
	require.Equal(t, item, x.cardItem27(t, x.checker, c.read, item))
	x.viewCard27(t, item, c.read)
	revokeCardGrant27(t, x, "maker", cardGrants27{maker: c.makerGrant})
	require.Empty(t, x.checker.call(t, cardPath27+"reviews", c.read, 200)["items"])
	x.assertCardRetired27(t, loss27{person: c.person, old: c.old, review: id, lost: "maker"})
	// 再次打开不会重做重评，也不会复用旧申请。
	require.Empty(t, x.checker.call(t, cardPath27+"reviews", c.read, 200)["items"])
	require.Equal(t, 1, x.db.Client.HcmCommand.Query().Where(cmd.ActionCode("PER_CARD_REASSESS"), cmd.Outcome("COMPLETED")).CountX(x.ctx))
	x.reader = x.approvalAgent(t, "card_edit")
	c.assertRetiredAndSubmit27(t, item, "INVALID")
}

// TestPER0027MakerTransfer 原照传送中经办撤权，下一块、再次直取以及先前查看键均不能继续。
func TestPER0027MakerTransfer(t *testing.T) {
	c, item, _ := pendingAccess27(t)
	req := object{"personId": item["personId"], "reviewId": item["reviewId"], "generation": item["generation"]}
	f := c.x.checker
	first := f.call(t, cardPath27+"photo", req, 200)
	checks := c.revokeAfterFirst27(t, "maker")
	code, got := postCard27(f, cardPath27+"photo", req)
	require.GreaterOrEqual(t, *checks, 2)
	require.NotEqual(t, 200, code)
	require.Empty(t, got["content"])
	require.Empty(t, got["viewKey"])
	// 不依赖先刷新列表，旧单也应拒绝补登记。
	f.call(t, cardPath27+"photo", req, 403)
	req["viewKey"] = first["viewKey"]
	f.call(t, cardPath27+"display", req, 403)
}

// TestPER0027PendingReadFailed 池内有效核对人刷新列表，读取原照失败不能显示旧项或判失效。
func TestPER0027PendingReadFailed(t *testing.T) {
	c, item, _ := pendingAccess27(t)
	x := c.x
	fail := true
	x.db.Client.HcmPerAsset.Intercept(ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			if fail {
				return nil, errors.New("测试重评读取失败")
			}
			return next.Query(ctx, q)
		})
	}))
	x.checker.call(t, cardPath27+"reviews", c.read, 503)
	// 故障解除后仍为原任务，不重派。
	fail = false
	require.Equal(t, item, x.cardItem27(t, x.checker, c.read, item))
	require.Zero(t, x.db.Client.HcmCommand.Query().Where(cmd.ActionCode("PER_CARD_REASSESS")).CountX(x.ctx))
}

// TestPER0027BlockedReleaseFault 失效写入后释放失败，权限错误也须回滚，解除故障可继续结单。
func TestPER0027BlockedReleaseFault(t *testing.T) {
	c, item := blockedCard27(t)
	x := c.x
	revokeCardGrant27(t, x, "maker", cardGrants27{maker: c.makerGrant})
	other := x.approvalAgent(t, "card_check")
	fail := releaseFault27(x)
	original := x.db.Client.HcmPerReview.GetX(x.ctx, cardID27(t, item["reviewId"]))
	before := x.db.Client.HcmCommand.Query().Where(cmd.ActionCode("PER_CARD_REASSESS")).CountX(x.ctx)
	// 两种异常都发生在重评命令落库之后，整笔受理必须回滚。
	for _, code := range []int{409, 403} {
		*fail = code
		other.call(t, cardPath27+"reviews", c.read, code)
		c.assertBlocked27(t, item)
		assertBlockedSnapshot27(t, x, original)
		require.Equal(t, before, x.db.Client.HcmCommand.Query().Where(cmd.ActionCode("PER_CARD_REASSESS")).CountX(x.ctx))
		require.Equal(t, c.old.ID, x.cardCurrent27(t, c.person).ID)
	}
	// 恢复正常释放后原单必须确实关闭。
	*fail = 0
	require.Empty(t, other.call(t, cardPath27+"reviews", c.read, 200)["items"])
	row := x.db.Client.HcmPerReview.GetX(x.ctx, cardID27(t, item["reviewId"]))
	require.Equal(t, "INVALID", row.State)
	require.NotNil(t, x.db.Client.HcmPerExclusion.Query().Where(ex.RevisionID(row.RevisionID), ex.Kind("CARD")).OnlyX(x.ctx).ClosedAt)
}

// releaseFault27 只拦截释放占用的写入，读库和其他事务不替换。
func releaseFault27(x *formal0037) *int {
	fail := 0
	x.db.Client.HcmPerExclusion.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			switch fail {
			case 409:
				return 0, nil
			case 403:
				return nil, fmt.Errorf("测试释放错误 %w", roles.ErrForbidden)
			}
			return next.Mutate(ctx, m)
		})
	})
	return &fail
}

// assertBlockedSnapshot27 写入失败不能悄悄递增旧代版本或篡改核看凭据。
func assertBlockedSnapshot27(t *testing.T, x *formal0037, before *ent.HcmPerReview) {
	t.Helper()
	row := x.db.Client.HcmPerReview.GetX(x.ctx, before.ID)
	require.Equal(t, before.Version, row.Version)
	require.Equal(t, before.ProofID, row.ProofID)
	require.Equal(t, before.PhotoState, row.PhotoState)
}
