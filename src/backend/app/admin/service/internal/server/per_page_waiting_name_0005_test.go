// 待填写原单只允许按当前姓名查看权限检索。
package server_test

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	doc "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"testing"
)

// TestPERPage0005WaitingName 员工还未填写时，按经办人发起时的姓名匹配。
func TestPERPage0005WaitingName(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	in := issueBody34(x, "")
	delete(in, "registration")
	x.reader.call(t, issuePath, in, 200)
	row := pageList1(t, x.reader, "entries", object{"tab": "等员工"})
	require.Equal(t, x.person.Name, row["employeeName"])
	require.Equal(t, row["caseId"], pageList1(t, x.reader, "entries", object{"keyword": x.person.Name})["caseId"])
	// 未获权的人无法从展示或关键词计数探知姓名。
	require.Empty(t, x.checker.call(t, pageEntries1, object{}, 200)["items"])
	require.Equal(t, "0", x.checker.call(t, pageEntries1, object{"keyword": x.person.Name}, 200)["total"])
	x.noPageName(t)
}

// noPageName 直接核对字段权限关闭时，即使原单在查询范围内也不能补姓名。
func (x *formal0037) noPageName(t *testing.T) {
	tx, err := x.db.Client.Tx(x.ctx)
	require.NoError(t, err)
	// 回读仅核权限，回滚失败时不能认定测试事务已隔离。
	defer func() { require.NoError(t, tx.Rollback()) }()
	d := tx.HcmPerDocket.Query().Where(doc.Kind("ENTRY")).OnlyX(x.ctx)
	read := &data.PageRead{Doc: d, Name: false}
	require.NoError(t, (data.SecretRepo{}).PageEntries(x.ctx, tx, []*data.PageRead{read}))
	require.Empty(t, read.Employee)
}

// TestPERPage0005WaitingBatch 同批两张原单按新账号发单时的姓名分别定位。
func TestPERPage0005WaitingBatch(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: formalIntake57})
	importPost59(t, x)
	sheet := hireFile57(t, x)
	sheet[0].Rows[1][5], sheet[0].Rows[2][5] = "post2", "post2"
	q := uploadIntake57(t, x, sheet)
	q["snapshot"] = x.reader.call(t, intakePath57+"preview", q, 200)["snapshot"]
	require.Len(t, intakeCases58(t, x.reader.call(t, intakePath57+"confirm", q, 200)), 2)
	// 姓名过滤应当只返回对应的原单。
	for _, name := range []string{"合成甲", "合成乙"} {
		row := pageList1(t, x.reader, "entries", object{"tab": "等员工", "keyword": name})
		require.Equal(t, name, row["employeeName"])
	}
}
