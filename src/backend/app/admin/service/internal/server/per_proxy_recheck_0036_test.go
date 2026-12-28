// 正式代录核验后，改卡须重核整卡，改手机不应作废证卡的核验。
package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/per"
)

// TestPER0036ProxyRecheck 只改银行再改电话，逐项核验后仍能送审。
func TestPER0036ProxyRecheck(t *testing.T) {
	x, v, a := finalProxySaveFlow0036(t)
	v.verifyAllEntries37(t)
	v.finalSave0036(t, x, map[string]string{"bank.name": "示例银行新城支行", "bank.number": x.person.Card}, true)
	g := v.reviewGeneration36(t, "bank.photo")
	require.Equal(t, int32(2), g)
	itemView36{t: t, v: v, item: "bank.photo", generation: g, asset: a.card, edition: a.cardEdition, explanation: "已重新核对整张卡照"}.run()
	// 持卡人也须重新核验，证件保持原结论。
	for _, field := range []per.PhotoField{per.CardBank, per.CardNumber, per.CardHolder} {
		v.verifyField0037(t, field)
	}
	v.finalSave0036(t, x, map[string]string{"phone": "+8613912345678"}, true)
	req := itemRequest36(itemTarget36(t, v.originals21), "phone", v.reviewGeneration36(t, "phone"))
	req["explanation"] = "已重新电话核实本人"
	x.reader.call(t, verifyPath+"item/verify", req, 200)
	v.readDraft0037(t)
	approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
}

// reviewGeneration36 使用回读授权的当前核验代，不沿用上传版次。
func (v *intake0035) reviewGeneration36(t *testing.T, item string) int32 {
	t.Helper()
	view := v.reader.call(t, verifyPath+"read", object{"caseId": fmt.Sprint(v.d.CaseID)}, 200)
	for _, raw := range view["items"].([]any) {
		row := raw.(map[string]any)
		if row["item"] == item {
			return int32(row["generation"].(float64))
		}
	}
	t.Fatalf("未列出核验项目 %s", item)
	return 0
}

// TestPER0036SavedDispute 仅暂存无关项不能关闭异议，分步更正后仍须本人重新认可。
func TestPER0036SavedDispute(t *testing.T) {
	x, v, _ := finalProxySaveFlow0036(t)
	self := x.activateProxy0036(t, v)
	dispute := v.selfAnswerBody0035(t, selfAnswer0035{Action: "DISPUTE", Fields: []string{"phone"}, Reason: "电话有误"})
	self.call(t, "my-entry/answer", dispute, 200)
	v.finalSave0036(t, x, map[string]string{"name": "另一合成姓名"}, false)
	q := object{"target": v.finalTarget0036(), "requestId": rand.Text(), "submit": true, "correctionReason": "已经核实并更正"}
	x.reader.call(t, verifyPath+"proxy/save", q, 409)
	// 真正改动电话可以和签署分两次提交。
	v.finalSave0036(t, x, map[string]string{"phone": "+8613912345678"}, false)
	q["target"] = v.finalTarget0036()
	x.reader.call(t, verifyPath+"proxy/save", q, 200)
	require.Equal(t, "CORRECTED", v.selfProxyStatus0035(t).Response)
	self.call(t, "my-entry/answer", v.selfAnswerBody0035(t, selfAnswer0035{Action: "CONFIRM"}), 200)
	require.Equal(t, "CONFIRMED", v.selfProxyStatus0035(t).Response)
}

// TestPER0036ProxyArrivalUphold 已批本人报错，核实无误仍须本人重新认可。
func TestPER0036ProxyArrivalUphold(t *testing.T) {
	x, v, _ := finalProxySaveFlow0036(t)
	self := x.activateProxy0036(t, v)
	v.verifyAllEntries37(t)
	v.readDraft0037(t)
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	v.approvalPhoto0036(t, sent)
	approvalConfirm(t, v.checker, approvalAction(sent, "APPROVE"))
	// 核实不改变批准结果，也不能替本人认可。
	self.call(t, "my-entry/answer", v.selfAnswerBody0035(t, selfAnswer0035{Action: "DISPUTE", Fields: []string{"phone"}, Reason: "电话请再核对"}), 200)
	v.refresh0037(t)
	q := object{"target": v.finalTarget0036(), "requestId": rand.Text(), "reason": "已与本人核对无误"}
	x.reader.call(t, verifyPath+"dispute/resolve", q, 200)
	require.Equal(t, "UPHELD", v.selfProxyStatus0035(t).Response)
	self.call(t, "my-entry/answer", v.selfAnswerBody0035(t, selfAnswer0035{Action: "CONFIRM"}), 200)
	require.True(t, v.selfProxyStatus0035(t).Ready())
	v.refresh0037(t)
	require.Equal(t, "ARRIVAL", v.d.Stage)
}
