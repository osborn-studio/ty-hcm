// 0067 用独立合成值反向验证扫描器，任何失败只报告渠道和类别。
package server_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0067Detector 确认原串、去分隔、部分遮挡与两类编码都能检出。
func TestPER0067Detector(t *testing.T) {
	raw := randomDigits67(11)
	split := raw[:3] + "-" + raw[3:7] + " " + raw[7:]
	samples := []string{raw, split, raw[:3] + "****" + raw[7:], raw[:2] + "•••" + raw[7:],
		base64.StdEncoding.EncodeToString([]byte(raw)), strings.ToUpper(hex.EncodeToString([]byte(raw)))}
	// 双向验证分隔符，不允许只处理输入或输出一端。
	for i, v := range samples {
		if !contains67(v, raw) || !contains67(v, split) {
			t.Errorf("未检出第 %d 类变体", i)
		}
	}
	// 二进制密钥、相同掩码下不同号码及无关文字。
	key := make([]byte, 32)
	rand.Read(key)
	if !contains67(base64.RawURLEncoding.EncodeToString(key), string(key)) || contains67("未显示", raw) ||
		contains67(raw[:3]+"****"+raw[7:10]+string('0'+(raw[10]-'0'+1)%10), raw) {
		t.Fatal("二进制或阴性对照错误")
	}
}

// randomDigits67 只生成隔离测试标记，不取任何实际证卡数据。
func randomDigits67(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	// 保持十进制宽度，避免转成浮点数。
	for i := range b {
		b[i] = '0' + b[i]%10
	}
	return string(b)
}

// 分隔符和遮挡符各自归一，同一标记可用于有无分组的出口。
var separators67 = strings.NewReplacer("-", "", " ", "", "_", "", ".", "", ",", "", "　", "", "－", "")
var masked67 = regexp.MustCompile(`[0-9]{2,}[＊*•×xX#]+[0-9]{2,}`)

// contains67 二进制原值也检查编码，不能把随机密钥当作文本正规化。
func contains67(text, raw string) bool {
	if encoded67(text, raw) || embedded67(text, raw) {
		return true
	}
	if !utf8.ValidString(raw) || len(raw) > 256 {
		return false
	}
	// 逐字符反解，混合转义也应与分隔符一起归一。
	if strings.ContainsAny(text, "%\\") {
		text = escapedByte67.ReplaceAllStringFunc(text, decodeByte67)
		if encoded67(text, raw) {
			return true
		}
	}
	compact := separators67.Replace(raw)
	flat := separators67.Replace(text)
	if len(compact) < 6 {
		return false
	}
	// 支持掩码宽度和被遮部分长度不同，保留的首尾必须都对得上。
	if strings.Contains(flat, compact) || compact != raw && encoded67(text, compact) {
		return true
	}
	return partial67(flat, compact)
}

// partial67 要求首尾均与本次合成标记一致。
func partial67(flat, compact string) bool {
	for _, v := range masked67.FindAllString(flat, -1) {
		parts := strings.FieldsFunc(v, func(r rune) bool { return r < '0' || r > '9' })
		if strings.HasPrefix(compact, parts[0]) && strings.HasSuffix(compact, parts[1]) && len(parts[0])+len(parts[1]) < len(compact) {
			return true
		}
	}
	return false
}

// encoded67 兼顾标准、网址安全、去尾填充和大小写十六进制。
func encoded67(text, raw string) bool {
	b := []byte(raw)
	h := hex.EncodeToString(b)
	return strings.Contains(text, raw) || strings.Contains(text, h) || strings.Contains(text, strings.ToUpper(h)) ||
		strings.Contains(text, base64.RawStdEncoding.EncodeToString(b)) || strings.Contains(text, base64.RawURLEncoding.EncodeToString(b))
}

// photo 从图像内容的三处抽取独立窗口，兼顾分块与整体编码的三字节对齐。
func (p *probe67) photo(body []byte) {
	if len(body) < 1024 {
		p.t.Fatal("随机图片过短")
	}
	for _, offset := range []int{96, len(body) / 2, len(body) - 150} {
		i := offset - offset%3
		p.markers["照片"+string(rune('A'+len(p.markers)))] = string(body[i : i+48])
	}
}

