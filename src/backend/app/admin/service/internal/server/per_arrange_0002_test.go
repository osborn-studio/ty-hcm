// 用本人真实开通、填写、核验和确认验证用工安排调整。
package server_test

import (
	"crypto/rand"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"testing"
	"time"
)

// arrangePath2 仅选账模式注册。
const arrangePath2 = "enterprise-personnel/drafts/arrange"

// arrangeRequest2 每次从锁内最新版本发起。
func arrangeRequest2(t *testing.T, x *formal0037, v *intake0035) object {
	return object{"target": itemTarget36(t, v.originals21), "terms": x.issueTerms0037(), "requestId": rand.Text()}
}

// TestPERPage0002Arrange 员工看到最新安排，重发不重复密封。
func TestPERPage0002Arrange(t *testing.T) {
	x := startFormal0037(t)
	v, f := x.selfOpen0035(t, x.register0037(t))
	q := arrangeRequest2(t, x, v)
	q["terms"].(object)["amount"] = "7351"
	got := x.reader.call(t, arrangePath2, q, 200)
	require.Equal(t, "FILL", got["stage"])
	require.Equal(t, got, x.reader.call(t, arrangePath2, q, 200))
	// 旧版本和原号异义一律拒绝。
	q["terms"].(object)["amount"] = "7352"
	x.reader.call(t, arrangePath2, q, 409)
	q["requestId"] = rand.Text()
	x.reader.call(t, arrangePath2, q, 409)
	view := v.selfRead0037(t, f)
	require.Equal(t, "7351.00", view["offer"].(object)["amount"])
	require.NotContains(t, string(v.d.Form), "7351.00")
}

// TestPERPage0002Reconfirm 改日期只撤销有效期核验，原件和其他项目不重填。
func TestPERPage0002Reconfirm(t *testing.T) {
	x := startFormal0037(t)
	v, f := x.selfOpen0035(t, x.register0037(t))
	x.selfBegin0037(t, v, f, v.selfRead0037(t, f))
	v.selfPhoto0037(t, f, "ID_BOTH")
	v.selfPhoto0037(t, f, "BANK_CARD")
	v.selfDeclare0037(t, f, v.selfRead0037(t, f))
	v.readDraft0037(t)
	v.verifyAllEntries37(t)
	// 日期变化后只有员工可以确认。
	q := arrangeRequest2(t, x, v)
	day, err := time.Parse(time.DateOnly, x.day)
	require.NoError(t, err)
	q["terms"].(object)["start"] = day.AddDate(0, 0, 1).Format(time.DateOnly)
	got := x.reader.call(t, arrangePath2, q, 200)
	require.Equal(t, "SUPPLEMENT", got["stage"])
	require.Equal(t, got, x.reader.call(t, arrangePath2, q, 200))
	checkReconfirm2(t, x, v, f)
}

// checkReconfirm2 没有重认不能提交，确认后能回到核验。
func checkReconfirm2(t *testing.T, x *formal0037, v *intake0035, f *fixture) {
	rows := x.db.Client.HcmPerReview.Query().Where(hcmperreview.RevisionID(v.d.RevisionID), hcmperreview.Kind("FIELD")).AllX(x.ctx)
	require.Len(t, rows, 10)
	for _, r := range rows {
		require.Equal(t, r.ObjectKey == "identity.expiry", r.State == "INVALID")
	}
	// 待补交不允许继续改安排。
	x.reader.call(t, arrangePath2, arrangeRequest2(t, x, v), 409)
	view := v.selfRead0037(t, f)
	require.Contains(t, view["confirm"], "arrangement")
	body := v.selfBody0037(t, nil)
	body["truth"] = true
	f.call(t, "my-entry/declare", body, 409)
	v.selfDeclare0037(t, f, view)
}

// TestPERPage0002Proxy 代录后的安排变化也需要重新签署，旧确认不再可用。
func TestPERPage0002Proxy(t *testing.T) {
	x, v := formalProxy0036(t)
	x.submitProxy0036(t, v)
	self := x.activateProxy0036(t, v)
	selfProxyConfirm0035(t, v, self, v.selfRead0037(t, self))
	q := arrangeRequest2(t, x, v)
	q["terms"].(object)["amount"] = "7422"
	got := x.reader.call(t, arrangePath2, q, 200)
	require.Equal(t, "SUPPLEMENT", got["stage"])
	// 经办只读核对后重新签送，由本人确认。
	page := x.reader.call(t, verifyPath+"read", object{"purpose": "PROXY", "caseId": got["target"].(object)["caseId"]}, 200)
	require.Contains(t, page["checked"], "arrangement")
	submit := object{"target": page["target"], "submit": true, "requestId": rand.Text(), "checked": page["checked"]}
	receipt := x.reader.call(t, verifyPath+"proxy/save", submit, 200)
	require.Equal(t, "本人未确认", receipt["confirmation"])
	checkRenewedProxy2(t, v, self)
}

