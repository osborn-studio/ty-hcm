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
	selfProxyConfirm0035(t, v, self)
	sharedSwap0035{x: x, v: v, field: "PHONE", value: "+8613900000008"}.swap(t)
	state := x.reader.call(t, verifyPath+"read", object{"caseId": fmt.Sprint(v.d.CaseID)}, 200)
	require.Equal(t, "SUPPLEMENT", state["stage"])
	v.submitShared36(t, object{"phone": "2"})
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
