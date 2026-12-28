// 重派前重核原经办；受阻、依据失效与数据库故障不得混作同一结论。
package server_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	ex "go-wind-admin/app/admin/service/internal/data/ent/hcmperexclusion"
	pool "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
)

// blockedCard27 最后一位核对人撤权后，原申请保留排他等待替补。
func blockedCard27(t *testing.T) (cardCase27, object) {
	t.Helper()
	c, item, _ := pendingAccess27(t)
	revokeCardGrant27(t, c.x, "checker", cardGrants27{checker: c.checkGrant})
	require.Empty(t, c.x.checker.call(t, cardPath27+"reviews", c.read, 200)["items"])
	c.assertBlocked27(t, item)
	return c, item
}

// assertBlocked27 受阻单既没有开放来源，也没有让出本人占用。
func (c cardCase27) assertBlocked27(t *testing.T, item object) {
	t.Helper()
	db, ctx := c.x.db.Client, c.x.ctx
	row := db.HcmPerReview.GetX(ctx, cardID27(t, item["reviewId"]))
	require.Equal(t, "BLOCKED", row.State)
	require.Equal(t, int32(2), row.Generation)
	require.False(t, db.HcmPerTaskPool.Query().Where(pool.ReviewID(row.ID), pool.ClosedAtIsNil()).ExistX(ctx))
	require.True(t, db.HcmPerExclusion.Query().Where(ex.RevisionID(row.RevisionID), ex.ClosedAtIsNil()).ExistX(ctx))
}

// TestPER0027BlockedMakerLost 替补只能终结已失效的提交，当前经办可用新依据重提。
func TestPER0027BlockedMakerLost(t *testing.T) {
	c, item := blockedCard27(t)
	x := c.x
	revokeCardGrant27(t, x, "maker", cardGrants27{maker: c.makerGrant})
	other := x.approvalAgent(t, "card_check")
	// 未入池且没有核对权的经办不能靠查询改变受阻单。
	require.Empty(t, x.reader.call(t, cardPath27+"reviews", c.read, 200)["items"])
	c.assertBlocked27(t, item)
	require.Empty(t, other.call(t, cardPath27+"reviews", c.read, 200)["items"])
	require.Equal(t, c.old.ID, x.cardCurrent27(t, c.person).ID)
	perDirect(t, x.fixture, x.maker.User.UserID, "card_edit")
	c.assertRetiredAndSubmit27(t, item, "INVALID")
}

// TestPER0027BlockedReadFailed 读取原件出错不能当成失效或无候选，重试由替补正常接手。
func TestPER0027BlockedReadFailed(t *testing.T) {
	c, item := blockedCard27(t)
	x := c.x
	other := x.approvalAgent(t, "card_check")
	fail := true
	x.db.Client.HcmPerAsset.Intercept(ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			if fail {
				return nil, errors.New("测试原件查询失败")
			}
			return next.Query(ctx, q)
		})
	}))
	// 首次失败不写状态，解除故障后恢复原受阻代。
	other.call(t, cardPath27+"reviews", c.read, 503)
	c.assertBlocked27(t, item)
	fail = false
	next := x.cardItem27(t, other, c.read, item)
	require.Equal(t, float64(2), next["generation"])
}