// scan 泄漏只报告固定类别，不能把命中样本再写进测试报告。
func (p *probe67) scan(channel, text string) {
	for kind, raw := range p.markers {
		if raw == "" || contains67(text, raw) {
			p.t.Errorf("%s 命中或缺少合成标记 %s", channel, kind)
		}
	}
}

// pgTool67 仅接收 OpenTest 测试连接，子进程不继承其他 PostgreSQL 参数或真实切换开关。
func pgTool67(t *testing.T, tool string, args ...string) *exec.Cmd {
	u, err := url.Parse(os.Getenv("PLAT_TEST_DSN"))
	if err != nil || u.Scheme != "postgres" || u.Hostname() != "127.0.0.1" || u.Path != "/plat_test" || u.Port() == "" || u.User.Username() == "" {
		t.Fatal("需要显式回环专库")
	}
	secret, _ := u.User.Password()
	cmd := exec.CommandContext(t.Context(), tool, args...)
	cmd.Env = []string{"PGHOST=" + u.Hostname(), "PGPORT=" + u.Port(), "PGUSER=" + u.User.Username(), "PGPASSWORD=" + secret,
		"PGDATABASE=plat_test", "PGSSLMODE=disable", "PGCONNECT_TIMEOUT=5", "PGPASSFILE=/dev/null"}
	return cmd
}

// database 一次只读导出本例模式所有表，覆盖 JSON、文本、事件和审计，原始内容不落盘。
func (p *probe67) database() {
	db, schema := guardDB14(p.t, p.f)
	var total int
	ensure(p.t, db.QueryRowContext(p.t.Context(), `SELECT count(*) FROM pg_tables WHERE schemaname=$1`, schema).Scan(&total))
	dump, err := pgTool67(p.t, "pg_dump", "-w", "-a", "-n", schema).Output()
	if err != nil {
		p.t.Fatal("测试模式只读导出失败")
	}
	defer clear(dump)
	// COPY 区段必须与目录一致，空或残缺输出不能作为零泄漏证据。
	count := bytes.Count(dump, []byte("\nCOPY "))
	if count == 0 || count != total || !bytes.Contains(dump, []byte(".hcm_event (")) {
		p.t.Fatal("导出表清单缺失")
	}
	p.scan("数据库", string(dump))
	p.scan("二进制列中的可读内容", readable67(dump))
	p.t.Logf("已扫描隔离模式 %d 张表，含事件和查阅", count)
}

// readable67 还原 PostgreSQL COPY 的十六进制 bytea，避免漏过其中的 JSON、遮挡或二次编码。
func readable67(dump []byte) string {
	var text strings.Builder
	for cell := range bytes.FieldsSeq(dump) {
		if !bytes.HasPrefix(cell, []byte(`\\x`)) {
			continue
		}
		raw, err := hex.DecodeString(string(cell[3:]))
		if err == nil {
			text.Write(raw)
			text.WriteByte('\n')
		}
		clear(raw)
	}
	return text.String()
}

// TestPER0067Export 真事务只向获准手机行交付，撤权以后同批原值也必须消失。
func TestPER0067Export(t *testing.T) {
	f := records67(t)
	f.export(t, true)
	f.export(t, false)
	f.verify(0)
	f.exportEvents(t)
}

// recordsLab67 在专库同一企业和登录绑定下复用真实的导出、审计与清除入口。
type recordsLab67 struct {
	*probe67                     // 共用扫描器。
	ctx      context.Context     // 当前系统身份。
	store    data.SecretRepo     // 真实密封及授权回调。
	batch    *ent.HcmPerBatch    // 已持久受理的批次。
	phone    data.ExportPhoneRow // 实际资料版。
	id       data.SecretRead     // 恢复演练用原引用。
}

