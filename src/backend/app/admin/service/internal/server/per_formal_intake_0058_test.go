// 新版导入的续办、过期、换序、旧模板、错行修复与跨批重传均从正式 HTTP 入口走完。
package server_test

import (
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/perfile"
)

// expiry58 是部分确认断点及前后计数快照。
type expiry58 struct {
	x                  *formal0037
	q                  object
	keys               []string
	firstCase          any
	users, entryAccess int
}

// expirySetup58 建两行名单、只确认第一组，保留原快照与前后计数。
func expirySetup58(t *testing.T, valid time.Duration) expiry58 {
	x := startFormalWith0037(t, formalOptions0037{Extend: formalIntake57})
	// 规则发布暂用内部双签命令，业务确认仍从 HTTP 入口走完。
	sheet := hireSheet58(publishIntake58(t, x, 2, valid), x)
	db, ctx := x.db.Client, x.ctx
	out := expiry58{x: x, users: db.User.Query().CountX(ctx), entryAccess: db.HcmPerEntryAccess.Query().CountX(ctx)}
	q, p := preview58(t, x, sheet)
	out.q, out.keys = q, intakeKeys58(t, p)
	out.q["keys"] = out.keys[:1]
	first := x.reader.call(t, intakePath57+"confirm", out.q, 200)
	out.firstCase = intakeLine58(t, first, out.keys[0])["caseId"]
	require.NotEmpty(t, out.firstCase)
	// 首人已开户且回执可回读，后续步骤只核唯一性。
	assertCounts58(t, x, out.users+1, out.entryAccess+1)
	return out
}

// assertCounts58 核对开户与本人填写资格没有多开。
func assertCounts58(t *testing.T, x *formal0037, users, access int) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	require.Equal(t, users, db.User.Query().CountX(ctx))
	require.Equal(t, access, db.HcmPerEntryAccess.Query().CountX(ctx))
}

// assertAcceptedFirst58 重验首组只回原回执，不得换单。
func assertAcceptedFirst58(t *testing.T, out object, keys []string, firstCase any) {
	t.Helper()
	line := intakeLine58(t, out, keys[0])
	require.Equal(t, "ACCEPTED", line["state"])
	require.Equal(t, firstCase, line["caseId"])
}

// TestPER0058FormalExpiry 部分确认后办理资格到期，恢复重验只补剩余登记且原回执不变。
func TestPER0058FormalExpiry(t *testing.T) {
	setup := expirySetup58(t, 5*time.Minute)
	// 资格到期后同一请求被拒绝，不重复开户。
	setup.x.offset.Store(int64(15 * time.Minute))
	setup.x.reader.call(t, intakePath57+"confirm", setup.q, 403)
	assertCounts58(t, setup.x, setup.users+1, setup.entryAccess+1)
	// 资格恢复后重验原回执，只补第二人。
	setup.x.offset.Store(0)
	delete(setup.q, "keys")
	again := setup.x.reader.call(t, intakePath57+"confirm", setup.q, 200)
	assertAcceptedFirst58(t, again, setup.keys, setup.firstCase)
	require.NotEqual(t, setup.firstCase, intakeLine58(t, again, setup.keys[1])["caseId"])
	assertCounts58(t, setup.x, setup.users+2, setup.entryAccess+2)
}

// TestPER0058FormalUploadExpiry 首传绝对到期后再次确认被拒，恢复后断点续办不重复开户。
func TestPER0058FormalUploadExpiry(t *testing.T) {
	setup := expirySetup58(t, 48*time.Hour)
	// 超过首传 24 小时截止后先回原回执，未收新人不得再办。
	setup.x.offset.Store(int64(25 * time.Hour))
	delete(setup.q, "keys")
	expired := setup.x.reader.call(t, intakePath57+"confirm", setup.q, 200)
	assertAcceptedFirst58(t, expired, setup.keys, setup.firstCase)
	require.Equal(t, "FAILED", intakeLine58(t, expired, setup.keys[1])["state"])
	assertCounts58(t, setup.x, setup.users+1, setup.entryAccess+1)
	// 回到有效办理时刻，按原快照续办只补第二人。
	setup.x.offset.Store(0)
	again := setup.x.reader.call(t, intakePath57+"confirm", setup.q, 200)
	assertAcceptedFirst58(t, again, setup.keys, setup.firstCase)
	require.NotEqual(t, setup.firstCase, intakeLine58(t, again, setup.keys[1])["caseId"])
	assertCounts58(t, setup.x, setup.users+2, setup.entryAccess+2)
}

