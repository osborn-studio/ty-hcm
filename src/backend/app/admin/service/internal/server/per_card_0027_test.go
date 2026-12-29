// 换工资卡由另一名 HR 独立核对，提交和退回都不改动在用整卡。
package server_test

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	pa "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	rv "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	pool "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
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

// cardPhoto27 取本人入职时通过正式上传归单的整卡照片，不手插附件。
func (x *formal0037) cardPhoto27(t *testing.T, person int64) (int64, int64) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	row := db.HcmPerPerson.GetX(ctx, person)
	uses := db.HcmPerRetention.Query().Where(u.SubjectKey(row.PersonKey), u.State("OPEN"), u.ClosedAtIsNil()).AllX(ctx)
	ids := make([]int64, 0, len(uses))
	for _, use := range uses {
		ids = append(ids, use.SecretID)
	}
	asset := db.HcmPerAsset.Query().Where(pa.SecretIDIn(ids...), pa.Category("BANK_CARD"), pa.SupersededAtIsNil()).
		Order(ent.Desc(pa.FieldID)).FirstX(ctx)
	return asset.ID, asset.Edition
}

// cardCurrent27 只读取本人仍在用的整卡版本。
func (x *formal0037) cardCurrent27(t *testing.T, person int64) *ent.HcmPerProfile {
	t.Helper()
	return x.db.Client.HcmPerProfile.Query().Where(p.PersonID(person), p.FieldCode("CARD"), p.ActiveUntilIsNil()).OnlyX(x.ctx)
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
	photo, edition := x.cardPhoto27(t, one.PersonID)
	in := object{"personId": read["personId"], "requestId": rand.Text(), "basis": basis["basis"], "bank": "工商银行",
		"number": "0000123412341234", "holder": "别人", "photoId": fmt.Sprint(photo), "photoEdition": fmt.Sprint(edition), "reason": "本人换卡"}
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
	// 提交人被排除出待核来源，自己的列表为空。
	list := x.reader.call(t, cardPath27+"reviews", read, 200)
	require.NotContains(t, fmt.Sprint(list), fmt.Sprint(out["reviewId"]))
	confirm := object{"personId": read["personId"], "requestId": rand.Text(), "reviewId": out["reviewId"],
		"generation": out["generation"], "basis": "x"}
	back := object{"personId": read["personId"], "requestId": rand.Text(), "reviewId": out["reviewId"],
		"generation": out["generation"], "reason": "非本人卡"}
	x.reader.call(t, cardPath27+"return", back, 403)
	x.reader.call(t, cardPath27+"confirm", confirm, 403)
	// 核对人能看到本代来源并只能退回，确认须先核看原照。
	mine := x.checker.call(t, cardPath27+"reviews", read, 200)
	require.Contains(t, fmt.Sprint(mine), fmt.Sprint(out["reviewId"]))
	x.checker.call(t, cardPath27+"confirm", confirm, 409)
	back["basis"] = x.cardItem27(t, x.checker, read, out)["basis"]
	x.returnCard27(t, return27{read: read, back: back, review: cardID27(t, out["reviewId"]), person: person}, in)
}

// return27 一次退回所需的定位和请求体。
type return27 struct {
	read   object // 人员定位
	back   object // 退回请求
	review int64  // 待核行
	person int64  // 员工
}

