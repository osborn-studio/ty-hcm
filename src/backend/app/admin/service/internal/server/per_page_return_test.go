// 经办人可查实际退回的逐项原因，员工本人不能看内部审批意见。
package server_test

import (
	"github.com/stretchr/testify/require"
	"testing"
)

// TestPERPage0003Return 按原稿退回后本人和经办人读取同一说明。
func TestPERPage0003Return(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "SELF"})
	f := e.prepareSelf(t)
	e.declareSelf(t, f)
	view := e.verification(t, "PENDING")
	item := readingItem36(t, view, "phone")
	req := itemRequest36(view["target"].(object), "phone", int32(item["generation"].(float64)))
	delete(req, "pass")
	delete(req, "verified")
	req["explanation"] = "请补正手机"
	e.x.reader.call(t, verifyPath+"item/verify", req, 200)
	// 两种身份都只能看到退给本人的说明。
	mine := f.call(t, selfRead0037Path, object{"caseId": e.caseID}, 200)
	require.Equal(t, "请补正手机", mine["reasons"].(object)["phone"])
	page := e.x.reader.call(t, verifyPath+"read", object{"caseId": e.caseID, "purpose": "DETAIL"}, 200)
	require.NotContains(t, page, "recognizedValues")
	require.Equal(t, "请补正手机", page["reasons"].(object)["phone"])
	require.NotEmpty(t, page["progress"])
}
