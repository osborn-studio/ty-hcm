// 任务 0016：证件号、银行卡号、工资默认遮住，点「查看」才给完整内容并留一条记录。
package server_test

import (
	"bytes"
	"fmt"
	"log"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	view "go-wind-admin/app/admin/service/internal/data/ent/hcmperviewlog"
)

// maskReveal16 「查看」接口的固定地址。
const maskReveal16 = dailyPath61 + "reveal"

// maskCodes16 每个项目对应的查看记录类别。
var maskCodes16 = map[string]string{"identity.number": "ID", "bank.number": "CARD", "salary": "SALARY"}

// maskCase16 一位正式入职的员工和打开详情时用的定位。
type maskCase16 struct {
	*formal0037
	job  *ent.HcmPerEmployment // 本次入职的工作
	q    object                // 打开详情的定位
	item object                // 详情返回的唯一一行
}

// openMask16 用真实入职的员工打开详情，三类内容都已授权。
func openMask16(t *testing.T) *maskCase16 {
	t.Helper()
	return openMaskWith16(t, detailCatalog5)
}

// openMaskWith16 按指定的授权目录打开同一位员工的详情。
func openMaskWith16(t *testing.T, extend func([]object) []object) *maskCase16 {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Extend: extend})
	c := &maskCase16{formal0037: x, job: x.employ0037(t, formalApplicant0037{Name: "合成遮住"})}
	perDirect(t, x.fixture, x.maker.User.UserID, "handle")
	c.q, c.item = detailRow5(t, x, "合成遮住")
	return c
}

// plain16 本例员工三类内容的完整原文。
func (c *maskCase16) plain16() map[string]string {
	return map[string]string{"identity.number": c.person.Identity, "bank.number": c.person.Card, "salary": "6300.00"}
}

// reads16 统计详情用途的查看记录，code 为空时统计全部类别。
func (x *formal0037) reads16(code string) int {
	q := x.db.Client.HcmPerViewLog.Query().Where(view.Purpose("DETAIL"), view.Phase("GRANTED"))
	if code != "" {
		q = q.Where(view.FieldCode(code))
	}
	return q.CountX(x.ctx)
}

// maskQuery16 把详情定位和一个项目合成「查看」请求。
func maskQuery16(q object, item any) object {
	return object{"target": q, "item": item}
}

// revealMask16 点一次「查看」，核对只多一条对应记录后返回完整内容。
func (x *formal0037) revealMask16(t *testing.T, q object, item string) string {
	t.Helper()
	all, own := x.reads16(""), x.reads16(maskCodes16[item])
	out := x.reader.call(t, maskReveal16, maskQuery16(q, item), 200)
	require.Equal(t, item, out["item"])
	require.Equal(t, own+1, x.reads16(maskCodes16[item]), item)
	require.Equal(t, all+1, x.reads16(""), item)
	return out["value"].(string)
}

// maskOf16 取详情里的遮住项，没有这一组时为空表。
func maskOf16(item object) object {
	masked, _ := item["masked"].(object)
	return masked
}

// openMasked16 先核对详情只给了遮住的样子，再点「查看」取完整内容。详情没有这一项时返回空。
func (x *formal0037) openMasked16(t *testing.T, q, item object, key string) string {
	t.Helper()
	require.NotContains(t, item["fields"], key)
	tail, ok := maskOf16(item)[key]
	if !ok {
		return ""
	}
	value := x.revealMask16(t, q, key)
	require.NotContains(t, raw63(t, item), value)
	want := ""
	if key != "salary" && len(value) >= 8 {
		want = value[len(value)-4:]
	}
	require.Equal(t, want, tail, key)
	return value
}

// requireMasked16 详情整份返回里搜不到完整内容，遮住项单独列出。
func requireMasked16(t *testing.T, page object, plain map[string]string) {
	t.Helper()
	raw := raw63(t, page)
	for key, value := range plain {
		require.NotContains(t, raw, value, key)
	}
	require.NotContains(t, raw, `"6300"`)
}