// TestPER0058FormalReorder 换行序重传仍按原登记定位回执，不重复开户。
func TestPER0058FormalReorder(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: formalIntake57})
	sheet := hireSheet58(publishIntake58(t, x, 2, 0), x)
	db, ctx := x.db.Client, x.ctx
	beforeUsers, beforeAccess := db.User.Query().CountX(ctx), db.HcmPerEntryAccess.Query().CountX(ctx)
	q, p := preview58(t, x, sheet)
	keys := intakeKeys58(t, p)
	first := x.reader.call(t, intakePath57+"confirm", q, 200)
	cases := intakeCases58(t, first)
	require.Len(t, cases, 2)
	// 同一内容只换物理行序，重新上传后逐人回读原单号。
	swapped := swapRows58(sheet)
	q2, _ := preview58(t, x, swapped)
	again := x.reader.call(t, intakePath57+"confirm", q2, 200)
	require.Equal(t, cases, intakeCases58(t, again))
	require.Equal(t, beforeUsers+2, db.User.Query().CountX(ctx))
	require.Equal(t, beforeAccess+2, db.HcmPerEntryAccess.Query().CountX(ctx))
	require.Len(t, keys, 2)
}

// TestPER0058FormalRetransmit 同内容跨批重传只回原回执，不新建账号或代办记录。
func TestPER0058FormalRetransmit(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: formalIntake57})
	sheet := hireSheet58(publishIntake58(t, x, 2, 0), x)
	db, ctx := x.db.Client, x.ctx
	beforeUsers, beforeAccess := db.User.Query().CountX(ctx), db.HcmPerEntryAccess.Query().CountX(ctx)
	q, _ := preview58(t, x, sheet)
	first := x.reader.call(t, intakePath57+"confirm", q, 200)
	cases := intakeCases58(t, first)
	// 同原件另起批次重传，新的 begin 仍继承原首传截止并回读原单。
	q2, _ := preview58(t, x, sheet)
	again := x.reader.call(t, intakePath57+"confirm", q2, 200)
	require.Equal(t, cases, intakeCases58(t, again))
	require.Equal(t, beforeUsers+2, db.User.Query().CountX(ctx))
	require.Equal(t, beforeAccess+2, db.HcmPerEntryAccess.Query().CountX(ctx))
}

// TestPER0058FormalOldTemplate 未签认模板键和旧列模板都不能进入受理或开户。
func TestPER0058FormalOldTemplate(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: formalIntake57})
	sheet := hireSheet58(publishIntake58(t, x, 2, 0), x)
	db, ctx := x.db.Client, x.ctx
	beforeUsers, beforeAccess := db.User.Query().CountX(ctx), db.HcmPerEntryAccess.Query().CountX(ctx)
	// 未签认的旧模板键在 begin 声明即拒绝。
	raw, err := perfile.Workbook(sheet)
	require.NoError(t, err)
	q := object{"objectId": "a", "requestId": rand.Text(), "templateKey": "old-ENTRY", "size": fmt.Sprint(len(raw)), "digest": fmt.Sprintf("%x", sha256.Sum256(raw))}
	x.reader.call(t, intakePath57+"begin", q, 404)
	// 当前模板键下旧列顺序在预检被拒并给出受控报告。
	old := swapHeader58(sheet)
	_, p2 := preview58Allow(t, x, old)
	require.Equal(t, "FAILED", p2["state"])
	require.NotEmpty(t, p2["content"])
	require.Equal(t, beforeUsers, db.User.Query().CountX(ctx))
	require.Equal(t, beforeAccess, db.HcmPerEntryAccess.Query().CountX(ctx))
}

