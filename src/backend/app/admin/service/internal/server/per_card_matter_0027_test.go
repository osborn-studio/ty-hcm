// 从真实换卡原单核验另一公司的入职受理边界。
package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// firstEmployer27 仅甲公司在职，乙公司入职与换卡共用同一自然人。
func firstEmployer27(t *testing.T) cardCase27 {
	x := startFormalWith0037(t, formalOptions0037{Extend: cardCatalog27})
	one := x.employ0037(t, formalApplicant0037{})
	read := object{"personId": fmt.Sprint(one.PersonID)}
	maker := perDirect(t, x.fixture, x.maker.User.UserID, "card_edit")
	checker := perDirect(t, x.fixture, x.account, "card_check")
	basis := x.reader.call(t, cardPath27+"basis", read, 200)
	return cardCase27{x: x, person: one.PersonID, read: read, basis: basis, makerGrant: maker, checkGrant: checker}
}

// checkEntry27 使用乙公司的实际发单修订，单独核验锁内送审判定。
func (c cardCase27) checkEntry27(t *testing.T, d *ent.HcmPerDocket, want error) {
	t.Helper()
	tx, err := c.x.db.Client.Tx(c.x.ctx)
	require.NoError(t, err)
	got := perstore.CheckDocket(c.x.ctx, tx, d, "SUBMIT")
	require.NoError(t, tx.Rollback())
	require.ErrorIs(t, got, want)
}

// TestPER0027CardEntry 换卡只在待核及受阻期间拦住乙公司入职。
func TestPER0027CardEntry(t *testing.T) {
	for _, state := range []string{"PASSED", "RETURNED", "INVALID", "BLOCKED"} {
		t.Run(state, func(t *testing.T) { cardEntry27(t, state) })
	}
}

// cardEntry27 从归单草稿开始，送核前后及关单后重查同一张入职单。
func cardEntry27(t *testing.T, state string) {
	c := firstEmployer27(t)
	x := c.x
	x.prepareApplicant0037(t, formalApplicant0037{Company: "co2", Existing: c.person})
	d := x.register0037(t)
	c.checkEntry27(t, d, nil)
	photo := c.uploadCard27(t, 1, draftImage(t))
	c.checkEntry27(t, d, nil)
	out := x.submit27(t, c.submitBody27(photo), c.person)
	c.checkEntry27(t, d, flow.ErrConflict)
	item := x.cardItem27(t, x.checker, c.read, out)
	// 最后一个核对人失权仍然保留限制。
	if state == "BLOCKED" {
		revokeCardGrant27(t, x, "checker", cardGrants27{checker: c.checkGrant})
		require.Empty(t, x.checker.call(t, cardPath27+"reviews", c.read, 200)["items"])
		c.assertBlocked27(t, item)
		c.checkEntry27(t, d, flow.ErrConflict)
		return
	}
	c.closeEntryCard27(t, item, state)
	c.checkEntry27(t, d, nil)
}

// closeEntryCard27 走核准、退回或经办失权的实际关单路径。
func (c cardCase27) closeEntryCard27(t *testing.T, item object, state string) {
	x := c.x
	if state == "RETURNED" {
		back := object{"requestId": rand.Text(), "personId": c.read["personId"], "generation": item["generation"], "reviewId": item["reviewId"], "basis": item["basis"], "reason": "请补照片"}
		x.checker.call(t, cardPath27+"return", back, 200)
		return
	}
	x.viewCard27(t, item, c.read)
	code := 200
	if state == "INVALID" {
		revokeCardGrant27(t, x, "maker", cardGrants27{maker: c.makerGrant})
		code = 409
	}
	x.checker.call(t, cardPath27+"confirm", cardConfirm27(c.read, item), code)
	require.Equal(t, state, x.db.Client.HcmPerReview.GetX(x.ctx, cardID27(t, item["reviewId"])).State)
}
