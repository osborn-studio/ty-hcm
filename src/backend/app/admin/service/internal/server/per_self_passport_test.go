// 没有居民身份证的人用护照或其他证件，交资料页就能提交。
package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPERSelfPassport 验收条款 P47：用护照时传资料页可以提交，由 HR 对照原件人工核对。
func TestPERSelfPassport(t *testing.T) {
	x := startFormal0037(t)
	x.prepareApplicant0037(t, formalApplicant0037{})
	v, f := x.selfOpen0035(t, x.register0037(t))
	values := x.person.details0037()
	// 遮住的号码和不认识的证件类型照旧拒绝。
	for _, bad := range [][2]string{{"PASSPORT", "X0000***1"}, {"LIBRARY_CARD", "X00000001"}} {
		body := v.selfBody0037(t, map[string]string{"identity.kind": bad[0], "identity.number": bad[1]})
		require.Contains(t, f.call(t, "my-entry/save", body, 400)["message"], "证件类型")
	}
	values["identity.kind"], values["identity.number"] = "PASSPORT", "X00000001"
	f.call(t, "my-entry/save", v.selfBody0037(t, values), 200)
	// 只差资料页时不能提交，传了就可以。
	v.selfPhoto0037(t, f, "BANK_CARD")
	v.missing0035(t, f, "identity.photo")
	v.selfPhoto0037(t, f, "ID_INFO")
	body := v.selfBody0037(t, nil)
	body["truth"] = true
	require.Equal(t, "VERIFY", f.call(t, "my-entry/declare", body, 200)["stage"])
}
