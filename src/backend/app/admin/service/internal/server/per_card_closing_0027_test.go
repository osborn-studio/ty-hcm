// 换卡终态必须释放当前修订的占用，重复回执不能关闭后续换卡。
package server_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	ex "go-wind-admin/app/admin/service/internal/data/ent/hcmperexclusion"
	pool "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
)

// TestPER0027CardClosed 通过和失效后，同一人在同一公司均可重新申请。
func TestPER0027CardClosed(t *testing.T) {
	for _, state := range []string{"PASSED", "INVALID"} {
		t.Run(state, func(t *testing.T) { checkCardClosed27(t, state) })
	}
}

// checkCardClosed27 旧单完成后重新取依据，历史确认不得释放新单。
func checkCardClosed27(t *testing.T, state string) {
	c, item, _ := pendingAccess27(t)
	x := c.x
	x.viewCard27(t, item, c.read)
	req := cardConfirm27(c.read, item)
	if state == "INVALID" {
		revokeCardGrant27(t, x, "maker", cardGrants27{maker: c.makerGrant})
		x.checker.call(t, cardPath27+"confirm", req, 409)
		perDirect(t, x.fixture, x.maker.User.UserID, "card_edit")
	} else {
		require.Equal(t, "APPLIED", x.checker.call(t, cardPath27+"confirm", req, 200)["state"])
	}
	// 旧单必须已关闭，再次提交独立新单。
	c.assertRetiredAndSubmit27(t, item, state)
	if state == "PASSED" {
		require.Equal(t, "APPLIED", x.checker.call(t, cardPath27+"confirm", req, 200)["state"])
		require.Equal(t, 1, x.db.Client.HcmPerExclusion.Query().Where(ex.Kind("CARD"), ex.ClosedAtIsNil()).CountX(x.ctx))
	}
}

// assertRetiredAndSubmit27 按旧修订核对占用，再确认新修订是唯一在办换卡。
func (c cardCase27) assertRetiredAndSubmit27(t *testing.T, item object, state string) {
	t.Helper()
	x := c.x
	db, ctx := x.db.Client, x.ctx
	row := db.HcmPerReview.GetX(ctx, cardID27(t, item["reviewId"]))
	require.Equal(t, state, row.State)
	require.NotNil(t, db.HcmPerExclusion.Query().Where(ex.RevisionID(row.RevisionID), ex.Kind("CARD")).OnlyX(ctx).ClosedAt)
	// 授权或卡现值变化后必须用新的办理依据。
	c.basis = x.reader.call(t, cardPath27+"basis", c.read, 200)
	photo := c.uploadCard27(t, 1, draftImage(t))
	// 上一张卡可能已经生效，同号不收，新单换一个号码。
	in := c.submitBody27(photo)
	in["number"] = "0000567856785678"
	next := x.submit27(t, in, c.person)
	live := db.HcmPerExclusion.Query().Where(ex.Kind("CARD"), ex.ClosedAtIsNil()).OnlyX(ctx)
	require.Equal(t, db.HcmPerReview.GetX(ctx, cardID27(t, next["reviewId"])).RevisionID, live.RevisionID)
	require.NotEqual(t, row.RevisionID, live.RevisionID)
	// 新号码同样不落明文。
	require.NotContains(t, string(db.HcmRevision.GetX(ctx, live.RevisionID).Payload), "0000567856785678")
}

// TestPER0027CardReleaseRollback 用零行更新模拟释放冲突，核对、来源和整卡都不能部分提交。
func TestPER0027CardReleaseRollback(t *testing.T) {
	c, item, _ := pendingAccess27(t)
	x := c.x
	x.viewCard27(t, item, c.read)
	db, ctx := x.db.Client, x.ctx
	db.HcmPerExclusion.Use(func(_ ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(context.Context, ent.Mutation) (ent.Value, error) { return 0, nil })
	})
	// 故障发生在核对即将结束时，之前写入的现值和证明必须回滚。
	x.checker.call(t, cardPath27+"confirm", cardConfirm27(c.read, item), 409)
	row := db.HcmPerReview.GetX(ctx, cardID27(t, item["reviewId"]))
	require.Equal(t, "PENDING", row.State)
	require.Nil(t, row.ProofID)
	require.Equal(t, c.old.ID, x.cardCurrent27(t, c.person).ID)
	require.True(t, db.HcmPerTaskPool.Query().Where(pool.ReviewID(row.ID), pool.ClosedAtIsNil()).ExistX(ctx))
	require.True(t, db.HcmPerExclusion.Query().Where(ex.RevisionID(row.RevisionID), ex.ClosedAtIsNil()).ExistX(ctx))
}