// TestPERMask16Open 打开详情只见后四位，工资一个数字都不给，也不算一次查看。
func TestPERMask16Open(t *testing.T) {
	c := openMask16(t)
	for _, code := range maskCodes16 {
		require.Zero(t, c.reads16(code), code)
	}
	full := c.reader.call(t, dailyPath61+"detail", c.q, 200)
	requireMasked16(t, full, c.plain16())
	want := object{"identity.number": c.person.Identity[14:], "bank.number": c.person.Card[8:], "salary": ""}
	require.Equal(t, want, oneRoster(t, object{"items": full["items"]})["masked"])
	// 遮住的内容不进原来的字段，开户行、持卡人、证件种类和计薪单位照旧。
	require.NotContains(t, c.item["fields"], "identity.number")
	require.NotContains(t, c.item["fields"], "bank.number")
	require.Empty(t, c.item["salary"])
	require.NotEmpty(t, c.item["salaryUnit"])
	for _, key := range []string{"bank.name", "bank.holder", "identity.kind"} {
		require.NotEmpty(t, c.item["fields"].(object)[key], key)
	}
	// 页面自动检查权限时同样不留这三项的记录。
	c.reader.call(t, dailyPath61+"detail", object{"key": c.q["key"], "snapshot": c.q["snapshot"], "accessOnly": true}, 200)
	for _, code := range maskCodes16 {
		require.Zero(t, c.reads16(code), code)
	}
}

// maskLog16 截取本例的日志，结束时还原标准输出。
func maskLog16(t *testing.T) *bytes.Buffer {
	t.Helper()
	old, buf := log.Writer(), new(bytes.Buffer)
	log.SetOutput(buf)
	t.Cleanup(func() { log.SetOutput(old) })
	return buf
}

// TestPERMask16Reveal 每点一次只给一项并多一条记录，日志只有动作名。
func TestPERMask16Reveal(t *testing.T) {
	c := openMask16(t)
	buf := maskLog16(t)
	for item, want := range c.plain16() {
		require.Equal(t, want, c.revealMask16(t, c.q, item))
		require.Equal(t, want, c.revealMask16(t, c.q, item))
	}
	// 记录指向这位员工和实际查看人，不借用别的单据。
	for _, row := range c.db.Client.HcmPerViewLog.Query().Where(view.Purpose("DETAIL"), view.FieldCodeIn("ID", "CARD", "SALARY")).AllX(c.ctx) {
		require.Equal(t, int64(c.maker.User.UserID), row.UserID)
		require.Equal(t, c.job.PersonID, *row.PersonID)
	}
	require.Contains(t, buf.String(), `"action":"RevealDaily"`)
	for key, value := range c.plain16() {
		require.NotContains(t, buf.String(), value, key)
	}
}

// deniedCatalog16 能看名册和详情，但三类内容一项都没有授权。
func deniedCatalog16(rows []object) []object {
	rows = dailyCatalog61(rows)
	for _, row := range rows {
		if row["action"] == "handle" {
			delete(row["profile"].(object)["fields"].(object), "bank.number")
		}
	}
	return rows
}

// TestPERMask16Denied 没有这三项权限时详情不提示有内容，直接请求也被拒。
func TestPERMask16Denied(t *testing.T) {
	c := openMaskWith16(t, deniedCatalog16)
	require.NotContains(t, c.item, "masked")
	require.NotContains(t, c.item, "salaryUnit")
	for _, key := range []string{"identity.number", "identity.missing", "bank.number", "bank.missing"} {
		require.NotContains(t, c.item["fields"], key)
	}
	before := c.reads16("")
	for key := range maskCodes16 {
		// 能打开这位员工但没有这一项权限，和完全看不到这位员工的人，结果一样。
		require.NotContains(t, c.reader.call(t, maskReveal16, maskQuery16(c.q, key), 403), "value")
		c.checker.call(t, maskReveal16, maskQuery16(c.q, key), 403)
	}
	require.Equal(t, before, c.reads16(""))
}

// TestPERMask16Rejects 伪造定位、过期名册、名单外项目和一次多项都不留记录。
func TestPERMask16Rejects(t *testing.T) {
	c := openMask16(t)
	before := c.reads16("")
	forged, stale := clone27(c.q), clone27(c.q)
	forged["key"], stale["snapshot"] = "other", "other"
	c.reader.call(t, maskReveal16, maskQuery16(forged, "salary"), 403)
	c.reader.call(t, maskReveal16, maskQuery16(stale, "salary"), 409)
	for _, item := range []any{"", "phone", "bank.name", "identity.number,bank.number", []string{"identity.number", "bank.number"}} {
		c.reader.call(t, maskReveal16, maskQuery16(c.q, item), 400)
	}
	// 定位只能和打开详情时相同，导出和权限检查专用的写法一律拒绝。
	for key, value := range map[string]any{"requestId": "one", "fields": []string{"name"}, "accessOnly": true, "key": "", "snapshot": ""} {
		q := clone27(c.q)
		q[key] = value
		c.reader.call(t, maskReveal16, maskQuery16(q, "salary"), 400)
	}
	c.reader.call(t, maskReveal16, object{"item": "salary"}, 400)
	require.Equal(t, before, c.reads16(""))
}

