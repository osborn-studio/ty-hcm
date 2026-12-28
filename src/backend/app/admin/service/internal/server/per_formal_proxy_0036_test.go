// 从正式发单、真实经办材料和照片走到批准，不用手写代录稿代替提交。
package server_test

import (
	"maps"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperarrivalcheck"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	"go-wind-admin/app/admin/service/internal/identity"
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

// submitProxy0036 先保存原值和原件，再对本次代录作独立签署。
func (x *formal0037) submitProxy0036(t *testing.T, v *intake0035) {
	t.Helper()
	v.finalSave0036(t, x, x.person.details0037(), false)
	_, _, v.body = v.finalUpload0036(t, x, "ID_BOTH")
	v.finalUpload0036(t, x, "BANK_CARD")
	v.finalSave0036(t, x, nil, true)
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
	v.verifyAllEntries37(t)
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	v.reader.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 403)
	v.approvalPhoto0036(t, sent)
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

// editProxy0036 本人实际确认后经办改正银行名称。旧确认失效，原代录人、时间和原因不可重写。
func (x *formal0037) editProxy0036(t *testing.T, v *intake0035) {
	t.Helper()
	self := x.activateProxy0036(t, v)
	selfProxyConfirm0035(t, v, self)
	proof := &takeoverSample{approvalEnv: x.approvalEnv, docket: v.d, before: x.db.Client.HcmRevision.GetX(x.ctx, v.d.RevisionID)}
	before := proof.status0036(t, v.store.Session)
	require.Equal(t, "本人已确认", before.Label())
	// 整卡按一份受控密文改写，不能只替换其中一项。
	x.person.Bank = "示例银行新城支行"
	v.finalSave0036(t, x, map[string]string{"bank.name": x.person.Bank, "bank.number": x.person.Card}, true)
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
	row := v.db.Client.HcmPerEntryAccess.Query().Where(hcmperentryaccess.CaseID(d.CaseID), hcmperentryaccess.StateNEQ("INVALID")).FirstX(v.ctx)
	self := x.selfLogin0037(t, v, identity.EntryScope{User: uint32(row.UserID)})
	self.call(t, "my-entry/answer", v.selfAnswerBody0035(t, selfAnswer0035{Action: "CONFIRM"}), 200)
	require.Equal(t, "本人已确认", a.status0036(t, v.store.Session).Label())
}
