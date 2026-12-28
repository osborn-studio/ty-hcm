// 整卡只随本代核看交付，旧版回执不能证明看过改动后的录入。
package server_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPER0027CardCompare 看图时取得完整录入，列表、提示、越权响应与核看证据不含卡号。
func TestPER0027CardCompare(t *testing.T) {
	c, item, _ := pendingAccess27(t)
	x := c.x
	req := object{"personId": item["personId"], "reviewId": item["reviewId"], "generation": item["generation"]}
	require.NotContains(t, fmt.Sprint(item), "0000123412341234")
	denied := x.reader.call(t, cardPath27+"photo", req, 403)
	require.NotContains(t, fmt.Sprint(denied), "0000123412341234")
	shot := x.checker.call(t, cardPath27+"photo", req, 200)
	require.NotEmpty(t, shot["content"])
	require.Equal(t, "工商银行", shot["bank"])
	require.Equal(t, "0000123412341234", shot["number"])
	// 下载和确认展示之间不允许改版。
	req["viewKey"] = shot["viewKey"]
	c.bumpEntry27(t, item)
	x.checker.call(t, cardPath27+"display", req, 403)
	c.assertVersion27(t, item)
}

// bumpEntry27 不改照片和任务代次，只有录入所在的原修订升版。
func (c cardCase27) bumpEntry27(t *testing.T, item object) {
	db, ctx := c.x.db.Client, c.x.ctx
	row := db.HcmPerReview.GetX(ctx, cardID27(t, item["reviewId"]))
	db.HcmRevision.UpdateOneID(row.RevisionID).AddVersion(1).ExecX(ctx)
}

// assertVersion27 展示后再次换版，只有重新核看后才能通过。
func (c cardCase27) assertVersion27(t *testing.T, item object) {
	x := c.x
	x.viewCard27(t, item, c.read)
	c.bumpEntry27(t, item)
	x.checker.call(t, cardPath27+"confirm", cardConfirm27(c.read, item), 409)
	require.Equal(t, c.old.ID, x.cardCurrent27(t, c.person).ID)
	x.viewCard27(t, item, c.read)
	x.checker.call(t, cardPath27+"confirm", cardConfirm27(c.read, item), 200)
	// 证据关联录入版，但不能留存原文。
	db, ctx := x.db.Client, x.ctx
	row := db.HcmPerReview.GetX(ctx, cardID27(t, item["reviewId"]))
	proof := db.HcmPerEvidence.GetX(ctx, *row.ProofID)
	require.Contains(t, string(proof.Basis), "entryVersion")
	require.NotContains(t, string(proof.Basis), "0000123412341234")
}
