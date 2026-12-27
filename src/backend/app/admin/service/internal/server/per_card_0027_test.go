// 换工资卡由另一名 HR 独立核对，提交和退回都不改动在用整卡。
package server_test

import (
	"crypto/rand"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	pa "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
)

// cardPath27 换卡入口不接收企业、账套或办理人覆盖参数。
const cardPath27 = "enterprise-personnel-profile/card/"

// cardCatalog27 只配置换卡提交与核对，不从管理员或入职身份推导权限。
func cardCatalog27(rows []object) []object {
	write := object{"bank.name": []string{"read", "write"}, "bank.number": []string{"read", "write"},
		"bank.holder": []string{"read", "write"}, "bank.photo": []string{"read", "write", "original"}}
	read := object{"name": []string{"read"}, "bank.name": []string{"read"}, "bank.number": []string{"read"},
		"bank.holder": []string{"read"}, "bank.photo": []string{"original"}}
	objects := rows[0]["objects"]
	return append(rows,
		object{"id": "per.card_edit", "name": "换工资卡", "resource": "personnel", "action": "card_edit", "objects": objects,
			"profile": object{"fields": write, "states": []string{"ACTIVE"}, "flow": "submit", "node": "submit"}},
		object{"id": "per.card_check", "name": "核对工资卡", "resource": "personnel", "action": "card_check", "objects": objects,
			"profile": object{"fields": read, "states": []string{"VERIFY"}, "flow": "review", "node": "card"}})
}

// cardWeak27 核对人缺卡照片原件权，不能成为换卡来源。
func cardWeak27(rows []object) []object {
	out := cardCatalog27(rows)
	weak := object{"name": []string{"read"}, "bank.name": []string{"read"}, "bank.number": []string{"read"}, "bank.holder": []string{"read"}}
	out[len(out)-1]["profile"] = object{"fields": weak, "states": []string{"VERIFY"}, "flow": "review", "node": "card"}
	return out
}

// cardPhoto27 以企业真实密钥行建立本人原件，只供换卡读取版本。
func (x *formal0037) cardPhoto27(t *testing.T, person int64) int64 {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	// 复用本人真实办理命令，不新造命令或绕过外键。
	cmd := db.HcmCommand.Query().Where(c.TenantID(1)).FirstX(ctx)
	secret := db.HcmPerSecret.Create().SetTenantID(1).SetPersonID(person).SetUID(rand.Text()).SetItem("ASSET").
		SetCommandID(cmd.ID).SetCipher([]byte(rand.Text())).SetKeyVersion(1).SetDigest(strings.Repeat("c", 64)).SaveX(ctx)
	return db.HcmPerAsset.Create().SetTenantID(1).SetSecretID(secret.ID).SetCategory("PHOTO").SetSeq(1).SetEdition(1).
		SetFieldSet([]byte(`["bank.photo"]`)).SetSizeBytes(16).SetFirstAt(time.Now().UTC()).SaveX(ctx).ID
}

// cardCurrent27 只读取本人仍在用的整卡版本。
func (x *formal0037) cardCurrent27(t *testing.T, person int64) *ent.HcmPerProfile {
	t.Helper()
	return x.db.Client.HcmPerProfile.Query().Where(pa.PersonID(person), pa.FieldCode("CARD"), pa.ActiveUntilIsNil()).OnlyX(x.ctx)
}

// TestPER0027FormalCard 提交不写现值，第二笔只能冲突，退回只关本代且原卡不动。
func TestPER0027FormalCard(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: cardCatalog27})
	one := x.employ0037(t, formalApplicant0037{})
	old := x.cardCurrent27(t, one.PersonID)
	read := object{"personId": fmt.Sprint(one.PersonID)}
	// 核对人没有提交权，提交人也没有核对权。
	x.checker.call(t, cardPath27+"basis", read, 403)
	perDirect(t, x.fixture, x.maker.User.UserID, "card_edit")
	perDirect(t, x.fixture, x.account, "card_check")
	basis := x.reader.call(t, cardPath27+"basis", read, 200)
	photo := x.cardPhoto27(t, one.PersonID)
	in := object{"personId": read["personId"], "requestId": rand.Text(), "basis": basis["basis"], "bank": "工商银行",
		"number": "0000123412341234", "holder": "别人", "photoId": fmt.Sprint(photo), "photoEdition": "1", "reason": "本人换卡"}
	// 持卡人不是本人时不接受，原卡不动。
	x.reader.call(t, cardPath27+"submit", in, 409)
	out := x.submit27(t, in, one.PersonID)
	require.Equal(t, old.ID, x.cardCurrent27(t, one.PersonID).ID)
	x.guard27(t, out, in, one.PersonID)
}