// returnCard27 退回只关本代来源，原卡与本人整卡资料都不改。
func (x *formal0037) returnCard27(t *testing.T, r return27, in map[string]any) {
	t.Helper()
	// 核对人退回后本代关闭，待核列表不再出现。
	r.back["requestId"] = rand.Text()
	require.Equal(t, "RETURNED", x.checker.call(t, cardPath27+"return", r.back, 200)["state"])
	require.Equal(t, "RETURNED", x.db.Client.HcmPerReview.GetX(x.ctx, r.review).State)
	still := x.cardCurrent27(t, r.person)
	require.Nil(t, still.ActiveUntil)
	require.NotContains(t, fmt.Sprint(x.checker.call(t, cardPath27+"reviews", r.read, 200)), fmt.Sprint(r.review))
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
	photo, edition := x.cardPhoto27(t, one.PersonID)
	holder := x.db.Client.HcmPerPerson.GetX(x.ctx, one.PersonID).DisplayName
	in := object{"personId": read["personId"], "requestId": rand.Text(), "basis": basis["basis"], "bank": "工商银行",
		"number": "0000123412341234", "holder": holder, "photoId": fmt.Sprint(photo), "photoEdition": fmt.Sprint(edition), "reason": "本人换卡"}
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

// submitCard27 以正式上传的本人整卡照片提交一笔换卡并返回待核定位。
func (x *formal0037) submitCard27(t *testing.T, person int64, read, basis object) object {
	t.Helper()
	photo, edition := x.cardPhoto27(t, person)
	holder := x.db.Client.HcmPerPerson.GetX(x.ctx, person).DisplayName
	in := object{"personId": read["personId"], "requestId": rand.Text(), "basis": basis["basis"], "bank": "工商银行",
		"number": "0000123412341234", "holder": holder, "photoId": fmt.Sprint(photo), "photoEdition": fmt.Sprint(edition), "reason": "本人换卡"}
	return x.submit27(t, in, person)
}

// cardItem27 核对人从待核列表取得本代定位、依据和代次。
func (x *formal0037) cardItem27(t *testing.T, who *fixture, read, out object) object {
	t.Helper()
	list := who.call(t, cardPath27+"reviews", read, 200)
	for _, raw := range list["items"].([]any) {
		item := raw.(map[string]any)
		if fmt.Sprint(item["reviewId"]) == fmt.Sprint(out["reviewId"]) {
			return item
		}
	}
	t.Fatalf("核对人待核列表缺少 %v", out["reviewId"])
	return nil
}

// viewCard27 核对人取原照并登记展示，返回服务端查看键。
func (x *formal0037) viewCard27(t *testing.T, item, read object) string {
	t.Helper()
	return fmt.Sprint(x.viewCardBody27(t, item, read)["viewKey"])
}

// viewCardBody27 返回登记展示的同一次取件结果，供补卡时核对新旧字段。
func (x *formal0037) viewCardBody27(t *testing.T, item, read object) object {
	t.Helper()
	req := object{"personId": read["personId"], "reviewId": item["reviewId"], "generation": item["generation"]}
	shot := x.checker.call(t, cardPath27+"photo", req, 200)
	require.NotEmpty(t, shot["content"])
	disp := object{"personId": read["personId"], "reviewId": item["reviewId"], "generation": item["generation"], "viewKey": shot["viewKey"]}
	require.Equal(t, "VIEWED", x.checker.call(t, cardPath27+"display", disp, 200)["state"])
	return shot
}

// cardConfirm27 组装核对确认请求，依据与代次取自已授待核列表。
func cardConfirm27(read, item object) object {
	return object{"personId": read["personId"], "requestId": rand.Text(), "reviewId": item["reviewId"], "generation": item["generation"],
		"basis": item["basis"], "recognition": "MATCH", "ownerConfirmed": true}
}

// TestPER0027FormalCardConfirm 另一位 HR 实际核看原照后一次采用，两家公司共用新卡。
func TestPER0027FormalCardConfirm(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: cardCatalog27})
	one := x.employ0037(t, formalApplicant0037{})
	x.employ0037(t, formalApplicant0037{Company: "co2", Existing: one.PersonID})
	old := x.cardCurrent27(t, one.PersonID)
	read := object{"personId": fmt.Sprint(one.PersonID)}
	perDirect(t, x.fixture, x.maker.User.UserID, "card_edit")
	perDirect(t, x.fixture, x.account, "card_check")
	basis := x.reader.call(t, cardPath27+"basis", read, 200)
	out := x.submitCard27(t, one.PersonID, read, basis)
	item := x.cardItem27(t, x.checker, read, out)
	confirm := cardConfirm27(read, item)
	// 核对前沿用原卡，未核看原照不能确认。
	require.Equal(t, old.ID, x.cardCurrent27(t, one.PersonID).ID)
	require.Equal(t, "PENDING", out["state"])
	x.checker.call(t, cardPath27+"confirm", confirm, 409)
	x.viewCard27(t, item, read)
	// 提交人不能替核对人确认，核对人看过原照后才能一次采用。
	x.reader.call(t, cardPath27+"confirm", confirm, 403)
	reply := x.checker.call(t, cardPath27+"confirm", confirm, 200)
	require.Equal(t, "APPLIED", reply["state"])
	x.assertCardAdopted27(t, old, one.PersonID)
	x.replayCardConfirm27(t, confirm, reply)
}

