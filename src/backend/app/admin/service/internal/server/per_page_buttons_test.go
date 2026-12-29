// 实际操作仅从当前岗位匹配的动作授权投影。
package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPERPage0003Buttons 只单独授权晋级，不得将调薪与其他动作一并放行。
func TestPERPage0003Buttons(t *testing.T) {
	extend := func(rows []object) []object {
		fields := object{"employmentNo": []string{"read"}, "effectiveOn": []string{"read"}, "term": []string{"write"}}
		profile := object{"fields": fields, "states": []string{"DRAFT"}, "flow": "submit", "node": "submit"}
		rows = append(rows, object{"id": "per.promote", "resource": "personnel", "action": "promote", "name": "晋级", "objects": rows[0]["objects"], "profile": profile})
		return dailyCatalog61(rows)
	}
	x := startFormalWith0037(t, formalOptions0037{Extend: extend})
	openFirst60(t, x)
	perDirect(t, x.fixture, x.maker.User.UserID, "handle")
	perDirect(t, x.fixture, x.maker.User.UserID, "promote")
	// 使用同一次受权名册签出的详情键。
	page := checkDaily61(t, x, "ACTIVE", 1)
	row := page["items"].([]any)[0].(object)
	q := object{"day": x.day, "tab": "ACTIVE", "snapshot": page["snapshot"], "key": row["key"]}
	detail := x.reader.call(t, dailyPath61+"detail", q, 200)
	require.Equal(t, []any{"promote"}, detail["items"].([]any)[0].(object)["actions"])
}

// TestPERPage0003Brief 仅看办理详情不打开核验项、原件、读数或填写资料。
func TestPERPage0003Brief(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "SELF"})
	f := e.prepareSelf(t)
	e.declareSelf(t, f)
	page := e.x.reader.call(t, verifyPath+"read", object{"caseId": e.caseID, "purpose": "DETAIL"}, 200)
	for _, k := range []string{"items", "originals", "recognizedValues", "values"} {
		require.Empty(t, page[k])
	}
	require.NotEmpty(t, page["progress"])
}
