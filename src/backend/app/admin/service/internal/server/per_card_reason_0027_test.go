// 核对意见只密封保存在本代核对行和证据，回看必须再验整份银行卡权限。
package server_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestPER0027CardReturnReason 空白和超长原因均保持待核，合法退回不改现卡。
func TestPER0027CardReturnReason(t *testing.T) {
	c, item, back := pendingAccess27(t)
	x := c.x
	for _, reason := range []string{"", "　 ", strings.Repeat("字", 501)} {
		back["reason"] = reason
		x.checker.call(t, cardPath27+"return", back, 400)
	}
	reason := strings.Repeat("核", 500)
	back["reason"] = "  " + reason + "　"
	out := x.checker.call(t, cardPath27+"return", back, 200)
	require.NotContains(t, fmt.Sprint(out), reason)
	require.Equal(t, out, x.checker.call(t, cardPath27+"return", back, 200))
	require.Equal(t, c.old.ID, x.cardCurrent27(t, c.person).ID)
	c.checkOpinion27(t, item, reason, "RETURNED")
}

// TestPER0027CardExceptionReason 无姓名卡先核实，再将说明与核准证据同事务留存。
func TestPER0027CardExceptionReason(t *testing.T) {
	c, item, _ := pendingAccess27(t)
	x := c.x
	x.viewCard27(t, item, c.read)
	req := cardConfirm27(c.read, item)
	req["recognition"] = "UNNAMED"
	for _, reason := range []string{"  ", strings.Repeat("字", 501)} {
		req["explanation"] = reason
		x.checker.call(t, cardPath27+"confirm", req, 409)
	}
	const reason = "当面与本人核实卡号和开户行"
	req["explanation"] = "　" + reason + "  "
	out := x.checker.call(t, cardPath27+"confirm", req, 200)
	require.NotContains(t, fmt.Sprint(out), reason)
	c.checkOpinion27(t, item, reason, "PASSED")
}

// checkOpinion27 拒绝错代和撤权，列表与证据只给定位，不带正文。
func (c cardCase27) checkOpinion27(t *testing.T, item object, reason, state string) {
	t.Helper()
	x := c.x
	row := x.db.Client.HcmPerReview.GetX(x.ctx, cardID27(t, item["reviewId"]))
	require.NotNil(t, row.ReasonRef)
	require.NotNil(t, row.ProofID)
	proof := x.db.Client.HcmPerEvidence.GetX(x.ctx, *row.ProofID)
	require.Equal(t, row.ReasonRef, proof.ReasonRef)
	require.NotContains(t, string(proof.Basis), reason)
	secret := x.db.Client.HcmPerSecret.GetX(x.ctx, *row.ReasonRef)
	require.Equal(t, row.CheckCommandID, secret.CommandID)
	require.NotContains(t, string(*secret.Cipher), reason)
	// 原经办与实际核对人可读，普通列表不带意见。
	q := object{"personId": item["personId"], "reviewId": item["reviewId"], "generation": item["generation"]}
	for _, who := range []*fixture{x.reader, x.checker} {
		require.NotContains(t, fmt.Sprint(who.call(t, cardPath27+"reviews", c.read, 200)), reason)
		detail := who.call(t, cardPath27+"reviews", q, 200)["decision"].(map[string]any)
		require.Equal(t, state, detail["state"])
		require.Equal(t, reason, detail["reason"])
	}
	c.denyOpinion27(t, q)
}

// denyOpinion27 按实际账号复验读权，不允许错代或撤权后使用旧定位。
func (c cardCase27) denyOpinion27(t *testing.T, q object) {
	x := c.x
	wrong := clone27(q)
	wrong["generation"] = 99
	x.reader.call(t, cardPath27+"reviews", wrong, 403)
	revokeCardGrant27(t, x, "maker", cardGrants27{maker: c.makerGrant})
	x.reader.call(t, cardPath27+"reviews", q, 403)
	revokeCardGrant27(t, x, "checker", cardGrants27{checker: c.checkGrant})
	x.checker.call(t, cardPath27+"reviews", q, 403)
}

// TestPER0027CardReasonRollback 释放占用失败时，退回意见和证据均不能单独提交。
func TestPER0027CardReasonRollback(t *testing.T) {
	c, item, back := pendingAccess27(t)
	x := c.x
	db, ctx := x.db.Client, x.ctx
	secrets, proofs := db.HcmPerSecret.Query().CountX(ctx), db.HcmPerEvidence.Query().CountX(ctx)
	db.HcmPerExclusion.Use(func(_ ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(context.Context, ent.Mutation) (ent.Value, error) { return 0, nil })
	})
	x.checker.call(t, cardPath27+"return", back, 409)
	row := db.HcmPerReview.GetX(ctx, cardID27(t, item["reviewId"]))
	require.Equal(t, "PENDING", row.State)
	require.Nil(t, row.ReasonRef)
	require.Equal(t, secrets, db.HcmPerSecret.Query().CountX(ctx))
	require.Equal(t, proofs, db.HcmPerEvidence.Query().CountX(ctx))
}
