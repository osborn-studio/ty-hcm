// 任务 0016：页面只拿到后四位以后，新号码和在用号码相同改由服务端拦下。
package server_test

import (
	"crypto/rand"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// sameReason16 页面据此保留已填内容，并提示不用更换。
const sameReason16 = "PER_NUMBER_UNCHANGED"

// requireSame16 提示说清原因，不带出任何号码，也不留下待办和查看记录。
func (x *formal0037) requireSame16(t *testing.T, path string, in object) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	reviews, cases, reads := db.HcmPerReview.Query().CountX(ctx), db.HcmCase.Query().CountX(ctx), db.HcmPerViewLog.Query().CountX(ctx)
	secrets := db.HcmPerSecret.Query().CountX(ctx)
	buf := maskLog16(t)
	code, out := postCard27(x.reader, path, in)
	require.Equal(t, 409, code, out)
	require.Equal(t, sameReason16, out["reason"])
	require.Contains(t, out["message"], "一样")
	// 申请整笔退回，新填的号码和证明都没有留下。
	require.Equal(t, reviews, db.HcmPerReview.Query().CountX(ctx))
	require.Equal(t, cases, db.HcmCase.Query().CountX(ctx))
	require.Equal(t, secrets, db.HcmPerSecret.Query().CountX(ctx))
	require.Equal(t, reads, db.HcmPerViewLog.Query().CountX(ctx))
	for _, key := range []string{"number", "value"} {
		if v, ok := in[key].(string); ok {
			require.NotContains(t, fmt.Sprint(out, buf.String()), strings.ReplaceAll(v, " ", ""))
		}
	}
}

// TestPERSame16Card 卡号只差空格也算相同，换成新号后可以照常提交。
func TestPERSame16Card(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: cardCatalog27})
	one := x.employ0037(t, formalApplicant0037{Card: "000012345678"})
	read := object{"personId": fmt.Sprint(one.PersonID)}
	grant := perDirect(t, x.fixture, x.maker.User.UserID, "card_edit")
	perDirect(t, x.fixture, x.account, "card_check")
	c := cardCase27{x: x, person: one.PersonID, read: read, basis: x.reader.call(t, cardPath27+"basis", read, 200)}
	body := c.submitBody27(c.uploadCard27(t, 1, draftImage(t)))
	for _, number := range []string{"000012345678", "0000 1234 5678"} {
		body["number"], body["requestId"] = number, rand.Text()
		x.requireSame16(t, cardPath27+"submit", body)
	}
	// 被拦下的申请不占用在办名额，同一张照片换上新号就能提交。
	body["number"], body["requestId"] = "0000123412341234", rand.Text()
	require.Equal(t, "PENDING", x.reader.call(t, cardPath27+"submit", body, 200)["state"])
	// 没有换卡权限的人只得到「没有权限」，不能借此试出在用卡号。
	revokeEntry(t, x.fixture, x.maker.User.UserID, grant)
	body["number"], body["requestId"] = "000012345678", rand.Text()
	require.Equal(t, "PER_FORBIDDEN", x.reader.call(t, cardPath27+"submit", body, 403)["reason"])
}

// letterDocument16 找一个末位是校验字母的合成号码，用来核对大小写。
func letterDocument16(t *testing.T) string {
	t.Helper()
	for n := 1; n < 200; n++ {
		if v := document0037(n); strings.HasSuffix(v, "X") {
			return v
		}
	}
	t.Fatal("没有带校验字母的合成号码")
	return ""
}

// TestPERSame16Document 同种类同号码才算没有变化，末位字母不分大小写。只改种类仍可提交。
func TestPERSame16Document(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: profileCatalog26})
	profileRule26(t, x)
	number := letterDocument16(t)
	one := x.employ0037(t, formalApplicant0037{Identity: number})
	for _, value := range []string{number, strings.ToLower(number), " " + number + " "} {
		x.requireSame16(t, profilePath26+"identity", x.identityInputFor26(t, one.PersonID, "ID", object{"value": value}))
	}
	// 登记时选错种类的，号码不变也要能更正。
	in := x.identityInputFor26(t, one.PersonID, "ID", object{"kind": "PASSPORT", "value": number})
	require.Equal(t, "PENDING", x.reader.call(t, profilePath26+"identity", in, 200)["state"])
}
