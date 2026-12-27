// 从正式发单、真实经办材料和照片走到批准，不用手写代录稿代替提交。
package server_test

import (
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperarrivalcheck"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/service"
)

// proxyFields0036 经办可录的八项，不含工资或调动安排。
func proxyFields0036() []string {
	keys := slices.Sorted(maps.Keys((formalApplicant0037{}).details0037()))
	return append(keys, "identity.photo", "bank.photo")
}

// proxyCatalog0036 代录与核验各取自身许可，已有代录动作时只补字段范围。
func proxyCatalog0036(items []object) []object {
	fields := object{}
	for _, key := range proxyFields0036() {
		fields[key] = []string{"write"}
	}
	// 正式目录已含代录动作，重复登记会使授权目录失效。
	for _, item := range items {
		if item["action"] != "proxyFill" {
			continue
		}
		existing := item["profile"].(object)["fields"].(object)
		for key, uses := range fields {
			if _, ok := existing[key]; !ok {
				existing[key] = uses
			}
		}
		return items
	}
	p := object{"fields": fields, "states": []string{"VERIFY", "FILL", "SUPPLEMENT", "RETURNED"}}
	return append(items, object{"id": "per.proxyFill", "resource": "personnel", "action": "proxyFill", "name": "代录", "objects": items[0]["objects"], "profile": p})
}

// formalProxy0036 从正式发起创建代录稿，保留原代录人的绑定。
func formalProxy0036(t *testing.T) (*formal0037, *intake0035) {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Extend: proxyCatalog0036})
	// 正式目录和 startFormalWith0037 已授代录权，不重复授予同一事项。
	x.proxy = service.ProxyReason{Kind: "OTHER", Detail: "本次委托经办人录入"}
	x.prepareApplicant0037(t, formalApplicant0037{})
	d := x.register0037(t)
	require.Equal(t, "PROXY", d.FillMode)
	o := &originals21{approvalEnv: x.approvalEnv, store: x.store, d: d}
	o.store.Uses = data.UseGuard{Clock: o, Scopes: o.scopes}
	v := &intake0035{originals21: o, ctx: x.ctx}
	v.store.Session = proxyActor0036(t, v.reader)
	v.platform.Materials = func(int64) data.SecretRepo { return v.store }
	return x, v
}

// proxyMaterial0036 由当前命令产生操作人及部门，表单只带版本和本次资料。
func (v *intake0035) proxyMaterial0036(t *testing.T, kind, action string) data.ProxyMaterials {
	t.Helper()
	db, ctx := v.db.Client, v.ctx
	d := db.HcmPerDocket.GetX(ctx, v.d.ID)
	b := db.HcmPersonBinding.GetX(ctx, d.OwnerBindingID)
	key := rand.Text()
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(key)))
	c := db.HcmCommand.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetActorKey(b.PersonKey).SetActionCode("PER_PROXY_" + kind).
		SetObjectKey(fmt.Sprintf("case:%d", d.CaseID)).SetRequestKey(key).SetRequestDigest(digest).SetTraceID(key).
		SetOutcome("COMPLETED").SetResultRef(fmt.Sprint(d.RevisionID)).SaveX(ctx)
	// 委托人的授权不用于经办人之外的身份。
	page := data.FormTarget{Case: d.CaseID, Revision: d.RevisionID, Version: d.Version, Epoch: d.FillEpoch}
	q := data.EntryReviewCommand{Tenant: d.TenantID, Book: d.BookID, Member: d.OwnerMember, Binding: b.ID, Actor: b.PersonKey, Command: c.ID, Target: page,
		OwnerEpoch: d.OwnerEpoch, At: time.Now().UTC(), Digest: digest, Action: action, Permitted: proxyFields0036()}
	return data.ProxyMaterials{Store: v.store, Review: q}
}

// proxyPhoto0036 实际上传、分块、归单，原件用途指向当前代理录入人。
func (v *intake0035) proxyPhoto0036(t *testing.T, kind string) {
	t.Helper()
	m := v.proxyMaterial0036(t, "PHOTO", "PROXY_SAVE")
	q := m.Review
	raw := draftImage(t)
	p := data.UploadPlan{Tenant: q.Tenant, Book: q.Book, Case: q.Target.Case, Member: q.Member, Binding: q.Binding, Actor: q.Actor, Command: q.Command,
		Target: fmt.Sprintf("entry/%d/%d", q.Target.Case, q.Target.Revision), Category: kind, Sequence: 1, Edition: 1, Extension: "png", Size: int64(len(raw)), Digest: fmt.Sprintf("%x", sha256.Sum256(raw))}
	u := m.Upload()
	_, err := u.Begin(v.ctx, p)
	ensure(t, err)
	v.uploadParts0037(t, u, p, raw)
	// 原件核看须读取本单实际归档的图片。
	_, err = m.Attach(v.ctx, p, kind)
	ensure(t, err)
	if kind == "ID_BOTH" {
		v.body = raw
	}
}

// proxySave0036 代录人的本次材料与代录记录同一事务办理。
func (v *intake0035) proxySave0036(t *testing.T, m data.ProxyMaterials, values map[string]string) {
	t.Helper()
	ensure(t, roles.AttemptTransaction(v.ctx, v.db.Client, func(tx *ent.Tx) error { return m.Save(v.ctx, tx, values) }).Err)
	v.d = v.db.Client.HcmPerDocket.GetX(v.ctx, v.d.ID)
}