// records67 建立后台锁及资料访问所需的合成绑定，不启用实际导出服务。
func records67(t *testing.T) *recordsLab67 {
	f := &recordsLab67{probe67: observe67(t, &fixture{db: startDB(t)}), ctx: viewer.NewSystemViewerContext(t.Context())}
	db, ctx := f.f.db.Client, f.ctx
	db.HcmTenantGuard.Create().SetID(1).ExecX(ctx)
	db.HcmBook.Create().SetID(2).SetTenantID(1).SetCode("TEST").SetName("合成").SetTimeZone("UTC").ExecX(ctx)
	db.User.Create().SetID(7).SetTenantID(1).SetUsername("synthetic").ExecX(ctx)
	db.Membership.Create().SetID(3).SetTenantID(1).SetUserID(7).ExecX(ctx)
	db.HcmAccountEpoch.Create().SetID(7).ExecX(ctx)
	db.HcmPersonBinding.Create().SetID(9).SetUserID(7).SetPersonKey("synthetic").SetBoundAt(time.Now()).SetEvidenceRef("test").ExecX(ctx)
	// 复用原件夹具的逐份期限判断；恢复演练会单独注入到期结论。
	guard := &originals21{}
	f.store = data.SecretRepo{DB: db, Keys: f.keys(), Session: roles.Actor{TenantID: 1, BookID: 2, UserID: 7, MembershipID: 3},
		Uses: data.UseGuard{Clock: guard, Scopes: guard.scopes}}
	f.seedBatch()
	f.writeRecords()
	return f
}

// keys 每用途一把随机密钥，并把原始二进制加入禁出清单。
func (p *probe67) keys() *data.SecretKeys {
	var keys []data.SecretKey
	var match [32]byte
	rand.Read(match[:])
	p.markers["匹配密钥"] = string(match[:])
	// 不同用途不能借用另一用途的密钥。
	for _, item := range []string{"PHONE", "CARD", "ID", "SALARY"} {
		k := per.EnvelopeKeys{Tenant: 1, Version: 1, MatchKey: match}
		rand.Read(k.SealKey[:])
		k.SealCheck, k.MatchCheck = k.Checks()
		p.markers[item+"密钥"] = string(k.SealKey[:])
		keys = append(keys, data.SecretKey{Item: item, Keys: k})
	}
	defer clear(keys)
	ring, err := data.NewSecretKeys(keys)
	ensure(p.t, err)
	return ring
}

// seedBatch 独立持久化受理依据、租约与快照，后台必须重新核实。
func (f *recordsLab67) seedBatch() {
	db := f.store.DB
	cmd := db.HcmCommand.Create().SetTenantID(1).SetBookID(2).SetActorKey("user:7:member:3:epoch:1").SetActionCode("PER_EXPORT").
		SetObjectKey("roster").SetRequestKey(rand.Text()).SetRequestDigest(strings.Repeat("b", 64)).SetTraceID(rand.Text()).SetOutcome("ACCEPTED").SetResultRef("EXPORT").SaveX(f.ctx)
	f.batch = db.HcmPerBatch.Create().SetTenantID(1).SetBookID(2).SetKind("EXPORT").SetOwnerID(7).SetBindingID(9).SetCommandID(cmd.ID).
		SetSnapshotVersion(7).SetScopeDigest(strings.Repeat("a", 64)).SetDigest(cmd.RequestDigest).SetCriteria([]byte(`{"version":1}`)).
		SetState("PROCESSING").SetLeaseUntil(time.Now().Add(5 * time.Minute)).SetExpiresAt(time.Now().Add(time.Hour)).SaveX(f.ctx)
}

// writeRecords 以各自独立的用途写入资料和手机现值，不把卡证与工资送入导出。
func (f *recordsLab67) writeRecords() {
	f.markers["ID"], f.markers["CARD"] = randomDigits67(18), randomDigits67(19)
	f.markers["PHONE"], f.markers["SALARY"] = "1"+randomDigits67(10), randomDigits67(8)+"."+randomDigits67(2)
	tx, err := f.store.DB.Tx(f.ctx)
	ensure(f.t, err)
	defer cleanup.Finish(tx.Rollback)
	_, err = roles.LockPersonnel(f.ctx, tx, f.store.Session, roles.AccountOperation{})
	ensure(f.t, err)
	// 分离用途和凭证，保留一份能够实际查阅的证件供恢复后拒读。
	f.id = data.SecretRead{Ref: f.write(tx, "ID", "id"), Book: 2, Scope: "id", User: 7, Binding: 9, Purpose: "DETAIL"}
	f.write(tx, "CARD", "card")
	f.write(tx, "SALARY", "salary")
	ref := f.write(tx, "PHONE", "profile:217:PHONE")
	row := tx.HcmPerProfile.Create().SetTenantID(1).SetFieldCode("PHONE").SetPersonID(17).SetEdition(3).
		SetActiveFrom(time.Now().Add(-time.Minute)).SetCommandID(f.batch.CommandID).SetSecretID(ref.ID).SaveX(f.ctx)
	tx.HcmPerRetention.Update().Where(hcmperretention.SecretID(ref.ID)).SetEmploymentID(217).SetProfileID(row.ID).ExecX(f.ctx)
	f.phone = data.ExportPhoneRow{Ref: ref, Person: 17, Work: 217, Company: "synthetic", Profile: row.ID, Edition: row.Edition, Version: row.Version}
	ensure(f.t, tx.Commit())
}

