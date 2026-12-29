// 代录和本人只按本单当前权限查看资料。
package server_test

import (
	"github.com/stretchr/testify/require"
	"testing"
)

// TestPERPage0005Proxy 代录未填项、说明、材料和取件留痕一并验证。
func TestPERPage0005Proxy(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "PROXY", proxyKind: "OTHER", proxyDetail: "本人不便操作"})
	q := object{"caseId": e.caseID, "purpose": "PROXY"}
	page := e.x.reader.call(t, verifyPath+"read", q, 200)
	require.Contains(t, page["editable"], "phone")
	require.Empty(t, page["values"])
	require.Contains(t, page["categories"], "BANK_CARD")
	require.Equal(t, "OTHER", page["proxyReason"])
	require.Equal(t, "本人不便操作", page["proxyDetail"])
	// 无权者不能读取本单说明和原件定位。
	require.NotContains(t, e.x.checker.call(t, verifyPath+"read", q, 403), "proxyDetail")
	e2eProxyFill(t, &e)
	page = e.x.reader.call(t, verifyPath+"read", q, 200)
	e.matchOriginals(t, page)
	require.NotContains(t, page, "recognizedValues")
	require.NotEmpty(t, page["hints"])
	e.checkOriginal(t, "bank.number", object{})
}