// TestPERMask16Stale 名册已变动时旧定位失效，提示重新打开，不给内容。
func TestPERMask16Stale(t *testing.T) {
	c := openMask16(t)
	c.employ0037(t, formalApplicant0037{Name: "合成后来"})
	before := c.reads16("")
	require.NotContains(t, c.reader.call(t, maskReveal16, maskQuery16(c.q, "bank.number"), 409), "value")
	require.Equal(t, before, c.reads16(""))
}

// refuseLog16 只在本例的随机模式里让查看记录写不进去。
const refuseLog16 = `CREATE FUNCTION refuse_view16() RETURNS trigger LANGUAGE plpgsql AS $body$
BEGIN RAISE EXCEPTION 'synthetic refuse'; END $body$;`

// failReveal16 装上故障后三项都拿不到内容，也没有留下记录。
func (c *maskCase16) failReveal16(t *testing.T, trigger string) {
	t.Helper()
	db, _ := guardDB14(t, c.fixture)
	_, err := db.ExecContext(c.ctx, refuseLog16+trigger)
	require.NoError(t, err)
	before := c.reads16("")
	for item, value := range c.plain16() {
		out := c.reader.call(t, maskReveal16, maskQuery16(c.q, item), 503)
		require.NotContains(t, out, "value", item)
		require.NotContains(t, raw63(t, out), value, item)
	}
	require.Equal(t, before, c.reads16(""))
}

// TestPERMask16LogFails 查看记录写不进去就不给内容。
func TestPERMask16LogFails(t *testing.T) {
	openMask16(t).failReveal16(t, "CREATE TRIGGER refuse_view16 BEFORE INSERT ON hcm_per_view_log FOR EACH ROW EXECUTE FUNCTION refuse_view16()")
}

// TestPERMask16CommitFails 最后一步提交失败同样不给内容，也不留记录。
func TestPERMask16CommitFails(t *testing.T) {
	openMask16(t).failReveal16(t, "CREATE CONSTRAINT TRIGGER refuse_view16 AFTER INSERT ON hcm_per_view_log DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION refuse_view16()")
}

// historyMask16 昨天入职的员工，按昨天的日期查看。
func historyMask16(t *testing.T, extend func([]object) []object) (*formal0037, object, object) {
	t.Helper()
	zone, err := time.LoadLocation("Asia/Shanghai")
	ensure(t, err)
	day := time.Now().In(zone).AddDate(0, 0, -1).Format(time.DateOnly)
	x := startFormalWith0037(t, formalOptions0037{Entry: day, Extend: extend})
	x.employ0037(t, formalApplicant0037{Name: "合成遮住"})
	perDirect(t, x.fixture, x.maker.User.UserID, "handle")
	extendNoteGrants12(t, x.approvalEnv)
	x.day = day
	q, item := detailRow5(t, x, "合成遮住")
	return x, q, item
}

// TestPERMask16History 看以前日期的工资还要「历史工资」权限，证件号和卡号仍只限当前在职。
func TestPERMask16History(t *testing.T) {
	x, q, item := historyMask16(t, detailCatalog5)
	require.NotContains(t, item, "masked")
	before := x.reads16("")
	for key := range maskCodes16 {
		x.reader.call(t, maskReveal16, maskQuery16(q, key), 403)
	}
	require.Equal(t, before, x.reads16(""))
}

// TestPERMask16HistoryAllowed 有「历史工资」权限时，昨天的工资同样先遮住再查看。
func TestPERMask16HistoryAllowed(t *testing.T) {
	x, q, item := historyMask16(t, func(rows []object) []object {
		rows = detailCatalog5(rows)
		for _, row := range rows {
			if row["action"] == "handle" {
				row["profile"].(object)["fields"].(object)["history.salary"] = []string{"read"}
			}
		}
		return rows
	})
	require.Equal(t, object{"salary": ""}, item["masked"])
	require.Equal(t, "6300.00", x.revealMask16(t, q, "salary"))
	x.reader.call(t, maskReveal16, maskQuery16(q, "bank.number"), 403)
}