// replayCardConfirm27 同键重放只回读，换键已无待核。
func (x *formal0037) replayCardConfirm27(t *testing.T, confirm, reply object) {
	t.Helper()
	require.Equal(t, reply, x.checker.call(t, cardPath27+"confirm", confirm, 200))
	confirm["requestId"] = rand.Text()
	x.checker.call(t, cardPath27+"confirm", confirm, 409)
}

// assertCardAdopted27 新卡同时覆盖两家在职公司，旧版关闭且原待核完成。
func (x *formal0037) assertCardAdopted27(t *testing.T, old *ent.HcmPerProfile, person int64) {
	t.Helper()
	now := x.cardCurrent27(t, person)
	require.NotEqual(t, old.ID, now.ID)
	require.Equal(t, old.Edition+1, now.Edition)
	require.NotNil(t, x.db.Client.HcmPerProfile.GetX(x.ctx, old.ID).ActiveUntil)
	require.Equal(t, 2, x.db.Client.HcmPerRetention.Query().Where(u.ProfileID(now.ID), u.State("OPEN")).CountX(x.ctx))
	// 原待核完成且同代来源全部关闭。
	row := x.db.Client.HcmPerReview.Query().Where(rv.Kind("CARD")).Order(ent.Desc(rv.FieldID)).FirstX(x.ctx)
	require.Equal(t, "PASSED", row.State)
	require.NotNil(t, x.db.Client.HcmPerTaskPool.Query().Where(pool.ReviewID(row.ID)).FirstX(x.ctx).ClosedAt)
}

// TestPER0027CardReassess 核对人失权换代回收，提交人授权变化整单失效，均不改原卡。
func TestPER0027CardReassess(t *testing.T) {
	for _, lost := range []string{"checker", "maker"} {
		t.Run(lost, func(t *testing.T) {
			fixtureCase27(t, lost)
		})
	}
}

// fixtureCase27 走一次完整核看后撤销对应授权，再用确认触发重核与回收。
func fixtureCase27(t *testing.T, lost string) {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Extend: cardCatalog27})
	one := x.employ0037(t, formalApplicant0037{})
	old := x.cardCurrent27(t, one.PersonID)
	read := object{"personId": fmt.Sprint(one.PersonID)}
	grants := cardGrants27{maker: perDirect(t, x.fixture, x.maker.User.UserID, "card_edit"),
		checker: perDirect(t, x.fixture, x.account, "card_check")}
	basis := x.reader.call(t, cardPath27+"basis", read, 200)
	out := x.submitCard27(t, one.PersonID, read, basis)
	item := x.cardItem27(t, x.checker, read, out)
	x.viewCard27(t, item, read)
	revokeCardGrant27(t, x, lost, grants)
	x.checker.call(t, cardPath27+"confirm", cardConfirm27(read, item), 409)
	x.assertCardRetired27(t, loss27{person: one.PersonID, old: old, review: cardID27(t, out["reviewId"]), lost: lost})
}

// loss27 一次重核回收的断言对象。
type loss27 struct {
	person int64              // 员工
	old    *ent.HcmPerProfile // 原在用整卡
	review int64              // 待核行
	lost   string             // 哪一方失去授权
}

// cardGrants27 提交与核对双方本次获得的独立授权。
type cardGrants27 struct {
	maker   object // 换卡提交授权
	checker object // 核对授权
}

