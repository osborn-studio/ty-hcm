// 跨公司共用现值换版后由同一经办重新签署，旧确认不可继承。
package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPER0036ProxySharedRenew 旧稿已签署后手机号换版，须按新版本逐项重新核实。
func TestPER0036ProxySharedRenew(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: proxyCatalog0036})
	first := x.employ0037(t, formalApplicant0037{})
	x.prepareApplicant0037(t, formalApplicant0037{Company: "co2", Existing: first.PersonID})
	v, self := x.selfOpen0035(t, x.register0037(t))
	view := v.selfRead0037(t, self)
	v.selfPhoto0037(t, self, "ID_BOTH")
	v.selfPhoto0037(t, self, "BANK_CARD")
	v.store.Session = proxyActor0036(t, v.reader)
	v.finalSwitch0036(t, x, object{"kind": "NO_COMPUTER"})
	v.submitShared36(t, view["confirm"])
	// 重认必须按换版后的电话，旧本人确认不可继承。
	selfProxyConfirm0035(t, v, self, v.selfRead0037(t, self))
	sharedSwap0035{x: x, v: v, field: "PHONE", value: "+8613900000008"}.swap(t)
	state := x.reader.call(t, verifyPath+"read", object{"caseId": fmt.Sprint(v.d.CaseID), "purpose": "PROXY"}, 200)
	require.Equal(t, "SUPPLEMENT", state["stage"])
	require.Equal(t, object{"phone": "2"}, state["checked"])
	v.submitShared36(t, state["checked"])
	require.Equal(t, "UNCONFIRMED", v.selfProxyStatus0035(t).Response)
}

// submitShared36 只核对本单指定的只读现值，不允许修改共用字段。
func (v *intake0035) submitShared36(t *testing.T, checked any) {
	t.Helper()
	v.refresh0037(t)
	q := object{"target": v.finalTarget0036(), "requestId": rand.Text(), "submit": true, "checked": checked}
	v.reader.call(t, verifyPath+"proxy/save", q, 200)
	v.refresh0037(t)
	require.Equal(t, "VERIFY", v.d.Stage)
}

// TestPER0036ProxySupplement 新人本人送核后退补手机号，切代录仍只可补这一项。
func TestPER0036ProxySupplement(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: proxyCatalog0036})
	x.prepareApplicant0037(t, formalApplicant0037{})
	v := x.fill0037(t, x.register0037(t))
	req := itemRequest36(itemTarget36(t, v.originals21), "phone", 1)
	delete(req, "pass")
	delete(req, "verified")
	req["explanation"] = "请核对合成电话后补交"
	v.reader.call(t, verifyPath+"item/verify", req, 200)
	v.finalSwitch0036(t, x, object{"kind": "NO_LOGIN"})
	// 非退补项不因切换而开放，补交项可以先暂存再提交。
	other := object{"target": v.finalTarget0036(), "requestId": rand.Text(), "updateMask": []string{"name"}, "values": object{"name": "其他合成名"}}
	v.reader.call(t, verifyPath+"proxy/save", other, 409)
	v.finalSave0036(t, x, map[string]string{"phone": "+8613912345678"}, false)
	v.finalSave0036(t, x, nil, true)
	require.Equal(t, "VERIFY", v.d.Stage)
	require.Equal(t, int32(2), v.reviewGeneration36(t, "phone"))
}