// checkRenewedProxy2 两次签送和两次确认各留一份，重试不重复。
func checkRenewedProxy2(t *testing.T, v *intake0035, f *fixture) {
	view := v.selfRead0037(t, f)
	require.Equal(t, "7422.00", view["offer"].(object)["amount"])
	confirm, confirmed := confirmMyEntry(t, f, view)
	require.Equal(t, confirmed["version"], v.selfRead0037(t, f)["version"])
	require.Equal(t, "本人已确认", v.selfProxyStatus0035(t).Label())
	retry := f.call(t, "my-entry/answer", confirm, 200)
	require.Equal(t, confirmed["version"], retry["version"])
	require.Equal(t, "", retry["state"])
	require.Equal(t, 4, v.selfProxyEvents0035(t))
}

// TestPERPage0002Return 送审时拒绝改动，独立退回后仅修改新修订。
func TestPERPage0002Return(t *testing.T) {
	x := startFormal0037(t)
	v := x.fill0037(t, x.register0037(t))
	v.verifyAllEntries37(t)
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	x.reader.call(t, arrangePath2, arrangeRequest2(t, x, v), 409)
	v.view(t, v.checker, sent)
	back := approvalAction(sent, "RETURN")
	back["reason"] = "安排需重新核实"
	approvalConfirm(t, v.checker, back)
	// 历史审批的冻结资料不再改写。
	old := x.db.Client.HcmRevision.GetX(x.ctx, v.d.RevisionID)
	q := arrangeRequest2(t, x, v)
	q["terms"].(object)["amount"] = "7533"
	got := x.reader.call(t, arrangePath2, q, 200)
	require.Equal(t, "SUPPLEMENT", got["stage"])
	require.Equal(t, old.Payload, x.db.Client.HcmRevision.GetX(x.ctx, old.ID).Payload)
}

// TestPERPage0002Company 禁止迁移原单的登记、在办限制与密文用途。
func TestPERPage0002Company(t *testing.T) {
	x := startFormal0037(t)
	v, _ := x.selfOpen0035(t, x.register0037(t))
	q := arrangeRequest2(t, x, v)
	q["terms"].(object)["company"] = "co2"
	before := x.db.Client.HcmPerDocket.GetX(x.ctx, v.d.ID)
	got := x.reader.call(t, arrangePath2, q, 409)
	require.Equal(t, "PER_ENTRY_COMPANY_CHANGE", got["reason"])
	require.Equal(t, "换公司请取消本单后重新发起", got["message"])
	require.Equal(t, before.Version, x.db.Client.HcmPerDocket.GetX(x.ctx, v.d.ID).Version)
}

// TestPERPage0002ChangePost 真实选岗建议可直接用于换岗，个人字段无需重验。
func TestPERPage0002ChangePost(t *testing.T) {
	x := startFormal0037(t)
	importPost59(t, x)
	v := x.fill0037(t, x.register0037(t))
	v.verifyAllEntries37(t)
	body := object{"store": "4001", "company": "co1", "day": x.day, "page": 2, "pageSize": 1}
	out := x.reader.call(t, "enterprise-personnel/drafts/posts", body, 200)
	require.EqualValues(t, 2, out["total"])
	p := out["items"].([]any)[0].(object)
	require.Equal(t, "post2", p["position"])
	require.Equal(t, x.supervisor, p["supervisor"])
	// 岗位变化独立于证件、银行卡等本人字段。
	q := arrangeRequest2(t, x, v)
	q["terms"].(object)["position"] = p["position"]
	q["terms"].(object)["supervisor"] = p["supervisor"]
	got := x.reader.call(t, arrangePath2, q, 200)
	require.Equal(t, "SUPPLEMENT", got["stage"])
	checkRetainedFields2(t, x, v)
}

// checkRetainedFields2 未改变的十项核验全部保留。
func checkRetainedFields2(t *testing.T, x *formal0037, v *intake0035) {
	rows := x.db.Client.HcmPerReview.Query().Where(hcmperreview.RevisionID(v.d.RevisionID), hcmperreview.Kind("FIELD")).AllX(x.ctx)
	require.Len(t, rows, 10)
	for _, r := range rows {
		require.NotEqual(t, "INVALID", r.State)
	}
}

// TestPERPage0002Frozen 已批准、到岗后即使经办人带最新办理版本也不能修改。
func TestPERPage0002Frozen(t *testing.T) {
	x := startFormal0037(t)
	v, ap := x.approve0037(t, x.register0037(t))
	x.reader.call(t, arrangePath2, arrangeRequest2(t, x, v), 409)
	x.arrive0037(t, v, ap)
	x.reader.call(t, arrangePath2, arrangeRequest2(t, x, v), 409)
}