// repair58 是错行待办和已办第一组的前置状态。
type repair58 struct {
	x                  *formal0037
	sheet              []perfile.Sheet
	q, p               object
	keys               []string
	firstCase          any
	users, entryAccess int
}

// repairSetup58 让第二行工资留空并只先办合格第一组。
func repairSetup58(t *testing.T) repair58 {
	x := startFormalWith0037(t, formalOptions0037{Extend: formalIntake57})
	sheet := hireSheet58(publishIntake58(t, x, 2, 0), x)
	db, ctx := x.db.Client, x.ctx
	out := repair58{x: x, sheet: sheet, users: db.User.Query().CountX(ctx), entryAccess: db.HcmPerEntryAccess.Query().CountX(ctx)}
	// 第二行工资留空，预检只标该组失败。
	sheet[0].Rows[2][8] = ""
	out.q, out.p = preview58(t, x, sheet)
	out.keys = intakeKeys58(t, out.p)
	require.Equal(t, "FAILED", intakeLine58(t, out.p, out.keys[1])["state"])
	out.q["keys"] = out.keys[:1]
	first := x.reader.call(t, intakePath57+"confirm", out.q, 200)
	out.firstCase = intakeLine58(t, first, out.keys[0])["caseId"]
	require.NotEmpty(t, out.firstCase)
	return out
}

// TestPER0058FormalRepair 错行只阻断本人，修复后重传只补该组并保留已收回执。
func TestPER0058FormalRepair(t *testing.T) {
	setup := repairSetup58(t)
	// 修正错行后重传，第一人回原回执，第二人只办一次。
	fixed := cloneSheets58(setup.sheet)
	fixed[0].Rows[2][8] = "6250.00"
	q2, p2 := preview58(t, setup.x, fixed)
	require.Equal(t, "ELIGIBLE", intakeLine58(t, p2, setup.keys[1])["state"])
	again := setup.x.reader.call(t, intakePath57+"confirm", q2, 200)
	assertAcceptedFirst58(t, again, setup.keys, setup.firstCase)
	require.NotEqual(t, setup.firstCase, intakeLine58(t, again, setup.keys[1])["caseId"])
	require.Equal(t, setup.users+2, setup.x.db.Client.User.Query().CountX(setup.x.ctx))
	require.Equal(t, setup.entryAccess+2, setup.x.db.Client.HcmPerEntryAccess.Query().CountX(setup.x.ctx))
}

// publishIntake58 规则发布暂用内部双签命令，导入授权可按需设置有效期；业务入口仍走 HTTP。
func publishIntake58(t *testing.T, x *formal0037, count int, valid time.Duration) []perfile.Sheet {
	t.Helper()
	spec := intakeTemplate58(t, x, valid)
	// 规则发布正式入口由 756044-cfg 建设，本用例只暂用现有内部双签命令准备。
	x.publish0037(t, "TEMPLATE", "ENTRY", spec)
	return issueIntake58(t, x, "rule-ENTRY", count)
}

// intakeTemplate58 开通导入和下载权限，返回新人模板的规则内容，由调用方决定发布给哪家公司。
func intakeTemplate58(t *testing.T, x *formal0037, valid time.Duration) object {
	t.Helper()
	grant := directRequest(t, x.fixture, x.maker.User.UserID, "GRANT")
	grant["itemId"] = "per.import"
	if valid > 0 {
		grant["until"] = time.Now().UTC().Add(valid).Format(time.RFC3339)
	}
	// 正式保护阶段要求直授对应独立批准依据。
	grantDocument(t, directApproval(t, x.fixture, grant))
	directCommit(t, x.fixture, grant)
	perDirect(t, x.fixture, x.maker.User.UserID, "import_download")
	raw, err := perfile.HireLayout.Template([]string{"1"})
	require.NoError(t, err)
	sheet, err := perfile.ReadWorkbook(raw)
	require.NoError(t, err)
	return object{"columns": sheet[0].Rows[0], "checkVersion": 1, "signature": strings.Repeat("b", 64)}
}