// submitProxy0036 先保存原值和原件，再对本次代录作独立签署。
func (x *formal0037) submitProxy0036(t *testing.T, v *intake0035) {
	t.Helper()
	v.proxySave0036(t, v.proxyMaterial0036(t, "SAVE", "PROXY_SAVE"), x.person.details0037())
	v.proxyPhoto0036(t, "ID_BOTH")
	v.proxyPhoto0036(t, "BANK_CARD")
	v.proxySave0036(t, v.proxyMaterial0036(t, "START", "PROXY_SUBMIT"), nil)
	require.Equal(t, "VERIFY", v.d.Stage)
	v.readDraft0037(t)
	sample := &takeoverSample{approvalEnv: x.approvalEnv, docket: v.d, before: x.db.Client.HcmRevision.GetX(x.ctx, v.d.RevisionID)}
	signed := sample.status0036(t, v.store.Session)
	require.Equal(t, "本人未确认", signed.Label())
	require.Equal(t, "OTHER", signed.Reason)
	require.Positive(t, signed.ReasonRef)
}

// TestPER0036FormalProxy 经办本人可以核验，不得审批自己的代录单；未确认也须真实核验七项。
func TestPER0036FormalProxy(t *testing.T) {
	x, v := formalProxy0036(t)
	x.submitProxy0036(t, v)
	x.editProxy0036(t, v)
	for _, field := range []per.PhotoField{per.IDType, per.IDName, per.IDNumber, per.IDExpiry, per.CardNumber, per.CardBank, per.CardHolder} {
		v.verifyField0037(t, field)
	}
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	v.reader.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 403)
	v.view(t, v.checker, sent)
	ap := approvalConfirm(t, v.checker, approvalAction(sent, "APPROVE"))
	x.arrive0037(t, v, ap)
}

// mode0036 由实际发单选择确定填写方式。
func (x *formal0037) mode0036() string {
	if x.proxy.Kind != "" {
		return "PROXY"
	}
	return "SELF"
}

// proxyOwner0036 取本人当次登录的受限授权，重登时不能借用经办人的账号。
func (x *formal0037) proxyOwner0036(t *testing.T, v *intake0035) roles.Actor {
	t.Helper()
	return ownerActor0036(t, x.session0037(t, v), v)
}

// again0036 已启用的本人账号按当前有效入口重登，不再签发第二次启用票据。
func (x *formal0037) again0036(t *testing.T, v *intake0035) roles.Actor {
	t.Helper()
	row := v.db.Client.HcmPerEntryAccess.Query().Where(hcmperentryaccess.CaseID(v.d.CaseID), hcmperentryaccess.StateNEQ("INVALID")).FirstX(v.ctx)
	return ownerActor0036(t, v.loginKnown0037(t, uint32(row.UserID), x.logins[v.d.SubjectKey]), v)
}

// ownerActor0036 本人身份来自实际登录，且不能与当前经办人是同一成员。
func ownerActor0036(t *testing.T, scope identity.EntryScope, v *intake0035) roles.Actor {
	t.Helper()
	require.NotEqual(t, scope.Member, v.store.Session.MembershipID)
	return roles.Actor{TenantID: scope.Tenant, UserID: scope.User, MembershipID: scope.Member, BookID: scope.Book, Epoch: scope.Epoch}
}

// editProxy0036 本人实际确认后经办改正银行名称。旧确认失效，原代录人、时间和原因不可重写。
func (x *formal0037) editProxy0036(t *testing.T, v *intake0035) {
	t.Helper()
	self := x.proxyOwner0036(t, v)
	v.proxy0036Case(t, self, "CONFIRM", v.d)
	proof := &takeoverSample{approvalEnv: x.approvalEnv, docket: v.d, before: x.db.Client.HcmRevision.GetX(x.ctx, v.d.RevisionID)}
	before := proof.status0036(t, v.store.Session)
	require.Equal(t, "本人已确认", before.Label())
	// 整卡按一份受控密文改写，不能只替换其中一项。
	x.person.Bank = "示例银行新城支行"
	v.proxySave0036(t, v.proxyMaterial0036(t, "EDIT", "PROXY_SUBMIT"), map[string]string{"bank.name": x.person.Bank, "bank.number": x.person.Card})
	after := proof.status0036(t, v.store.Session)
	require.Equal(t, "本人未确认", after.Label())
	require.Equal(t, before.Edition+1, after.Edition)
	require.Equal(t, before.Clerk, after.Clerk)
	require.True(t, before.Recorded.Equal(after.Recorded))
	require.Equal(t, before.ReasonRef, after.ReasonRef)
}

// confirmProxy0036 亲验完成后仍不能代替本人认可。独立登录确认后继续原批准。
func (x *formal0037) confirmProxy0036(t *testing.T, v *intake0035, a *registeredExecution) {
	t.Helper()
	v.reader.call(t, approvalPath+"preview", entryAction(a.ready, "DISPATCH"), 409)
	d := x.db.Client.HcmPerDocket.GetX(x.ctx, v.d.ID)
	require.Equal(t, "ARRIVAL", d.Stage)
	require.Zero(t, x.db.Client.HcmPerArrivalCheck.Query().Where(hcmperarrivalcheck.RevisionID(d.RevisionID)).CountX(x.ctx))
	v.proxy0036Case(t, x.again0036(t, v), "CONFIRM", d)
	require.Equal(t, "本人已确认", a.status0036(t, v.store.Session).Label())
}
