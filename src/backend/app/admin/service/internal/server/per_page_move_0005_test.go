// 员工异动的经办和审批资格分别通过真实接口验证。
package server_test

import (
	"fmt"
	"github.com/stretchr/testify/require"
	"testing"
)

// TestPERPage0005MoveDraft 异动草稿从原工作打开，无权处理人不得查看。
func TestPERPage0005MoveDraft(t *testing.T) {
	extend := func(rows []object) []object { return dailyCatalog61(moveCatalog7(rows)) }
	a := beginMoveWithCatalog45(t, formalApplicant0037{Name: "合成兼岗经办"}, extend)
	// 观察次日须有当日仍生效的名册经办授权。
	a.grant7(t, a.reader, "handle", "a")
	a.post7(t, 4001, true)
	a.assignment7(t, false)
	a.advance7(t, 1)
	in := a.partInput7(true)
	a.reader.call(t, postChange45, in, 200)
	// 草稿未送审，允许原经办删除。
	row := pageList1(t, a.reader, "moves", object{})
	require.Contains(t, row["actions"], "DELETE")
	q := revisionBody(row)
	a.checker.call(t, comparePath, q, 403)
	// 草稿定位不能复用审批人的读权。
	out := a.reader.call(t, comparePath, q, 200)
	require.Equal(t, a.date7(1), out["day"])
	draft := out["draft"].(object)["assignment"].(object)
	require.Equal(t, in["effectiveOn"], draft["effectiveOn"])
	require.Equal(t, in["positionKey"], draft["positionKey"])
	require.Equal(t, in["fte"], draft["fte"])
	require.NotNil(t, out["employee"])
	require.Equal(t, in["employmentNo"], out["employee"].(object)["employmentNo"])
}

// TestPERPage0005MoveEntry 按工作返回选岗与发起动作需要的版本、门店对象和岗位编号。
func TestPERPage0005MoveEntry(t *testing.T) {
	extend := func(rows []object) []object { return dailyCatalog61(moveCatalog7(rows)) }
	a := beginMoveWithCatalog45(t, formalApplicant0037{Name: "合成异动经办"}, extend)
	a.post7(t, 4001, true)
	a.assignment7(t, false)
	perDirect(t, a.fixture, a.maker.User.UserID, "handle")
	_, row := detailRow5(t, a.formal0037, "合成异动经办")
	require.Equal(t, fmt.Sprint(a.job.Version), row["employmentVersion"])
	require.Equal(t, "a", row["actionObjects"].(object)["secondment"])
	require.NotEmpty(t, row["posts"].([]any)[0].(object)["segmentNo"])
	// 选岗与审批卡住查询均只能返回有权门店。
	out := a.reader.call(t, "enterprise-personnel/drafts/posts", object{"scopesOnly": true, "day": a.day}, 200)
	require.Equal(t, "a", out["scopeObjects"].(object)["4001"])
	page := a.reader.call(t, "enterprise-personnel/moves/list", object{"tab": "审批卡住"}, 200)
	require.Equal(t, "0", page["counts"].(object)["审批卡住"])
}

// TestPERPage0005ExitDraft 离职复用原单经办入口，审批人无权读取未提交的说明。
func TestPERPage0005ExitDraft(t *testing.T) {
	a := pageExitEnv(t)
	in := a.issueInput50(t)
	row := a.reader.call(t, issuePath50, in, 200)
	q := revisionBody(row)
	a.checker.call(t, comparePath, q, 403)
	out := a.reader.call(t, comparePath, q, 200)
	exit := out["draft"].(object)["exit"].(object)
	require.Equal(t, in["reason"], exit["reason"])
	require.Equal(t, in["explanation"], exit["explanation"])
	require.Equal(t, in["lastDay"], exit["lastDay"])
	// 未授权花名册时只返回经办草稿。
	require.NotContains(t, out, "employee")
}

// TestPERPage0005PartAmount 新兼岗未填写份额时，原单固定一份，重开仍为同一数量。
func TestPERPage0005PartAmount(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{Name: "合成兼岗默认值"})
	a.post7(t, 4001, true)
	a.assignment7(t, false)
	a.advance7(t, 1)
	in := a.partInput7(true)
	delete(in, "fte")
	a.reader.call(t, postChange45, in, 200)
	row := pageList1(t, a.reader, "moves", object{})
	out := a.reader.call(t, comparePath, revisionBody(row), 200)
	require.Equal(t, "1", out["draft"].(object)["assignment"].(object)["fte"])
}
