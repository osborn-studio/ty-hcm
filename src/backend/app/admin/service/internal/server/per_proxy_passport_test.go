// 没有居民身份证、又不方便自己填的人，由 HR 代录护照。
package server_test

import (
	"crypto/rand"
	"maps"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPERProxyPassport 验收条款 P47：代录和本人填写用同一份证件规则，护照交资料页就能提交。
func TestPERProxyPassport(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "PROXY", proxyKind: "OTHER", proxyDetail: "本人不便操作"})
	// 每次代录都用当前页面的版本。
	save := func(values map[string]string, want int) object {
		q := object{"target": e.proxyTarget(t), "values": values, "updateMask": slices.Sorted(maps.Keys(values)), "requestId": rand.Text()}
		return e.x.reader.call(t, verifyPath+"proxy/save", q, want)
	}
	// 遮住的号码和不认识的证件类型照旧拒绝。
	for _, bad := range [][2]string{{"PASSPORT", "X0000***1"}, {"LIBRARY_CARD", "X00000001"}} {
		require.Contains(t, save(map[string]string{"identity.kind": bad[0], "identity.number": bad[1]}, 400)["message"], "证件类型")
	}
	values := e.x.person.details0037()
	values["identity.kind"], values["identity.number"] = "PASSPORT", "X00000001"
	save(values, 200)
	for _, kind := range []string{"ID_INFO", "BANK_CARD"} {
		e.proxyPhoto(t, kind)
	}
	signed := object{"target": e.proxyTarget(t), "submit": true, "requestId": rand.Text()}
	e.x.reader.call(t, verifyPath+"proxy/save", signed, 200)
	// 提交后等本人认可，原件是资料页。
	page := e.x.reader.call(t, verifyPath+"read", object{"caseId": e.caseID, "purpose": "VERIFY"}, 200)
	require.Equal(t, "PASSPORT", page["values"].(object)["identity.kind"])
	require.Len(t, page["originals"], 2)
	require.Equal(t, "ID_INFO", page["originals"].([]any)[0].(object)["category"])
}