// issueIntake58 按已发布的模板预发指定数量的登记号，登记号只属于模板所在公司。
func issueIntake58(t *testing.T, x *formal0037, key string, count int) []perfile.Sheet {
	t.Helper()
	q := object{"objectId": "a", "requestId": rand.Text(), "templateKey": key, "count": count}
	out := x.reader.call(t, intakePath57+"template", q, 200)
	return readIntake57(t, out)
}

// hireSheet58 按预发登记号填写完整新人安排，保留文本编号。
func hireSheet58(sheet []perfile.Sheet, x *formal0037) []perfile.Sheet {
	rows := sheet[0].Rows
	for i, name := range []string{"合成甲", "合成乙"} {
		if i+1 >= len(rows) {
			break
		}
		rows[i+1] = []string{rows[i+1][0], name, "", "co1", "4001", "post1", "全职", "pay2", "6250.00", x.day, "", "是", "是", ""}
	}
	return sheet
}

// preview58 经 HTTP 上传并预检，返回待确认请求与原快照。
func preview58(t *testing.T, x *formal0037, sheet []perfile.Sheet) (object, object) {
	t.Helper()
	q := uploadIntake57(t, x, sheet)
	p := x.reader.call(t, intakePath57+"preview", q, 200)
	require.Equal(t, "CHECKED", p["state"])
	q["snapshot"] = p["snapshot"]
	return q, p
}

// preview58Allow 允许预检返回受控失败报告，供旧模板拒绝断言。
func preview58Allow(t *testing.T, x *formal0037, sheet []perfile.Sheet) (object, object) {
	t.Helper()
	q := uploadIntake57(t, x, sheet)
	p := x.reader.call(t, intakePath57+"preview", q, 200)
	return q, p
}

// intakeKeys58 按物理行序取预览组键，同时要求快照存在。
func intakeKeys58(t *testing.T, out object) []string {
	t.Helper()
	require.NotEmpty(t, out["snapshot"])
	lines := out["lines"].([]any)
	keys := make([]string, 0, len(lines))
	for _, item := range lines {
		key := item.(object)["key"].(string)
		require.NotEmpty(t, key)
		keys = append(keys, key)
	}
	return keys
}

// intakeLine58 按组键取确认或预览行。
func intakeLine58(t *testing.T, out object, key string) object {
	t.Helper()
	for _, item := range out["lines"].([]any) {
		line := item.(object)
		if line["key"] == key {
			return line
		}
	}
	t.Fatalf("缺少组 %s", key)
	return nil
}

// intakeCases58 把确认行压成组键到原单号，用于对照重传不换单。
func intakeCases58(t *testing.T, out object) map[string]any {
	t.Helper()
	result := map[string]any{}
	for _, item := range out["lines"].([]any) {
		line := item.(object)
		result[line["key"].(string)] = line["caseId"]
	}
	return result
}

// swapRows58 深拷贝后只交换两条数据行的物理顺序。
func swapRows58(sheet []perfile.Sheet) []perfile.Sheet {
	out := cloneSheets58(sheet)
	rows := out[0].Rows
	rows[1], rows[2] = rows[2], rows[1]
	return out
}

// swapHeader58 构造旧列顺序模板，前两列表头互换以模拟历史模板。
func swapHeader58(sheet []perfile.Sheet) []perfile.Sheet {
	out := cloneSheets58(sheet)
	head := out[0].Rows[0]
	head[0], head[1] = head[1], head[0]
	return out
}

// cloneSheets58 复制行和表头，避免夹具改动串用。
func cloneSheets58(sheet []perfile.Sheet) []perfile.Sheet {
	out := make([]perfile.Sheet, len(sheet))
	for i, s := range sheet {
		rows := make([][]string, len(s.Rows))
		for j, row := range s.Rows {
			rows[j] = append([]string(nil), row...)
		}
		out[i] = perfile.Sheet{Name: s.Name, Rows: rows, Numbers: s.Numbers}
	}
	return out
}
