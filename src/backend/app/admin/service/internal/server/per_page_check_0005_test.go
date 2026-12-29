// 核验页按同版逐项校验，一次退回全部补交项。
package server_test

import (
	"crypto/rand"
	"github.com/stretchr/testify/require"
	"testing"
)

// TestPERPage0005MultiReturn 任一项不合格时整批回滚。
func TestPERPage0005MultiReturn(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "SELF"})
	f := e.prepareSelf(t)
	e.declareSelf(t, f)
	page := e.verification(t, "PENDING")
	require.Equal(t, true, readingItem36(t, page, "phone")["canReturn"])
	require.Equal(t, true, readingItem36(t, page, "identity.number")["canReturn"])
	phone := object{"item": "phone", "generation": readingItem36(t, page, "phone")["generation"], "explanation": "请确认号码"}
	number := object{"item": "identity.number", "generation": readingItem36(t, page, "identity.number")["generation"]}
	e.checkOriginal(t, "identity.number", number)
	q := object{"target": page["target"], "requestId": rand.Text(), "returns": []any{phone, number}}
	e.x.reader.call(t, verifyPath+"item/verify", q, 400)
	require.Equal(t, page["target"], e.verification(t, "PENDING")["target"])
	// 补齐说明后本人一次收到两项。
	number["explanation"] = "核实证件号码"
	out := e.x.reader.call(t, verifyPath+"item/verify", q, 200)
	require.Equal(t, "SUPPLEMENT", out["stage"])
	v := e.selfView(t, f)
	require.ElementsMatch(t, []any{"phone", "identity.number"}, v["allowed"])
	require.Equal(t, object{"phone": "请确认号码", "identity.number": "核实证件号码"}, v["reasons"])
}
