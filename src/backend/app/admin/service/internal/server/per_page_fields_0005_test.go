// 资料设置、负责人资格及历史在同一隔离企业核验。
package server_test

import (
	"crypto/rand"
	"github.com/stretchr/testify/require"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// TestPERPage0005Stewards 管理员只能看到可指派人，撤销记录保留原成员。
func TestPERPage0005Stewards(t *testing.T) {
	l := newFieldLab13(t)
	l.nameMember5(t, l.admin, "指定人")
	l.nameMember5(t, l.ids[0], "负责人甲")
	path := fieldsPath13 + "stewards/read"
	scope := object{"companyKey": "A"}
	l.reader.call(t, path, scope, 403)
	saved := l.appoint13(t)
	// 一次整组申请同时包含指定和取消，记录只列差异。
	next := object{"companyKey": "A", "memberIds": []uint32{l.third, l.ids[1]}, "reason": "合成更换", "requestKey": rand.Text(), "updateMask": "memberIds", "expectedVersion": saved["version"]}
	l.call(t, fieldsPath13+"stewards/set", next, 200)
	out := l.call(t, path, scope, 200)
	require.Len(t, out["current"], 2)
	require.Len(t, out["candidates"], 1)
	candidate := out["candidates"].([]any)[0].(object)
	require.Equal(t, float64(l.ids[0]), candidate["memberId"])
	require.Equal(t, "负责人甲", candidate["name"])
	require.Equal(t, "一店", candidate["store"])
	checkStewardHistory5(t, out, l)
}

// nameMember5 明确指定合成账号实名和归属组织。
func (l *fieldLab13) nameMember5(t *testing.T, id uint32, name string) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), l.db.Client
	m := db.Membership.UpdateOneID(id).SetOrgUnitID(4001).SaveX(ctx)
	db.User.UpdateOneID(*m.UserID).SetRealname(name).ExecX(ctx)
}

// checkStewardHistory5 指定和取消都以同一家公司及真实操作者留痕。
func checkStewardHistory5(t *testing.T, out object, l *fieldLab13) {
	t.Helper()
	require.Len(t, out["history"], 2)
	row := out["history"].([]any)[0].(object)
	require.Equal(t, "合成更换", row["reason"])
	require.Equal(t, "指定人", row["actorName"])
	require.Equal(t, "A", row["companyKey"])
	require.Equal(t, float64(l.admin), row["actorId"])
	require.NotEmpty(t, row["changedAt"])
	require.Equal(t, "负责人甲", row["removed"].([]any)[0].(object)["name"])
	require.Equal(t, float64(l.third), row["added"].([]any)[0].(object)["memberId"])
}

// TestPERPage0005Matrix 只有现任负责人看得到自己获准的公司，禁改格说明与保存判定一致。
func TestPERPage0005Matrix(t *testing.T) {
	l := newFieldLab13(t)
	l.nameMember5(t, l.ids[0], "负责人甲")
	l.appoint13(t)
	path := fieldsPath13 + "read"
	q := object{"catalogOnly": true}
	l.call(t, path, q, 403)
	catalog := l.reader.call(t, path, q, 200)
	require.Len(t, catalog["companies"], 1)
	company := catalog["companies"].([]any)[0].(object)
	require.Equal(t, "A", company["companyKey"])
	require.NotEmpty(t, company["name"])
	require.Contains(t, company["stores"], object{"orgId": float64(4001), "name": "一店"})
	// 从目录进入真实公司，再校验保存后的修改人。
	scope := object{"companyKey": "A"}
	checkCells5(t, l.reader.call(t, path, scope, 200))
	l.initMatrix13(t)
	page := l.reader.call(t, fieldsPath13+"history", object{"scope": scope}, 200)
	require.Equal(t, "负责人甲", page["items"].([]any)[0].(object)["memberName"])
}

// checkCells5 对比下限、可选只读和禁止配置三类格子。
func checkCells5(t *testing.T, out object) {
	t.Helper()
	items := map[string]object{}
	for _, v := range out["permissions"].([]any) {
		row := v.(object)
		items[row["duty"].(string)+"."+row["field"].(string)] = row
	}
	require.Len(t, items, 5*len(matrixCells13(out, "handle")))
	require.Contains(t, items["handle.identity.photo"]["reason"], "核验中 0 张")
	require.Equal(t, "本人必填、上传或确认权限不能关闭", items["selfView.name"]["reason"])
	require.Equal(t, false, items["selfView.name"]["editable"])
	require.Equal(t, true, items["storeView.salary"]["editable"])
	require.Equal(t, []any{"none", "read"}, items["storeView.salary"]["allowed"])
	require.Equal(t, "该职责不能查看此资料", items["selfView.payGroup"]["reason"])
}
