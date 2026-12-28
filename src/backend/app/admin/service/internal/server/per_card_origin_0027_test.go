// 正式上传必须回到原换卡修订，只有已核的入职原件可另起原单。
package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPER0027CardOrigin 经办或办理依据变化后重新归单再提交。
func TestPER0027CardOrigin(t *testing.T) {
	for _, who := range []string{"新经办", "原经办重新授权"} {
		t.Run(who, func(t *testing.T) {
			c := newCardCase27(t)
			old := c.uploadCard27(t, 1, draftImage(t))
			x := c.x
			// 刷新办理依据后仍须核对照片来源。
			if who == "新经办" {
				x.reader = x.approvalAgent(t, "card_edit")
			} else {
				revokeCardGrant27(t, x, "maker", cardGrants27{maker: c.makerGrant})
				perDirect(t, x.fixture, x.maker.User.UserID, "card_edit")
			}
			current := x.reader.call(t, cardPath27+"basis", c.read, 200)
			require.NotEqual(t, c.basis["basis"], current["basis"])
			c.basis = current
			c.rebindCardPhoto27(t, old)
		})
	}
}

// rebindCardPhoto27 拒绝错配不建待核或新原单，重传后待核与归单修订一致。
func (c cardCase27) rebindCardPhoto27(t *testing.T, old object) {
	t.Helper()
	x := c.x
	db, ctx := x.db.Client, x.ctx
	reviews := db.HcmPerReview.Query().CountX(ctx)
	cases := db.HcmCase.Query().CountX(ctx)
	code, out := postCard27(x.reader, cardPath27+"submit", c.submitBody27(old))
	require.Equal(t, 409, code)
	require.Contains(t, out["message"], "重新归单")
	require.Equal(t, reviews, db.HcmPerReview.Query().CountX(ctx))
	require.Equal(t, cases, db.HcmCase.Query().CountX(ctx))
	// 正确归单后沿用新修订，不改动旧草稿。
	photo := c.uploadCard27(t, 1, draftImage(t))
	require.NotEqual(t, old["caseId"], photo["caseId"])
	next := x.submit27(t, c.submitBody27(photo), c.person)
	row := db.HcmPerReview.GetX(ctx, cardID27(t, next["reviewId"]))
	require.Equal(t, cardID27(t, photo["revisionId"]), row.RevisionID)
}