// submit27 正确持卡人提交后只能有一笔待核，卡号与原因都不落明文。
func (x *formal0037) submit27(t *testing.T, in object, person int64) map[string]any {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	in["holder"] = db.HcmPerPerson.GetX(ctx, person).DisplayName
	before := db.HcmPerReview.Query().CountX(ctx)
	out := x.reader.call(t, cardPath27+"submit", in, 200)
	require.Equal(t, "PENDING", out["state"])
	require.NotContains(t, fmt.Sprint(out), "0000123412341234")
	require.Equal(t, before+1, db.HcmPerReview.Query().CountX(ctx))
	// 同键重放只回读原结果，换键只能冲突。
	require.Equal(t, out, x.reader.call(t, cardPath27+"submit", in, 200))
	in["requestId"] = rand.Text()
	x.reader.call(t, cardPath27+"submit", in, 409)
	row := db.HcmPerReview.GetX(ctx, cardID27(t, out["reviewId"]))
	rev := db.HcmRevision.GetX(ctx, row.RevisionID)
	require.Equal(t, "card", rev.FormKey)
	require.NotContains(t, string(rev.Payload), "0000123412341234")
	require.NotContains(t, string(rev.Payload), "本人换卡")
	return out
}

// guard27 提交人不能自核也不能退回，核对人退回只关本代且原卡不动。
func (x *formal0037) guard27(t *testing.T, out, in map[string]any, person int64) {
	t.Helper()
	read := object{"personId": fmt.Sprint(person)}
	review := cardID27(t, out["reviewId"])
	// 提交人被排除出待核来源，自己的列表为空。
	list := x.reader.call(t, cardPath27+"reviews", read, 200)
	require.NotContains(t, fmt.Sprint(list), fmt.Sprint(out["reviewId"]))
	back := object{"personId": read["personId"], "requestId": rand.Text(), "reviewId": out["reviewId"],
		"generation": out["generation"], "reason": "非本人卡"}
	x.reader.call(t, cardPath27+"return", back, 403)
	x.reader.call(t, cardPath27+"confirm", object{"personId": read["personId"], "reviewId": out["reviewId"],
		"generation": out["generation"], "basis": "x"}, 503)
	// 核对人能看到本代来源并只能退回，确认在核看证据接入前一律拒绝。
	mine := x.checker.call(t, cardPath27+"reviews", read, 200)
	require.Contains(t, fmt.Sprint(mine), fmt.Sprint(out["reviewId"]))
	x.checker.call(t, cardPath27+"confirm", object{"personId": read["personId"], "reviewId": out["reviewId"],
		"generation": out["generation"], "basis": "x"}, 503)
	back["requestId"] = rand.Text()
	require.Equal(t, "RETURNED", x.checker.call(t, cardPath27+"return", back, 200)["state"])
	require.Equal(t, "RETURNED", x.db.Client.HcmPerReview.GetX(x.ctx, review).State)
	// 退回只关本代来源，原卡与本人整卡资料都不改。
	still := x.cardCurrent27(t, person)
	require.Equal(t, "RETURNED", x.db.Client.HcmPerReview.GetX(x.ctx, review).State)
	require.Nil(t, still.ActiveUntil)
	require.NotContains(t, fmt.Sprint(x.checker.call(t, cardPath27+"reviews", read, 200)), fmt.Sprint(review))
	// 退回后原提交人可以换键再申请，仍不改动原卡。
	in["requestId"] = rand.Text()
	require.Equal(t, "PENDING", x.reader.call(t, cardPath27+"submit", in, 200)["state"])
}

// TestPER0027CardCheckScope 只有提交权的人不能核，缺原照权的核对人不能接单。
func TestPER0027CardCheckScope(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: cardWeak27})
	one := x.employ0037(t, formalApplicant0037{})
	read := object{"personId": fmt.Sprint(one.PersonID)}
	perDirect(t, x.fixture, x.maker.User.UserID, "card_edit")
	perDirect(t, x.fixture, x.account, "card_check")
	basis := x.reader.call(t, cardPath27+"basis", read, 200)
	photo := x.cardPhoto27(t, one.PersonID)
	holder := x.db.Client.HcmPerPerson.GetX(x.ctx, one.PersonID).DisplayName
	in := object{"personId": read["personId"], "requestId": rand.Text(), "basis": basis["basis"], "bank": "工商银行",
		"number": "0000123412341234", "holder": holder, "photoId": fmt.Sprint(photo), "photoEdition": "1", "reason": "本人换卡"}
	// 只授核对权不能提交换卡。
	other := object{}
	for k, v := range in {
		other[k] = v
	}
	other["requestId"] = rand.Text()
	x.checker.call(t, cardPath27+"submit", other, 403)
	// 缺原照权的核对人不入池，提交只能受阻且不建待核。
	before := x.db.Client.HcmPerReview.Query().CountX(x.ctx)
	x.reader.call(t, cardPath27+"submit", in, 409)
	require.Equal(t, before, x.db.Client.HcmPerReview.Query().CountX(x.ctx))
}

// cardID27 回执里的业务号保持文本，比较前先解析。
func cardID27(t *testing.T, v any) int64 {
	t.Helper()
	id, err := strconv.ParseInt(fmt.Sprint(v), 10, 64)
	require.NoError(t, err)
	return id
}
