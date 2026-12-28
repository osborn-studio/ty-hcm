// 从真实换卡原单核验另一公司的入职受理边界。
package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	dk "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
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

// TestPER0027CardShared 双向验证合并两端、拆回及跨公司调入，正式上传和旧原件各走一次。
func TestPER0027CardShared(t *testing.T) {
	for _, kind := range []string{"MERGE", "REVERSE", "SPLIT", "TRANSFER"} {
		t.Run(kind, func(t *testing.T) { sharedCard27(t, kind) })
	}
}

// sharedCard27 先受理他单必须拒绝换卡，他单撤回后换卡占用，反向再送审也应拒绝。
func sharedCard27(t *testing.T, kind string) {
	c := firstEmployer27(t)
	x := c.x
	id, edition := x.cardPhoto27(t, c.person)
	in := c.submitBody27(object{"assetId": id, "assetEdition": edition})
	upload := c.uploadCard27(t, 1, draftImage(t))
	d := c.otherDocket27(t, kind)
	c.checkEntry27(t, d, nil)
	// 两个入口都应回滚，草稿仍可在撤回后送核。
	x.reader.call(t, cardPath27+"submit", in, 409)
	x.reader.call(t, cardPath27+"submit", c.submitBody27(upload), 409)
	d = x.db.Client.HcmPerDocket.UpdateOne(d).SetStage("WITHDRAWN").AddVersion(1).SaveX(x.ctx)
	x.submit27(t, c.submitBody27(upload), c.person)
	c.checkEntry27(t, d, flow.ErrConflict)
}

// otherDocket27 建立冻结业务正文，反向合并只通过另一端的自然人键关联。
func (c cardCase27) otherDocket27(t *testing.T, kind string) *ent.HcmPerDocket {
	x := c.x
	tx, err := x.db.Client.Tx(x.ctx)
	require.NoError(t, err)
	db, ctx := tx.Client(), x.ctx
	owner := db.HcmPerDocket.Query().Where(dk.Kind("CARD")).OnlyX(ctx)
	subject, key, term := sharedTerm27(owner, kind)
	raw, sum := digestSpec(t, object{"Term": term})
	// 原单和修订同事务满足延后约束。
	a := db.HcmCase.Create().SetTenantID(owner.TenantID).SetBookID(owner.BookID).SetCompanyKey(owner.CompanyKey).SetBusinessCode("PER").SetObjectKey(rand.Text()).SaveX(ctx)
	r := db.HcmRevision.Create().SetTenantID(a.TenantID).SetCaseID(a.ID).SetBookID(a.BookID).SetRevisionNo(a.CurrentNo).SetOwnerMemberID(owner.OwnerMember).
		SetOwnerBindingID(owner.OwnerBindingID).SetFormKey(key).SetFormVersion("v1").SetPayload(raw).SetApprovalState("DRAFT").SaveX(ctx)
	d := db.HcmPerDocket.Create().SetTenantID(a.TenantID).SetBookID(a.BookID).SetCaseID(a.ID).SetRootCaseID(a.ID).SetRevisionID(r.ID).
		SetKind("MOVE").SetSubjectKey(subject).SetCompanyKey(owner.CompanyKey).SetOrgID(owner.OrgID).SetOwnerMember(owner.OwnerMember).
		SetOwnerBindingID(owner.OwnerBindingID).SetStage("APPROVING").SetFillMode("NONE").SetFillEpoch(1).SetAllowedFields([]byte("[]")).SetBasisDigest(sum).SetForm([]byte("{}")).SaveX(ctx)
	require.NoError(t, tx.Commit())
	return d.Unwrap()
}

// sharedTerm27 合拆从两端分别发起，调入另一家公司。
func sharedTerm27(owner *ent.HcmPerDocket, kind string) (string, string, object) {
	term := object{"company": owner.CompanyKey, "effectiveOn": "2028-02-01"}
	from, to := owner.SubjectKey, "another-root"
	if kind == "TRANSFER" {
		term["axis"], term["target"] = kind, object{"company": "co2"}
		return from, "transfer", term
	}
	// 反向发起的合并仅在保留方人员键上命中。
	if kind == "REVERSE" {
		from, to, kind = to, from, "MERGE"
	}
	sides := object{"fromKey": from, "toKey": to}
	if kind == "SPLIT" {
		sides["prior"] = "earlier-merge"
	}
	term["axis"], term["value"], term["resolution"] = "RESOLUTION", kind, sides
	return from, "resolution", term
}
