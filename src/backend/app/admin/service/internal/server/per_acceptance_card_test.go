// C07 与 P10：预掩码卡尾号只随名册详情按同一授权显示，备注、列表、导出、越权和异常记录均不泄露原值。
package server_test

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"

	// 合成卡只用标准库在测试内加密与核对，密钥不离开内存。
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	// 签认记录的存储列只在隔离库内核对，规则号和人员均不取自请求。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/pkg/entgo/viewer"
)

// c07Card 测试专用的合成卡样本：明文和一次性密钥只在内存，磁盘仅保留认证加密后的密文。
type c07Card struct {
	tail   string // 独立签认的预掩码尾号，四位数字
	origin string // 合成原值，仅在测试内存用于解密核对
	key    []byte // 标准库随机生成的一次性密钥
	ref    string // 密文字节的摘要，写入签认记录
	path   string // 隔离临时目录中的密文文件
}

// c07Env 同一根夹具下的合成卡、签认记录和获权目标，供连续断言共用。
type c07Env struct {
	a      *approvalEnv // 真实目录、直授和登录会话
	spec   object       // 入职回执，含观察业务日
	card   *c07Card     // 只在测试内存持有密钥的合成卡
	record object       // 独立签认记录的规格
	key    string       // 按账套和稳定人员编号固定的规则号
	target object       // 名册详情目标，含当前快照
}

// TestPERAcceptanceC07MaskedNote 预掩码卡尾号只在名册详情按同一授权显示，其余入口和异常来源均不得带出。
func TestPERAcceptanceC07MaskedNote(t *testing.T) {
	c07WithCard(t)
	c07WithoutCard(t)
}

// c07WithCard 同一授权明确含卡掩码时，依次核对不显示、显示、拒绝、导出、持久、异常和撤权。
func c07WithCard(t *testing.T) {
	t.Helper()
	e := c07Session(t)
	e.target = e.retarget(t)
	c07Unrelated(t, e)
	c07Shown(t, e)
	c07RejectWrites(t, e)
	c07ExportNoTail(t, e)
	c07NoteEdit(t, e)
	c07Tampered(t, e)
	c07Revoked(t, e)
}

// c07Session 经真实目录和直授明确声明卡字段只可掩码查看，再建立一名实际生效的在职人员。
func c07Session(t *testing.T) *c07Env {
	t.Helper()
	a := approvalAt(t, c07Items, "4001")
	material62(t, a)
	id := rosterExportReaderID(t, a)
	perDirect(t, a.fixture, id, "roster")
	perDirect(t, a.fixture, id, "note")
	perDirect(t, a.fixture, id, "export")
	spec := onboardFixture(t, a)
	out := executionReady(t, a)
	authorizeOnboard(t, a, spec)
	approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	return c07Ready(t, a, spec)
}

// c07Items 名册事项明确声明卡字段仅可掩码查看，文件事项沿用普通名册导出。
func c07Items(items []object) []object {
	items = rosterExportItems(items)
	// 循环只在内存中逐项核对事项，不含查询。
	for _, item := range items {
		// 只调整名册事项本身，其他事项的字段用途保持不变。
		if item["id"] == "per.roster" {
			item["profile"].(object)["fields"].(object)["card"] = []string{"masked"}
		}
	}
	return items
}

// c07Ready 入职实际生效后生成合成卡，规则号只由十进制账套和人员编号组成。
func c07Ready(t *testing.T, a *approvalEnv, spec object) *c07Env {
	t.Helper()
	verifyOnboard(t, a)
	card := newC07Card(t)
	card.seal(t, t.TempDir())
	person := a.db.Client.HcmPerPerson.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	book, id := fmt.Sprint(a.book.ID), fmt.Sprint(person.ID)
	record := object{"bookId": book, "store": a.store, "personId": id, "secretRef": card.ref, "keyVersion": "card-v1", "tail": card.tail}
	return &c07Env{a: a, spec: spec, card: card, record: record, key: "card-" + book + "-" + id}
}

// c07Random 取标准库的密码学随机字节，密钥和随机数都只在测试内存使用。
func c07Random(t *testing.T, size int) []byte {
	t.Helper()
	raw := make([]byte, size)
	_, err := rand.Read(raw)
	ensure(t, err)
	return raw
}

// newC07Card 生成仅用于测试的合成卡样本：尾号每次随机，原值只存在于内存。
func newC07Card(t *testing.T) *c07Card {
	t.Helper()
	raw := c07Random(t, 2)
	tail := fmt.Sprintf("%04d", (int(raw[0])<<8|int(raw[1]))%10000)
	return &c07Card{tail: tail, origin: "test-only-not-a-card-" + tail, key: c07Random(t, 32)}
}