// revokeCardGrant27 只撤销对应成员的换卡或核对授权。
func revokeCardGrant27(t *testing.T, x *formal0037, lost string, grants cardGrants27) {
	t.Helper()
	account, receipt := any(x.maker.User.UserID), grants.maker
	if lost == "checker" {
		account, receipt = x.account, grants.checker
	}
	q := directRequest(t, x.fixture, account, "REVOKE")
	q["recordId"], q["recordVersion"] = receipt["id"], receipt["version"]
	directCommit(t, x.fixture, q)
}

// assertCardRetired27 旧池关闭、证明清空、原卡不动，且按失权方区分换代或失效。
func (x *formal0037) assertCardRetired27(t *testing.T, c loss27) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	row := db.HcmPerReview.GetX(ctx, c.review)
	if c.lost == "checker" {
		require.Equal(t, "BLOCKED", row.State)
		require.Equal(t, int32(2), row.Generation)
	} else {
		require.Equal(t, "INVALID", row.State)
		require.Equal(t, int32(1), row.Generation)
	}
	// 旧代证明和照片状态清空，原池关闭。
	require.Nil(t, row.ProofID)
	require.Nil(t, row.PhotoState)
	require.NotNil(t, db.HcmPerTaskPool.Query().Where(pool.ReviewID(c.review)).FirstX(ctx).ClosedAt)
	require.Equal(t, c.old.ID, x.cardCurrent27(t, c.person).ID)
	require.Nil(t, db.HcmPerProfile.GetX(ctx, c.old.ID).ActiveUntil)
}

// postCard27 并发请求不使用会终止测试的断言，只回状态码和正文。
func postCard27(f *fixture, path string, in object) (int, object) {
	body, _ := json.Marshal(in)
	req := httptest.NewRequest(http.MethodPost, "/admin/v1/"+path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+f.token)
	out := httptest.NewRecorder()
	f.http.ServeHTTP(out, req)
	var got object
	_ = json.Unmarshal(out.Body.Bytes(), &got)
	return out.Code, got
}

// TestPER0027CardConfirmRace 并发确认只成功一次，采用与关池仅提交一笔。
func TestPER0027CardConfirmRace(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: cardCatalog27})
	one := x.employ0037(t, formalApplicant0037{})
	x.employ0037(t, formalApplicant0037{Company: "co2", Existing: one.PersonID})
	old := x.cardCurrent27(t, one.PersonID)
	read := object{"personId": fmt.Sprint(one.PersonID)}
	perDirect(t, x.fixture, x.maker.User.UserID, "card_edit")
	perDirect(t, x.fixture, x.account, "card_check")
	basis := x.reader.call(t, cardPath27+"basis", read, 200)
	out := x.submitCard27(t, one.PersonID, read, basis)
	item := x.cardItem27(t, x.checker, read, out)
	x.viewCard27(t, item, read)
	// 两份独立请求并发确认同一待核。
	first, second := cardConfirm27(read, item), cardConfirm27(read, item)
	codes := raceCardConfirm27(x, first, second)
	require.ElementsMatch(t, []int{200, 409}, codes)
	x.assertCardAdopted27(t, old, one.PersonID)
	// 获胜请求同键重放只回读。
	winner := first
	if codes[0] != 200 {
		winner = second
	}
	require.Equal(t, "APPLIED", x.checker.call(t, cardPath27+"confirm", winner, 200)["state"])
}

// raceCardConfirm27 两个独立请求并发确认同一待核，返回各自状态码。
func raceCardConfirm27(x *formal0037, first, second object) []int {
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i, in := range []object{first, second} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i], _ = postCard27(x.checker, cardPath27+"confirm", in)
		}()
	}
	wg.Wait()
	return codes
}

// cardID27 回执里的业务号保持文本，比较前先解析。
func cardID27(t *testing.T, v any) int64 {
	t.Helper()
	id, err := strconv.ParseInt(fmt.Sprint(v), 10, 64)
	require.NoError(t, err)
	return id
}
