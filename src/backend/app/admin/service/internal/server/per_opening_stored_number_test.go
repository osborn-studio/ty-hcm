// 已经受理的名单按受理时的规则核对完，号码规则收紧以后也要打得开、核对得了。
package server_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperimportline"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpostversion"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// storedForm 待核单里和名单内容有关的几项。
type storedForm struct {
	Facts   string // 受理时的依据摘要
	Subject string // 受理时按证件算出的人员键
	Maker   string // 经办授权来源
	Attempt string // 受理尝试号
	Binding int64  // 经办实名绑定
}

// storedRoster 一组刚受理的名单，用来改写成收紧号码规则以前受理的样子。
type storedRoster struct {
	*formal0037                       // 正式配置的环境
	group       *ent.HcmPerGroup      // 待核组
	doc         *ent.HcmPerDocket     // 待核单
	line        *ent.HcmPerImportLine // 唯一一行
	form        storedForm            // 待核单内容
}

// loadStored 按受理回执取出这一组的各条记录。
func loadStored(t *testing.T, x *formal0037, sent object) *storedRoster {
	t.Helper()
	id, err := strconv.ParseInt(fmt.Sprint(sent["groupId"]), 10, 64)
	require.NoError(t, err)
	r := &storedRoster{formal0037: x, group: x.db.Client.HcmPerGroup.GetX(x.ctx, id)}
	r.doc = x.db.Client.HcmPerDocket.Query().Where(hcmperdocket.RevisionID(*r.group.RevisionID)).OnlyX(x.ctx)
	r.line = x.db.Client.HcmPerImportLine.Query().Where(hcmperimportline.GroupID(id)).OnlyX(x.ctx)
	require.NoError(t, json.Unmarshal(r.doc.Form, &r.form))
	return r
}