// TestPERMask16Missing 未登记和已清除的照旧显示待补，没有「查看」，直接请求提示重新打开。
func TestPERMask16Missing(t *testing.T) {
	c := openMask16(t)
	expirePair29(t, c.formal0037, *activePair29(c.formal0037, c.job.PersonID, "ID").SecretID)
	removeProfiles60(t, c.formal0037, c.job.PersonID, "CARD")
	q, item := detailRow5(t, c.formal0037, "合成遮住")
	require.Equal(t, object{"salary": ""}, item["masked"])
	for _, key := range []string{"identity.missing", "bank.missing"} {
		require.Equal(t, "true", item["fields"].(object)[key], key)
	}
	// 有权但没有内容，不留查看记录。
	before := c.reads16("")
	for _, key := range []string{"identity.number", "bank.number"} {
		c.reader.call(t, maskReveal16, maskQuery16(q, key), 409)
	}
	require.Equal(t, before, c.reads16(""))
}

// TestPERMask16Exited 已离职的员工详情不出现证件号和卡号，直接请求被拒。
func TestPERMask16Exited(t *testing.T) {
	a := exitPhotos82(t)
	q, _ := a.photoTargets82(t)
	item := oneRoster(t, a.reader.call(t, dailyPath61+"detail", q, 200))
	for _, key := range []string{"identity.number", "bank.number"} {
		require.NotContains(t, raw63(t, item), `"`+key+`"`)
		a.reader.call(t, maskReveal16, maskQuery16(q, key), 403)
	}
}

// TestPERMask16Short 启用名单里只有七位的证件号不给后四位，整项遮住。
func TestPERMask16Short(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: detailCatalog5})
	openFirst60(t, x)
	perDirect(t, x.fixture, x.maker.User.UserID, "handle")
	q, item := detailRow5(t, x, "合成上级")
	require.Equal(t, object{"identity.number": "", "bank.number": "0001", "salary": ""}, item["masked"])
	require.NotContains(t, raw63(t, item), "K007")
	require.Equal(t, "00ZK007", x.revealMask16(t, q, "identity.number"))
}

// TestPERMask16Draft 异动草稿对照同样只给遮住的工资。
func TestPERMask16Draft(t *testing.T) {
	extend := func(rows []object) []object { return detailCatalog5(moveCatalog7(rows)) }
	a := beginMoveWithCatalog45(t, formalApplicant0037{Name: "合成遮住"}, extend)
	a.grant7(t, a.reader, "handle", "a")
	a.post7(t, 4001, true)
	a.assignment7(t, false)
	a.advance7(t, 1)
	a.reader.call(t, postChange45, a.partInput7(true), 200)
	before := a.reads16("SALARY")
	out := a.reader.call(t, comparePath, revisionBody(pageList1(t, a.reader, "moves", object{})), 200)
	requireMasked16(t, out, map[string]string{"salary": "6300.00", "bank.number": a.person.Card, "identity.number": a.person.Identity})
	require.Equal(t, object{"salary": ""}, out["employee"].(object)["masked"])
	require.Equal(t, before, a.reads16("SALARY"))
}

// TestPERMask16Export 名册可选列和文件都不含这三类，直接要这些列被拒。
func TestPERMask16Export(t *testing.T) {
	c := openMask16(t)
	perDirect(t, c.fixture, c.maker.User.UserID, "export")
	page := c.reader.call(t, dailyPath61+"list", object{"day": c.day, "tab": "ACTIVE", "search": "合成遮住"}, 200)
	requireMasked16(t, page, c.plain16())
	require.NotContains(t, oneRoster(t, page), "masked")
	for item := range maskCodes16 {
		require.NotContains(t, page["exportFields"], item)
		q := object{"day": c.day, "tab": "ACTIVE", "snapshot": page["snapshot"], "requestId": "mask-" + item, "fields": []string{item}}
		c.reader.call(t, dailyPath61+"export", q, 400)
	}
}