// seal 用一次性随机密钥做认证加密，只有密文写入隔离临时目录，并记下密文摘要。
func (c *c07Card) seal(t *testing.T, dir string) {
	t.Helper()
	gcm := c.cipher(t)
	nonce := c07Random(t, gcm.NonceSize())
	raw := gcm.Seal(nonce, nonce, []byte(c.origin), nil)
	c.ref = fmt.Sprintf("%x", sha256.Sum256(raw))
	c.path = filepath.Join(dir, c.ref+".bin")
	ensure(t, os.WriteFile(c.path, raw, 0600))
}

// cipher 以内存中的一次性密钥构造认证加密器，生产代码始终不持有该密钥。
func (c *c07Card) cipher(t *testing.T) cipher.AEAD {
	t.Helper()
	block, err := aes.NewCipher(c.key)
	ensure(t, err)
	gcm, err := cipher.NewGCM(block)
	ensure(t, err)
	return gcm
}

// open 回读密文，先核对摘要再解密，任何改动都会使认证加密解密失败。
func (c *c07Card) open(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(c.path)
	ensure(t, err)
	// 摘要与签认记录不一致说明密文在落盘后被改动。
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != c.ref {
		t.Fatal("密文摘要与签认记录不一致")
	}
	gcm := c.cipher(t)
	plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], nil)
	ensure(t, err)
	return string(plain)
}

// intact 回读并解密密文，核对原值与编辑前完全一致。
func (c *c07Card) intact(t *testing.T) {
	t.Helper()
	if c.open(t) != c.origin {
		t.Fatal("密文解密后的原值与编辑前不一致")
	}
}

// c07Tail 读取名册行的卡尾号，未返回或空串均视为没有值。
func c07Tail(row object) string {
	tail, _ := row["cardTail"].(string)
	return tail
}

// c07Absent 响应正文不得含任一给定内容，失败时不回显正文。
func c07Absent(t *testing.T, out object, secrets ...string) {
	t.Helper()
	raw, err := json.Marshal(out)
	ensure(t, err)
	// 循环只在内存中逐项核对，不含查询。
	for _, secret := range secrets {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatal("响应正文带出了不应出现的卡相关内容")
		}
	}
}

// noRaw 详情可以显示掩码尾号，但绝不能带出合成原值或密文摘要。
func (c *c07Card) noRaw(t *testing.T, out object) {
	t.Helper()
	c07Absent(t, out, c.origin, c.ref)
}

// noTail 列表、备注、导出和被拒的响应连掩码尾号也不能带出。
func (c *c07Card) noTail(t *testing.T, out object) {
	t.Helper()
	c07Absent(t, out, c.origin, c.ref, "****"+c.tail)
}

// retarget 从真实首屏取得当前可见行的详情目标，快照随备注写入和重新登录更新。
func (e *c07Env) retarget(t *testing.T) object {
	t.Helper()
	return noteInput(t, e.a, e.spec["arrivalDate"])["target"].(object)
}

// detail 详情须成功返回，并核对唯一可见行是否带出掩码尾号。
func (e *c07Env) detail(t *testing.T, shown bool) {
	t.Helper()
	got := e.a.reader.call(t, rosterPath+"detail", e.target, 200)
	tail := c07Tail(oneRoster(t, got))
	// 显示时必须是四个掩码字符加四位数字，其余情况一律为空。
	if (shown && tail != "****"+e.card.tail) || (!shown && tail != "") {
		t.Fatal("名册详情的卡尾号与预期不符")
	}
	e.card.noRaw(t, got)
}

// refused 同范围记录异常时详情必须封闭失败，正文不得带出尾号、原值或密文摘要。
func (e *c07Env) refused(t *testing.T) {
	t.Helper()
	srv := httptest.NewServer(e.a.reader.http)
	defer srv.Close()
	code, out := personnelPost(srv, e.a.reader.token, rosterPath+"detail", e.target)
	// 助手失败时保留的状态 0 不构成拒绝证据。
	if code < 400 {
		t.Fatalf("异常签认记录未被拒绝，实际状态 %d", code)
	}
	e.card.noTail(t, out)
}

// damage 直接改动已登记记录的存储列，用于模拟当日失效或摘要异常。
func (e *c07Env) damage(t *testing.T, change func(*ent.HcmPerPolicyUpdate) *ent.HcmPerPolicyUpdate) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	change(e.a.db.Client.HcmPerPolicy.Update().Where(hcmperpolicy.Kind("APPROVAL"), hcmperpolicy.PolicyKey(e.key))).ExecX(ctx)
}