// storedDigest 和受理时相同的摘要算法。
func storedDigest(t *testing.T, values ...any) string {
	t.Helper()
	raw, err := json.Marshal(values)
	require.NoError(t, err)
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

// marks 按受理时的算法算出一份名单的全部引用，依次是人员键、组号、内容摘要、依据摘要和原行摘要。
func (r *storedRoster) marks(t *testing.T, raw []byte) []string {
	t.Helper()
	rows, err := perfile.OpeningLayout.Check(raw)
	require.NoError(t, err)
	v := rows[0].Values
	marker, err := r.store.Keys.DocumentMarker(per.DocumentKind(v["证件类型"]), []byte(v["证件号码"]))
	require.NoError(t, err)
	tenant, book := r.group.TenantID, r.group.BookID
	who := perfile.ImportIdentity{Company: v["公司"], Subject: storedDigest(t, []any{"OPENING", tenant, marker}), StaffNo: v["原工号"], Book: book}
	groups, err := perfile.OpeningLayout.Bind(tenant, rows, map[int]perfile.ImportIdentity{rows[0].Line: who})
	require.NoError(t, err)
	require.Len(t, groups, 1)
	// 依据摘要还包含当时的模板、启用日、岗位和工资配置。
	route := perstore.ImportRoute{Row: rows[0].Line, Book: book, Origin: who.Origin(tenant)}
	unit := perstore.ImportGroup{Tenant: tenant, Book: book, Key: groups[0].Key, Digest: groups[0].Digest, Lines: []perstore.ImportRoute{route}}
	ref, deps := r.basis(t, v)
	facts := storedDigest(t, unit, ref, deps, r.form.Maker, r.form.Binding, r.form.Attempt)
	return []string{who.Subject, unit.Key, unit.Digest, facts, rows[0].Sum()}
}

// basis 取受理时用到的模板，以及启用日、永久号、岗位、责任和工资组合的编号。
func (r *storedRoster) basis(t *testing.T, v map[string]string) (perstore.ImportTemplateRef, []int64) {
	t.Helper()
	day, err := time.Parse(time.DateOnly, r.day)
	require.NoError(t, err)
	db := r.db.Client
	q := perstore.Lookup{Tenant: r.group.TenantID, Book: r.group.BookID, Store: v["门店"], Day: day, Key: "rule-HISTORY"}
	ref, err := perstore.LoadImportTemplate(r.ctx, db, q, perfile.OpeningLayout)
	require.NoError(t, err)
	rule, err := q.OpeningPolicy(r.ctx, db, perstore.OpeningSite{Company: v["公司"], Store: v["门店"]})
	require.NoError(t, err)
	q.Day = rule.Day
	duty, err := q.Duty(r.ctx, db, perstore.DutyRequest{Company: v["公司"], Group: v["工资组"]})
	require.NoError(t, err)
	// 本例每家公司只有一个同名岗位。
	post := db.HcmPerPostVersion.Query().Where(hcmperpostversion.EmployerKey(v["公司"]), hcmperpostversion.PositionKey(v["岗位"])).OnlyX(r.ctx)
	return ref, []int64{rule.Enable.ID, rule.Rule.PolicyID, post.ID, duty.Duty.ID, duty.Payroll.ID}
}

// renumber 只换证件号码，按原算法重算引用并重新加密原件，等同于规则收紧以前受理的一组。
func (r *storedRoster) renumber(t *testing.T, content, number string) object {
	t.Helper()
	was, err := base64.StdEncoding.DecodeString(content)
	require.NoError(t, err)
	now, err := base64.StdEncoding.DecodeString(changeOpeningRows(t, content, func(rows [][]string) { rows[0][3] = number }))
	require.NoError(t, err)
	old, fresh := r.marks(t, was), r.marks(t, now)
	// 先证明算法和正式受理一致，再用它改写。
	require.Equal(t, []string{r.form.Subject, r.group.GroupKey, r.group.Digest, r.form.Facts}, old[:4])
	ref := r.reseal(t, fresh[0], now)
	r.replace(t, old, fresh)
	r.point(t, ref)
	return object{"groupId": fmt.Sprint(r.group.ID), "snapshot": fresh[3]}
}

// reseal 换过号码的原件重新加密保存，用途和保留期限与受理时一样。
func (r *storedRoster) reseal(t *testing.T, subject string, raw []byte) data.SecretRef {
	t.Helper()
	tx, err := r.db.Client.Tx(r.ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	due := time.Now().Add(time.Hour)
	use := data.SecretUse{Tenant: r.group.TenantID, Book: r.group.BookID, Command: *r.line.CommandID, Case: r.doc.CaseID, Subject: subject,
		Company: r.line.CompanyKey, Scope: fmt.Sprintf("opening:%d", *r.group.RevisionID), Due: &due}
	ref, err := r.store.Write(r.ctx, tx, data.SecretWrite{Use: use, Item: "TEMP", Plain: raw})
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	return ref
}

// storedColumn 人事表里可能写有引用的一列。
type storedColumn struct {
	table, name, kind string // 表名、列名和数据类型
}

// columns 列出全部人事表的文本和 JSON 列。
func (r *storedRoster) columns(t *testing.T) []storedColumn {
	t.Helper()
	rows, err := r.db.MaintenanceSQL().QueryContext(r.ctx, `SELECT table_name,column_name,data_type FROM information_schema.columns
 WHERE table_schema=current_schema() AND table_name LIKE 'hcm_%' AND data_type IN ('text','character varying','jsonb','json')`)
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	// 先读完全部列名，再开始改写。
	var out []storedColumn
	for rows.Next() {
		var c storedColumn
		require.NoError(t, rows.Scan(&c.table, &c.name, &c.kind))
		out = append(out, c)
	}
	require.NoError(t, rows.Err())
	require.NotEmpty(t, out)
	return out
}

// rewrite 在一个事务里改写历史记录。历史记录平时不许改，只有本例需要造旧数据时才暂停保护，提交后自动恢复。
func (r *storedRoster) rewrite(t *testing.T, edit func(exec func(q string, values ...any))) {
	t.Helper()
	tx, err := r.db.MaintenanceSQL().BeginTx(r.ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	_, err = tx.ExecContext(r.ctx, "SET LOCAL session_replication_role = replica")
	require.NoError(t, err)
	edit(func(q string, values ...any) {
		_, err := tx.ExecContext(r.ctx, q, values...)
		require.NoError(t, err, q)
	})
	require.NoError(t, tx.Commit())
}

// replace 把旧引用在各张人事表里的每一处都换成新引用。
func (r *storedRoster) replace(t *testing.T, old, fresh []string) {
	t.Helper()
	columns := r.columns(t)
	r.rewrite(t, func(exec func(string, ...any)) {
		// 引用都是 64 位摘要，不会误换别的内容。
		for _, c := range columns {
			for i := range old {
				exec(fmt.Sprintf(`UPDATE %q SET %[2]q=replace(%[2]q::text,$1,$2)::%[3]s WHERE strpos(%[2]q::text,$1)>0`, c.table, c.name, c.kind), old[i], fresh[i])
			}
		}
	})
}

// point 待核单改为引用重新加密的原件。
func (r *storedRoster) point(t *testing.T, ref data.SecretRef) {
	t.Helper()
	raw, err := json.Marshal(ref)
	require.NoError(t, err)
	r.rewrite(t, func(exec func(string, ...any)) {
		exec(`UPDATE hcm_per_docket SET form=jsonb_set(form::jsonb,'{Ref}',$1::jsonb) WHERE id=$2`, string(raw), r.doc.ID)
	})
}

// openedRow 核对人从待核列表打开唯一一组，返回页面上看到的第一行。
func openedRow(t *testing.T, x *formal0037) object {
	t.Helper()
	list := x.checker.call(t, openingPath60+"list", object{"objectId": "a", "page": 1, "size": 20}, 200)
	require.Len(t, list["items"], 1)
	ask := object{"objectId": "a", "batchKey": list["items"].([]any)[0].(object)["batchKey"], "page": 1, "size": 1}
	item := x.checker.call(t, openingPath60+"detail", ask, 200)["items"].([]any)[0].(object)
	return item["rows"].([]any)[0].(object)["fields"].(object)
}

// storedCase 现在能提交的号码，以及当时已经受理、现在不再收的号码。
type storedCase struct {
	kind   string // 证件类型
	sent   string // 现在能提交的号码
	stored string // 当时已受理的号码
}

// TestOpeningStoredNumber 收紧号码规则以前受理的名单，仍能列出、打开和核对完成。
func TestOpeningStoredNumber(t *testing.T) {
	for _, v := range []storedCase{{"居民身份证", document0037(1), "000099"}, {"护照", "E0123456", "E12****78"}} {
		t.Run(v.kind, func(t *testing.T) {
			x := openingWordsEnv(t)
			content := openingNameContent60(t, openingNumberRow(v.kind, v.sent))
			q := openingRequest60("rule-HISTORY", content)
			q["snapshot"] = x.reader.call(t, openingPath60+"preview", q, 200)["snapshot"]
			sent := x.reader.call(t, openingPath60+"submit", q, 200)
			v.finish(t, x, loadStored(t, x, sent).renumber(t, content, v.stored))
		})
	}
}

// finish 核对人照常看到这一组和当时填写的号码，核对通过后按当时的号码入册。
func (v storedCase) finish(t *testing.T, x *formal0037, old object) {
	t.Helper()
	require.Equal(t, v.stored, openedRow(t, x)["identity.number"])
	// 证件归属的比对标记也按当时的号码计算。
	require.Equal(t, "APPLIED", reviewOpeningName60(t, x, old, 200)["state"])
	want, err := x.store.Keys.DocumentMarker(per.DocumentKind(v.kind), []byte(v.stored))
	require.NoError(t, err)
	got := x.db.Client.HcmPerIdentifier.Query().Where(hcmperidentifier.Kind("VERIFIED")).OnlyX(x.ctx)
	require.Equal(t, want, got.ValueKey)
}
