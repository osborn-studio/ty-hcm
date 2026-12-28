// 新卡照归单与核验旧照片竞争时，采用的必须是当时有效的完整卡。
package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPER0069Card 使用已展示的旧原件，在另一位 HR 归单新照片时核准。
func TestPER0069Card(t *testing.T) {
	t.Run("PhotoFirst", func(t *testing.T) { card69(t, false) })
	t.Run("ConfirmFirst", func(t *testing.T) { card69(t, true) })
}

// card69 第二版分块已传完，只有归单和第一次核准参与竞争。
func card69(t *testing.T, reverse bool) {
	c := newCardCase27(t)
	first, out := c.firstCard27(t)
	item := c.x.cardItem27(t, c.x.checker, c.read, out)
	check := cardConfirm27(c.read, item)
	raw := draftImage(t)
	attach := cardUploadBase27(c.uploadInput27(2, raw))
	uploadBegin27(t, c.x.reader, attach)
	uploadParts27(t, c.x.reader, attach, raw)
	attach["phase"] = "ATTACH"
	// 核准先到，新照片不能改写已核准版本。
	calls := [2]act69{post69(t, c.x.reader, materialPath27, attach), post69(t, c.x.checker, cardPath27+"confirm", check)}
	got := order69{reverse: reverse, precheck: !reverse}.run(t, c.x.fixture, calls)
	if reverse {
		require.Equal(t, [2]int{409, 200}, got)
		c.x.checker.call(t, cardPath27+"confirm", check, 200)
		c.x.assertCardAdopted27(t, c.old, c.person)
		return
	}
	require.Equal(t, [2]int{200, 409}, got)
	c.assertReplacementVoided27(t, cardID27(t, out["reviewId"]), first, item)
	require.Equal(t, c.old.ID, c.x.cardCurrent27(t, c.person).ID)
}