// c07Replace 清除同键旧记录后登记一份新的签认记录，规则号仍只由账套和人员决定。
func c07Replace(t *testing.T, e *c07Env, record object) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	e.a.db.Client.HcmPerPolicy.Delete().Where(hcmperpolicy.Kind("APPROVAL"), hcmperpolicy.PolicyKey(e.key)).ExecX(ctx)
	e.a.policy(t, "APPROVAL", e.key, record)
}

// c07Changed 复制签认记录并只改动一个字段。
func c07Changed(e *c07Env, key, value string) object {
	record := maps.Clone(e.record)
	record[key] = value
	return record
}

// c07Unrelated 尚未签认、范围不符或当日已失效的记录都不显示尾号，详情照常返回。
func c07Unrelated(t *testing.T, e *c07Env) {
	t.Helper()
	e.detail(t, false)
	c07Replace(t, e, c07Changed(e, "store", "S2"))
	e.detail(t, false)
	c07Replace(t, e, c07Changed(e, "bookId", "999"))
	e.detail(t, false)
	c07Replace(t, e, e.record)
	c07Expire(t, e)
	e.detail(t, false)
	c07Replace(t, e, e.record)
}

// c07Expire 让签认记录在观察业务日当天零时失效。
func c07Expire(t *testing.T, e *c07Env) {
	t.Helper()
	day, err := time.Parse(time.DateOnly, e.spec["arrivalDate"].(string))
	ensure(t, err)
	e.damage(t, func(u *ent.HcmPerPolicyUpdate) *ent.HcmPerPolicyUpdate { return u.SetValidUntil(day) })
}

// c07Shown 记录已签认且授权含卡掩码时，只有名册详情带出掩码尾号，列表不带。
func c07Shown(t *testing.T, e *c07Env) {
	t.Helper()
	e.target = e.retarget(t)
	e.card.noTail(t, rosterQuery(t, e.a.reader, e.target["query"].(object)))
	e.detail(t, true)
}

// c07RejectWrites 掩码占位值写回和按卡原值排序均被拒绝，备注与人员版本保持不变。
func c07RejectWrites(t *testing.T, e *c07Env) {
	t.Helper()
	in := noteInput(t, e.a, e.spec["arrivalDate"])
	in["note"] = "****" + e.card.tail
	e.card.noTail(t, e.a.reader.call(t, rosterPath+"note", in, 400))
	c07DenySort(t, e, "card")
	c07DenySort(t, e, "cardTail")
	person := e.a.db.Client.HcmPerPerson.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	// 两次被拒的写入都不能推进人员版本或写入备注。
	if person.Version != 1 || person.Note != nil || e.a.db.Client.HcmPerNote.Query().ExistX(viewer.NewSystemViewerContext(t.Context())) {
		t.Fatal("被拒的写入仍改变了备注或人员版本")
	}
}

// c07DenySort 卡字段无论用目录名还是响应名都不能作为原值排序键，计数也不泄露。
func c07DenySort(t *testing.T, e *c07Env, field string) {
	t.Helper()
	e.card.noTail(t, e.a.reader.call(t, rosterPath+"list", object{"day": e.spec["arrivalDate"], "orderBy": field}, 403))
}

// c07ExportNoTail 卡列不能签发导出，越权下载被拒，获权下载的普通名册文件也不含尾号。
func c07ExportNoTail(t *testing.T, e *c07Env) {
	t.Helper()
	srv := httptest.NewServer(e.a.reader.http)
	defer srv.Close()
	claim := exportClaim{server: srv, token: e.a.reader.token}
	q := rosterExportQuery(t, e.a, e.spec)
	c07ExportRefused(t, claim, q, "cardTail")
	c07ExportRefused(t, claim, q, "card")
	created := rosterExportCreate(t, srv, claim.token, q)
	// 生成资格不含下载资格，原批次凭证不能绕过独立授权。
	denied := exportPost(srv, claim.token, rosterExportDownloadPath, rosterExportDownloadBody(created))
	requireExportRefused(t, denied, "无下载权")
	e.card.noTail(t, denied.body)
	perDirect(t, e.a.fixture, rosterExportReaderID(t, e.a), "export_download")
	rosterExportCheckWorkbook(t, rosterExportDownload(t, srv, claim.token, created), created)
}

// c07ExportRefused 指定卡相关列的导出请求必须被拒绝，且不产生批次或文件。
func c07ExportRefused(t *testing.T, claim exportClaim, q object, field string) {
	t.Helper()
	got := exportPost(claim.server, claim.token, exportCreatePath, rosterExportBody(q, []string{"staffNo", field}))
	// 助手失败时保留的状态 0 不构成拒绝证据，受理成功会给出批次号。
	if got.code < 400 || got.body["batchId"] != nil {
		t.Fatalf("卡列 %s 被当作可导出列受理，实际状态 %d", field, got.code)
	}
}

