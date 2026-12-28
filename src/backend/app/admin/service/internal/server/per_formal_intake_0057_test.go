// 真实下载预发登记号，切换后只用正式模板和持有本次选账的经办人办理。
package server_test

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/perfile"
	"strings"
	"testing"
)

// intakePath57 对应新版预检与确认，不恢复旧导入入口。
const intakePath57 = "enterprise-personnel-intake/"

// formalIntake57 在同一份导入授权中具备全部新人模板列的读写用途。
func formalIntake57(items []object) []object {
	items = importCatalog(items)
	fields := items[len(items)-2]["profile"].(object)["fields"].(object)
	for _, field := range []string{"name", "company", "store", "position", "relation", "payGroup", "salary", "date", "exemptReason"} {
		fields[field] = []string{"read", "write"}
	}
	return items
}

// issueTemplate57 配置人员按核准的实际表头签认，不手插登记号。
func issueTemplate57(t *testing.T, x *formal0037) []perfile.Sheet {
	t.Helper()
	perDirect(t, x.fixture, x.maker.User.UserID, "import")
	perDirect(t, x.fixture, x.maker.User.UserID, "import_download")
	raw, err := perfile.HireLayout.Template([]string{"1"})
	require.NoError(t, err)
	sheet, err := perfile.ReadWorkbook(raw)
	require.NoError(t, err)
	x.publish0037(t, "TEMPLATE", "ENTRY", object{"columns": sheet[0].Rows[0], "checkVersion": 1, "signature": strings.Repeat("b", 64)})
	// 同号重送必须只分配两条登记。
	q := object{"objectId": "a", "requestId": rand.Text(), "templateKey": "rule-ENTRY", "count": 2}
	out := x.reader.call(t, intakePath57+"template", q, 200)
	require.Equal(t, out, x.reader.call(t, intakePath57+"template", q, 200))
	require.Equal(t, 2, x.db.Client.HcmPerRegistration.Query().CountX(x.ctx))
	return readIntake57(t, out)
}

// readIntake57 解析实际下载文件。
func readIntake57(t *testing.T, out object) []perfile.Sheet {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(out["content"].(string))
	require.NoError(t, err)
	sheets, err := perfile.ReadWorkbook(raw)
	require.NoError(t, err)
	return sheets
}

// hireFile57 只用模板预发号，空账号在确认时创建。
func hireFile57(t *testing.T, x *formal0037) []perfile.Sheet {
	t.Helper()
	sheet := issueTemplate57(t, x)
	require.Len(t, sheet[0].Rows, 3)
	rows := sheet[0].Rows
	require.NotEmpty(t, rows[1][0])
	require.NotEqual(t, rows[1][0], rows[2][0])
	for i, name := range []string{"合成甲", "合成乙"} {
		rows[i+1] = []string{rows[i+1][0], name, "", "co1", "4001", "post1", "全职", "pay2", "6250.00", x.day, "", "是", "是", ""}
	}
	return sheet
}

// uploadIntake57 同一原件和分块重复发送不另开新批。
func uploadIntake57(t *testing.T, x *formal0037, sheet []perfile.Sheet) object {
	t.Helper()
	raw, err := perfile.Workbook(sheet)
	require.NoError(t, err)
	sum := fmt.Sprintf("%x", sha256.Sum256(raw))
	q := object{"objectId": "a", "requestId": rand.Text(), "templateKey": "rule-ENTRY", "size": fmt.Sprint(len(raw)), "digest": sum}
	first := x.reader.call(t, intakePath57+"begin", q, 200)
	require.Equal(t, first, x.reader.call(t, intakePath57+"begin", q, 200))
	part := object{"objectId": "a", "requestId": q["requestId"], "ordinal": 1, "digest": sum, "content": base64.StdEncoding.EncodeToString(raw)}
	x.reader.call(t, intakePath57+"part", part, 200)
	x.reader.call(t, intakePath57+"part", part, 200)
	return object{"objectId": "a", "requestId": q["requestId"]}
}

// TestPER0057FormalIntake 真实错误清单定位每个错误行，并给出改法，不抄出原值。
func TestPER0057FormalIntake(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: formalIntake57})
	sheet := hireFile57(t, x)
	sheet[0].Rows[1][8] = ""
	sheet[0].Rows[2][9] = "2026-02-30"
	q := uploadIntake57(t, x, sheet)
	out := x.reader.call(t, intakePath57+"preview", q, 200)
	require.NotEmpty(t, out["snapshot"])
	report := readIntake57(t, out)[0].Rows
	require.GreaterOrEqual(t, len(report), 3)
	// 行、列都按用户在原件看到的位置。
	locations := map[string]string{}
	for _, r := range report[1:] {
		require.Len(t, r, 4)
		require.NotEmpty(t, r[3])
		locations[r[0]+"/"+r[1]] = r[3]
	}
	require.Contains(t, locations, "2/9")
	require.Contains(t, locations, "3/10")
	require.NotContains(t, fmt.Sprint(report), "合成")
	require.Zero(t, x.db.Client.HcmPerEmployment.Query().CountX(x.ctx))
}
