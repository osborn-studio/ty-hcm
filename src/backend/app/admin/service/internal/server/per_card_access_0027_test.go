// 换卡独立核对的正式入口回归，授权变化均通过平台办理。
package server_test

import (
	"crypto/rand"
	"testing"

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