// c07NoteEdit 备注响应不带尾号，重登后详情仍显示同一尾号，原密文与解密后的原值保持一致。
func c07NoteEdit(t *testing.T, e *c07Env) {
	t.Helper()
	saved := e.a.reader.call(t, rosterPath+"note", noteInput(t, e.a, e.spec["arrivalDate"]), 200)
	e.card.noTail(t, saved)
	// 备注按新内容保存，工作备注只推进一次。
	if saved["note"] != "交接确认" || saved["version"] != "1" {
		t.Fatal("备注未按新内容保存或工作备注版本不符")
	}
	// 重建服务并重新登录，旧快照不再沿用，须从首屏重新进入详情。
	restartPersonnel(t, e.a.reader)
	e.target = e.retarget(t)
	e.detail(t, true)
	e.card.intact(t)
	c07Stored(t, e)
}

// c07Stored 回读隔离库：工作备注已密封，签认记录摘要、正文、批准引用和直授原件均未被触动。
func c07Stored(t *testing.T, e *c07Env) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), e.a.db.Client
	note := soleNote12(t, e.a)
	// 用重登后的获权名册回读正文，确认密文仍归属原工作。
	shown := oneRoster(t, rosterQuery(t, e.a.reader, object{"day": e.spec["arrivalDate"]}))
	if note.EmploymentID != db.HcmPerEmployment.Query().OnlyIDX(ctx) || shown["note"] != "交接确认" || shown["version"] != "1" {
		t.Fatal("重登后工作备注归属、正文或版本不符")
	}
	row := db.HcmPerPolicy.Query().Where(hcmperpolicy.Kind("APPROVAL"), hcmperpolicy.PolicyKey(e.key)).OnlyX(ctx)
	_, sum := digestSpec(t, e.record)
	// 签认记录的摘要与批准引用保持原值。
	if row.Digest != sum || row.ApprovalRef != "proof-"+e.key {
		t.Fatal("签认记录在备注写入后不符")
	}
	// 正文按对象比较，不受 JSONB 键序与空白的影响。
	stored := object{}
	if json.Unmarshal(row.Spec, &stored) != nil || !reflect.DeepEqual(stored, e.record) {
		t.Fatal("签认记录正文在备注写入后发生变化")
	}
	requireExportGrantActive(t, e.a, "per.roster")
}

// c07Tampered 同范围记录的尾号、摘要文本、字段类型或字段集合不合规，以及存储摘要异常时，详情一律封闭失败。
func c07Tampered(t *testing.T, e *c07Env) {
	t.Helper()
	c07Tamper(t, e, func(s object) { s["tail"] = e.card.tail + "0" })
	c07Tamper(t, e, func(s object) { s["secretRef"] = e.card.ref[:63] + "G" })
	c07Tamper(t, e, func(s object) { s["bookId"] = e.a.book.ID })
	c07Tamper(t, e, func(s object) { s["extra"] = "x" })
	e.damage(t, func(u *ent.HcmPerPolicyUpdate) *ent.HcmPerPolicyUpdate { return u.SetDigest(strings.Repeat("0", 64)) })
	e.refused(t)
	c07Replace(t, e, e.record)
	e.detail(t, true)
}

// c07Tamper 以格式被篡改的同范围记录替换核准记录，摘要随正文重算，只有格式本身不合规。
func c07Tamper(t *testing.T, e *c07Env, change func(object)) {
	t.Helper()
	record := maps.Clone(e.record)
	change(record)
	c07Replace(t, e, record)
	e.refused(t)
}

// c07Revoked 收回名册直授后详情和列表立即被拒，同一账号重新登录也不能再取得尾号。
func c07Revoked(t *testing.T, e *c07Env) {
	t.Helper()
	revokeExportItem(t, e.a, "per.roster")
	e.card.noTail(t, e.a.reader.call(t, rosterPath+"detail", e.target, 403))
	e.card.noTail(t, e.a.reader.call(t, rosterPath+"list", object{"day": e.spec["arrivalDate"]}, 403))
	again := perLoginHTTP(t, e.a.reader, e.a.reader.login)
	e.card.noTail(t, again.call(t, rosterPath+"detail", e.target, 403))
}

// c07WithoutCard 目录未声明卡掩码时，即使存在同范围的签认记录，详情也不返回尾号。
func c07WithoutCard(t *testing.T) {
	t.Helper()
	a, spec := liveRoster(t)
	e := c07Ready(t, a, spec)
	c07Replace(t, e, e.record)
	e.target = e.retarget(t)
	e.detail(t, false)
}