// maskEntry16 办理中的入职单，经办有安排和工资的查看权。
func maskEntry16(t *testing.T) (*formal0037, object) {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Extend: pageCatalog3})
	x.prepareApplicant0037(t, formalApplicant0037{})
	_, self := x.selfOpen0035(t, x.register0037(t))
	employeeSubmit36(t, x, self)
	return x, object{"caseId": taskEntry36(t, x.reader, "mine")["caseId"], "purpose": "DETAIL"}
}

// entryMask16 在同一张单上点一次「查看」，返回其中唯一一项内容。
func (x *formal0037) entryMask16(t *testing.T, q object, item string) any {
	t.Helper()
	all, own := x.reads16(""), x.reads16(maskCodes16[item])
	in := clone27(q)
	in["reveal"] = item
	out := x.reader.call(t, verifyPath+"read", in, 200)
	require.Equal(t, own+1, x.reads16(maskCodes16[item]), item)
	require.Equal(t, all+1, x.reads16(""), item)
	// 一次只给一项，不夹带安排、原件和办理记录。
	got := map[string]any{}
	for _, part := range []string{"arrangement", "values"} {
		if values, ok := out[part].(object); ok {
			for key, value := range values {
				got[key] = value
			}
		}
	}
	require.Len(t, got, 1)
	for _, part := range []string{"originals", "records", "masked"} {
		require.Empty(t, out[part], part)
	}
	return got[item]
}

// TestPERMask16Entry 入职「办理详情」的工资默认遮住，核验页照旧看全。
func TestPERMask16Entry(t *testing.T) {
	x, q := maskEntry16(t)
	page := x.reader.call(t, verifyPath+"read", q, 200)
	require.NotContains(t, raw63(t, page), "6300")
	require.Equal(t, object{"salary": ""}, page["masked"])
	require.NotEmpty(t, page["arrangement"].(object)["unit"])
	require.Zero(t, x.reads16("SALARY"))
	require.Equal(t, "6300.00", x.entryMask16(t, q, "salary"))
	verify := x.reader.call(t, verifyPath+"read", object{"caseId": q["caseId"], "purpose": "VERIFY"}, 200)
	require.Equal(t, "6300.00", verify["arrangement"].(object)["salary"])
	require.NotContains(t, verify, "masked")
}

// TestPERMask16EntryDenied 换人、换项目、换用途都不能借用入职单的「查看」。
func TestPERMask16EntryDenied(t *testing.T) {
	x, q := maskEntry16(t)
	before := x.reads16("")
	for item, want := range map[string]int{"identity.number": 403, "bank.number": 403, "payGroup": 400} {
		in := clone27(q)
		in["reveal"] = item
		x.reader.call(t, verifyPath+"read", in, want)
	}
	// 换成核对人，或用核验用途带「查看」，都不接受。
	in := clone27(q)
	in["reveal"] = "salary"
	x.checker.call(t, verifyPath+"read", in, 403)
	in["purpose"] = "VERIFY"
	x.reader.call(t, verifyPath+"read", in, 400)
	require.Equal(t, before, x.reads16(""))
}

// TestPERMask16Archive 已取消的入职单默认只留后四位，点「查看」后才有完整号码和记录。
func TestPERMask16Archive(t *testing.T) {
	x := startFormal0037(t)
	v := x.fill0037(t, x.register0037(t))
	x.cancelDraft43(t, v.d)
	q := object{"caseId": fmt.Sprint(v.d.CaseID), "purpose": "DETAIL"}
	ids, cards := x.reads16("ID"), x.reads16("CARD")
	page := x.reader.call(t, verifyPath+"read", q, 200)
	requireMasked16(t, page, map[string]string{"identity.number": x.person.Identity, "bank.number": x.person.Card})
	require.Equal(t, object{"identity.number": x.person.Identity[14:], "bank.number": x.person.Card[8:]}, page["masked"])
	require.Equal(t, x.person.Bank, page["values"].(object)["bank.name"])
	require.Equal(t, []int{ids, cards}, []int{x.reads16("ID"), x.reads16("CARD")})
	require.Equal(t, x.person.Identity, x.entryMask16(t, q, "identity.number"))
	require.Equal(t, x.person.Card, x.entryMask16(t, q, "bank.number"))
	// 已取消单没有工资这一项，别人也不能回看。
	in := clone27(q)
	in["reveal"] = "salary"
	x.reader.call(t, verifyPath+"read", in, 403)
	in["reveal"] = "bank.number"
	x.checker.call(t, verifyPath+"read", in, 403)
}