// write 每份值只经正式仓储加密保存。
func (f *recordsLab67) write(tx *ent.Tx, item, scope string) data.SecretRef {
	u := data.SecretUse{Tenant: 1, Book: 2, Company: "synthetic", Subject: "subject", Command: f.batch.CommandID, Scope: scope}
	w := data.SecretWrite{Use: u, Item: item, Plain: []byte(f.markers[item])}
	defer clear(w.Plain)
	if item == "ID" {
		w.Kind = "PASSPORT"
	}
	if item == "PHONE" {
		w.Use.Person = 17
	}
	ref, err := f.store.Write(f.ctx, tx, w)
	ensure(f.t, err)
	return ref
}

// export 在原批持锁时用合成的逐行授权结果分别验准出、拒绝和提交后清空。
func (f *recordsLab67) export(t *testing.T, grant bool) {
	tx, err := f.store.DB.Tx(f.ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	_, err = roles.LockPersonnelJob(f.ctx, tx, f.batch, func(context.Context, *ent.Tx) ([]uint32, error) { return []uint32{7}, nil })
	ensure(t, err)
	f.authorize(tx, grant)
	// 按固定批次顺序比对交付内容。
	// 非手机引用不得交给授权回调，也不能借用同一行的许可。
	forbidden := f.phone
	forbidden.Ref = f.id.Ref
	out, err := f.store.ExportPhones(f.ctx, tx, f.batch, []data.ExportPhoneRow{f.phone, forbidden})
	ensure(t, err)
	if len(out) != 2 || len(out[1].Bytes()) != 0 || grant && string(out[0].Bytes()) != f.markers["PHONE"] || !grant && len(out[0].Bytes()) != 0 {
		t.Fatal("导出内容与逐行许可不符")
	}
	ensure(t, tx.Commit())
	if len(out[0].Bytes()) != 0 {
		t.Fatal("提交后仍持有临时号码")
	}
}

// authorize 只为同一原批和同一工作返回合成授权结果。
func (f *recordsLab67) authorize(tx *ent.Tx, grant bool) {
	f.store.AuthorizeExport = func(_ context.Context, current *ent.Tx, q data.PhoneExportCheck) (map[data.ExportPhoneRow]bool, error) {
		if current != tx || q.Batch != f.batch.ID || q.Binding != 9 || q.Purpose != "EXPORT" || len(q.Rows) != 1 || q.Rows[0] != f.phone {
			return nil, roles.ErrForbidden
		}
		return map[data.ExportPhoneRow]bool{f.phone: grant}, nil
	}
}

// exportEvents 汇总查阅不能混入单件查阅，也不能丢失任务跟踪号。
func (f *recordsLab67) exportEvents(t *testing.T) {
	traces := f.traces()
	events := f.store.DB.HcmEvent.Query().Order(ent.Asc("id")).AllX(f.ctx)
	if len(events) != 2 || events[0].TraceID == events[1].TraceID {
		t.Fatal("两次导出查阅不独立")
	}
	for i, e := range events {
		var d struct {
			Granted int // 许可行数。
		}
		ensure(t, json.Unmarshal(e.Details, &d))
		if e.EventCode != "PER_EXPORT_READ" || e.CommandID == nil || *e.CommandID != f.batch.CommandID || d.Granted != 1-i || !traces[e.TraceID] {
			t.Fatal("汇总审计不匹配")
		}
	}
}
