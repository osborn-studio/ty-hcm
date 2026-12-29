// 发起页复用已核准的经办资料列。
package server_test

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
)

// TestPERPage0005Editable 草稿、岗位和发单均按所选门店的核准版本办理。
func TestPERPage0005Editable(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	q := pageDraftInput()
	got := x.reader.call(t, pageDraftPath+"create", q, 200)
	require.Contains(t, got["editable"], "amount")
	matrix := per.InitialFieldMatrix()
	matrix["handle"]["salary"] = "read"
	matrix["handle"]["payGroup"] = "none"
	(matrixRecord12{4001, "INDEPENDENT", matrix}).save(t, x.approvalEnv)
	// 重新读页后，字段与同店选岗一致。
	read := x.reader.call(t, pageDraftPath+"read", object{"target": got["target"]}, 200)
	post := x.reader.call(t, "enterprise-personnel/drafts/posts", object{"company": "co1", "store": "4001", "day": x.day}, 200)
	require.Equal(t, read["editable"], post["editable"])
	require.NotContains(t, read["editable"], "amount")
	require.NotContains(t, read["editable"], "payGroup")
	issue := issueBody34(x, "")
	delete(issue, "registration")
	require.NotContains(t, x.reader.call(t, issuePath, issue, 403), "registration")
}
