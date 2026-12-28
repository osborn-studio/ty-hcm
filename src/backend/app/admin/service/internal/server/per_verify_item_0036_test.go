// 逐项核验经 HTTP 使用本次展示记录或密封说明，旧版和异人均不能借用。
package server_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// itemSeed36 为核验单补齐可解码表单、经办绑定和已核登记的锁内写入上下文。
type itemSeed36 struct {
	t   *testing.T      // 测试上下文
	ctx context.Context // 系统视图上下文
	tx  *ent.Tx         // 本次锁内事务
	o   *originals21    // 当前合成场景
	day time.Time       // 合成入职日
}

// prepareItem36 在真实核验单上准备当前表单和本人入口。
func prepareItem36(t *testing.T) *originals21 {
	t.Helper()
	o, _ := prepareVerify36(t)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), o.db.Client
	day := time.Date(2028, 2, 24, 0, 0, 0, 0, time.UTC)
	seed := &itemSeed36{t: t, ctx: ctx, o: o, day: day}
	// 同一企业锁和原单锁内一次性写入表单、登记和入口。
	ensure(t, roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		seed.tx = tx
		return seed.write()
	}).Err)
	o.d = db.HcmPerDocket.GetX(ctx, o.d.ID)
	return o
}

// write 锁内写当前表单、已核登记和本人只读入口。
func (s *itemSeed36) write() error {
	cur := s.tx.HcmPerDocket.GetX(s.ctx, s.o.d.ID)
	f := issueInput(s.t, s.o.approvalEnv, s.tx.HcmRevision.GetX(s.ctx, cur.RevisionID))
	if _, err := roles.LockPersonnel(s.ctx, s.tx, f.actor, roles.AccountOperation{}); err != nil {
		return err
	}
	// 表单必须带核准安排引用、照片依据及逐项字段版本。
	body, err := s.form(cur)
	if err != nil {
		return err
	}
	s.o.d = s.tx.HcmPerDocket.UpdateOneID(cur.ID).SetForm(body).SetEffectiveOn(s.day).AddVersion(1).SaveX(s.ctx)
	// 登记、入口与原单同一企业账套，供逐项结论和归属回查。
	return s.access()
}

// form 组装当前办理稿的受控字段、版本和照片比对依据。
func (s *itemSeed36) form(cur *ent.HcmPerDocket) ([]byte, error) {
	var raw map[string]any
	if err := json.Unmarshal(cur.Form, &raw); err != nil {
		return nil, err
	}
	// 姓名与证件号只为核验依据提供当前受控引用。
	name := data.Comparison{Asset: s.o.file.ID, Generation: 1, Value: data.SecretLink{ID: 9001, Tenant: 1, UID: "name-36", Item: "NAME"}, Scope: "scope-name"}
	idn := data.Comparison{Asset: s.o.file.ID, Generation: 1, Value: data.SecretLink{ID: 9002, Tenant: 1, UID: "id-36", Item: "ID"}, Scope: "scope-id"}
	raw["offer"], raw["revision"] = "41", cur.RevisionID
	raw["comparisons"] = map[per.PhotoField]data.Comparison{
		per.IDName: name, per.IDType: {Asset: s.o.file.ID, Generation: 1}, per.IDNumber: idn,
		per.IDExpiry: {Asset: s.o.file.ID, Generation: 1},
	}
	// 每一项保留当前字段版本，供代次和闸门核对。
	raw["fields"] = map[string]data.FormValue{
		"name": {Ref: 9001, Edition: 1, Source: "SELF"}, "phone": {Ref: 9004, Edition: 1, Source: "SELF"},
		"identity.kind": {Ref: 9005, Edition: 1}, "identity.number": {Ref: 9002, Edition: 1},
		"identity.expiry": {Ref: 9006, Edition: 1}, "identity.photo": {Ref: s.o.file.Secret, Edition: 1},
		"bank.name": {Ref: 9003, Edition: 1}, "bank.number": {Ref: 9003, Edition: 1},
		"bank.holder": {Ref: 9001, Edition: 1}, "bank.photo": {Ref: 9003, Edition: 1},
	}
	return json.Marshal(raw)
}

// access 为当前经办登记唯一已核登记和只读本人入口。
func (s *itemSeed36) access() error {
	binding := s.tx.HcmPersonBinding.GetX(s.ctx, s.o.d.OwnerBindingID)
	// 已核登记与原单同主体、同公司和同账套。
	reg := s.tx.HcmPerRegistration.Create().SetTenantID(s.o.d.TenantID).SetRegKey("reg-" + s.o.d.SubjectKey).
		SetSubjectKey(s.o.d.SubjectKey).SetCompanyKey(s.o.d.CompanyKey).SetIssueBookID(s.o.d.BookID).
		SetIssuerMember(s.o.d.OwnerMember).SetScopeDigest(strings.Repeat("c", 64)).SetBodyDigest(strings.Repeat("d", 64)).
		SetVerifiedRef("verified-36").SetCaseID(s.o.d.CaseID).SetState("VERIFIED").SaveX(s.ctx)
	// 入口账号绑定当前有效绑定，核验时为只读。
	s.tx.HcmPerEntryAccess.Create().SetTenantID(s.o.d.TenantID).SetBookID(s.o.d.BookID).SetCaseID(s.o.d.CaseID).
		SetRegistrationID(reg.ID).SetUserID(binding.UserID).SetMemberID(s.o.d.OwnerMember).SetEpoch(1).
		SetDedicated(false).SetState("READ_ONLY").SaveX(s.ctx)
	return nil
}

// itemTarget36 当前办理稿的页面版本。
func itemTarget36(t *testing.T, o *originals21) object {
	t.Helper()
	d := o.db.Client.HcmPerDocket.GetX(viewer.NewSystemViewerContext(t.Context()), o.d.ID)
	// 页面只提交规范十进制版本号，服务端自行定位单号。
	return object{"caseId": fmt.Sprint(d.CaseID), "revisionId": fmt.Sprint(d.RevisionID), "version": fmt.Sprint(d.Version), "fillEpoch": fmt.Sprint(d.FillEpoch)}
}

// itemRequest36 组装逐项核验请求，默认通过并已人工核对。
func itemRequest36(target object, item string, generation int32) object {
	q := object{"target": target, "requestId": rand.Text(), "item": item, "generation": generation, "pass": true, "verified": true}
	if item == "identity.expiry" {
		q["expired"] = false
	}
	return q
}

// viewKey36 取得当前证件原件的核验查阅键并确认已展示。
func viewKey36(t *testing.T, o *originals21) string {
	t.Helper()
	key := o.view36(t, o.viewTarget(), 200)
	o.shown36(t, o.viewTarget(), key, 200)
	return key
}

// TestPER0036ViewProofLookup 同一事务按当前原单、用户、绑定和原件版本回查展示凭据。
func TestPER0036ViewProofLookup(t *testing.T) {
	o := prepareItem36(t)
	key := viewKey36(t, o)
	// 当前凭据可回查，错误键被拒绝。
	checkProofLookup36(t, o, key)
	// 换图后旧件不再属于当前表单，旧凭据立即失效。
	o.photo(t)
	checkStaleProof36(t, o, key)
}

// checkProofLookup36 在只读事务内校验当前键、错键和回查条件。
func checkProofLookup36(t *testing.T, o *originals21, key string) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	d := o.db.Client.HcmPerDocket.GetX(ctx, o.d.ID)
	q := proofQuery36(t, o, d, key)
	tx, err := o.db.Client.Tx(ctx)
	ensure(t, err)
	// 查询条件只由当前原单和绑定重建。
	_, err = roles.LockPersonnel(ctx, tx, q.Repo.Store.Session, roles.AccountOperation{})
	ensure(t, err)
	if id, err := data.ReadEntryViewProof(ctx, tx, q); err != nil || id <= 0 {
		t.Fatal("当前展示凭据未回查成功", err)
	}
	// 错键不能回查出任何记录。
	q.Key = "not-a-real-read-key"
	if _, err := data.ReadEntryViewProof(ctx, tx, q); err == nil {
		t.Fatal("错误查阅键通过回查")
	}
	ensure(t, tx.Rollback())
}

// checkStaleProof36 换件后旧凭据不得再匹配当前办理稿。
func checkStaleProof36(t *testing.T, o *originals21, key string) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	d := o.db.Client.HcmPerDocket.GetX(ctx, o.d.ID)
	q := proofQuery36(t, o, d, key)
	tx, err := o.db.Client.Tx(ctx)
	ensure(t, err)
	defer func() { ensure(t, tx.Rollback()) }()
	// 旧件和新版本不能拼成有效凭据。
	_, err = roles.LockPersonnel(ctx, tx, q.Repo.Store.Session, roles.AccountOperation{})
	ensure(t, err)
	if _, err := data.ReadEntryViewProof(ctx, tx, q); err == nil {
		t.Fatal("换件后旧凭据仍可回查")
	}
}

// TestPER0036VerifyItemHTTP 照片派生项凭本次展示记录通过，重放不再写入。
func TestPER0036VerifyItemHTTP(t *testing.T) {
	o := prepareItem36(t)
	key := viewKey36(t, o)
	q := itemRequest36(itemTarget36(t, o), "name", 1)
	q["readKey"] = key
	got := o.reader.call(t, verifyPath+"item/verify", q, 200)
	// 重放同一请求回读原受理，不产生第二条结论。
	again := o.reader.call(t, verifyPath+"item/verify", q, 200)
	assertReplay36(t, got, again)
	if legacyCommand36(t, o, q).ActionCode != "PER_VERIFY_verify" {
		t.Fatal("逐项核验误用其他动作受理")
	}
	assertPassRow36(t, o)
	// 同号不同载荷必须拒绝，不能覆盖原结论。
	q["item"] = "identity.number"
	o.reader.call(t, verifyPath+"item/verify", q, 409)
	// 旧查阅键在版本变化后不能用于另一项。
	next := itemRequest36(itemTarget36(t, o), "identity.number", 1)
	next["readKey"] = key
	o.reader.call(t, verifyPath+"item/verify", next, 409)
}

// assertReplay36 重放回执必须保持原受理版本。
func assertReplay36(t *testing.T, first, again object) {
	t.Helper()
	if again["target"] == nil || first["target"] == nil || fmt.Sprint(again["target"]) != fmt.Sprint(first["target"]) {
		t.Fatal("重放未返回原受理版本")
	}
}

// assertPassRow36 通过记录必须带当前原件来源、命令和人工结论。
func assertPassRow36(t *testing.T, o *originals21) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	rows := o.db.Client.HcmPerReview.Query().OnlyX(ctx)
	want := fmt.Sprintf("ASSET/%d/%d", o.file.ID, o.file.Edition)
	// 查看记录和密封说明不混入人证证据外键。
	if rows.State != "PASSED" || rows.Verdict == nil || *rows.Verdict != "CONFIRMED" || rows.SourceKey == nil ||
		*rows.SourceKey != want || rows.CommandID <= 0 || rows.ProofID != nil {
		t.Fatalf("逐项通过记录缺少本次来源或凭据 source=%v want=%s", value36(rows.SourceKey), want)
	}
}

// TestPER0036VerifyItemReturn 退回必须逐项留因，并把本人待补交项交回。
func TestPER0036VerifyItemReturn(t *testing.T) {
	o := prepareItem36(t)
	key := viewKey36(t, o)
	q := itemRequest36(itemTarget36(t, o), "name", 1)
	// 退回不带通过和人工核实标记，说明写明补正原因。
	delete(q, "pass")
	delete(q, "verified")
	q["readKey"], q["explanation"] = key, "请补正姓名"
	o.reader.call(t, verifyPath+"item/verify", q, 200)
	ctx := viewer.NewSystemViewerContext(t.Context())
	row := o.db.Client.HcmPerReview.Query().OnlyX(ctx)
	if row.State != "RETURNED" || row.ReasonRef == nil || *row.ReasonRef <= 0 {
		t.Fatal("退回缺少密封说明或状态")
	}
	// 本人待补交项只开放被退回的照片派生字段。
	d := o.db.Client.HcmPerDocket.GetX(ctx, o.d.ID)
	if d.Stage != "SUPPLEMENT" || d.FillEpoch != o.d.FillEpoch+1 {
		t.Fatal("退回未转本项补交", d.Stage, d.FillEpoch, o.d.FillEpoch)
	}
}

// TestPER0036VerifyItemReturnNote 缺少说明的退回请求不落库。
func TestPER0036VerifyItemReturnNote(t *testing.T) {
	o := prepareItem36(t)
	q := itemRequest36(itemTarget36(t, o), "phone", 1)
	delete(q, "pass")
	delete(q, "verified")
	// 手机号退回同样必须写明原因。
	o.reader.call(t, verifyPath+"item/verify", q, 400)
}

// TestPER0036VerifyItemPhone 手机号只认本命令密封的电话核实说明。
func TestPER0036VerifyItemPhone(t *testing.T) {
	o := prepareItem36(t)
	q := itemRequest36(itemTarget36(t, o), "phone", 1)
	q["explanation"] = "已电话核实本人"
	o.reader.call(t, verifyPath+"item/verify", q, 200)
	ctx := viewer.NewSystemViewerContext(t.Context())
	row := o.db.Client.HcmPerReview.Query().OnlyX(ctx)
	if row.State != "PASSED" || row.ProofID != nil || row.ReasonRef == nil {
		t.Fatal("手机核验未保存密封说明凭据")
	}
	// 说明必须按本次核验命令密封，不能借用上传命令。
	note := o.db.Client.HcmPerSecret.GetX(ctx, *row.ReasonRef)
	if note.Item != "REASON" || note.CommandID == nil || *note.CommandID != row.CommandID || note.Cipher == nil {
		t.Fatal("电话说明未按本次核验命令密封")
	}
	// 缺说明或带查阅键都不能冒充手机核实。
	next := itemRequest36(itemTarget36(t, o), "phone", 1)
	o.reader.call(t, verifyPath+"item/verify", next, 400)
	next = itemRequest36(itemTarget36(t, o), "phone", 1)
	next["explanation"], next["readKey"] = "已电话核实本人", "not-a-real-read-key"
	o.reader.call(t, verifyPath+"item/verify", next, 400)
}

// TestPER0036VerifyItemRights 非当前经办即使有核验职责也不能逐项核验。
func TestPER0036VerifyItemRights(t *testing.T) {
	o := prepareItem36(t)
	key := viewKey36(t, o)
	// 独立审批人没有核验职责。
	q := itemRequest36(itemTarget36(t, o), "name", 1)
	q["readKey"] = key
	o.checker.call(t, verifyPath+"item/verify", q, 403)
	// 同店另一人有核验职责也不是本单当前经办。
	perDirect(t, o.fixture, o.checkerID(t), "verify")
	o.checker.call(t, verifyPath+"item/verify", itemRequest36(itemTarget36(t, o), "name", 1), 403)
}

// value36 只用于失败断言显示可空文本。
func value36(v *string) string {
	if v == nil {
		return "<nil>"
	}
	return *v
}

// checkerID 当前合成审批人的账号编号。
func (o *originals21) checkerID(t *testing.T) any {
	t.Helper()
	return o.db.Client.User.Query().Where(user.Username(o.checker.login["username"].(string))).OnlyIDX(viewer.NewSystemViewerContext(t.Context()))
}

// ensureOffer36 为旧合成夹具补上解码必需安排引用，返回是否由本次临时补充。
func ensureOffer36(t *testing.T, o *originals21) bool {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), o.db.Client
	d := db.HcmPerDocket.GetX(ctx, o.d.ID)
	var raw map[string]any
	ensure(t, json.Unmarshal(d.Form, &raw))
	if _, ok := raw["offer"]; ok {
		o.d = d
		return false
	}
	// 测试夹具没有正式安排密文，仅核验期间临时补引用解码。
	raw["offer"] = "41"
	body, err := json.Marshal(raw)
	ensure(t, err)
	o.d = db.HcmPerDocket.UpdateOneID(d.ID).SetForm(body).SetAllowedFields([]byte("[]")).AddVersion(1).SaveX(ctx)
	return true
}

// removeOffer36 核验完成后撤回临时安排引用，保持旧审批夹具路径不变。
func removeOffer36(t *testing.T, o *originals21) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), o.db.Client
	d := db.HcmPerDocket.GetX(ctx, o.d.ID)
	var raw map[string]any
	ensure(t, json.Unmarshal(d.Form, &raw))
	delete(raw, "offer")
	body, err := json.Marshal(raw)
	ensure(t, err)
	o.d = db.HcmPerDocket.UpdateOneID(d.ID).SetForm(body).AddVersion(1).SaveX(ctx)
}

// withVerifyForm36 临时补足表单安排引用执行核验，结束后按需移除。
func withVerifyForm36(t *testing.T, o *originals21, run func()) {
	t.Helper()
	added := ensureOffer36(t, o)
	run()
	if added {
		removeOffer36(t, o)
	}
}

// itemView36 一次 HTTP 查看并逐项通过的合成输入。
type itemView36 struct {
	t              *testing.T  // 测试上下文
	v              *intake0035 // 当前合成入职场景
	item           string      // 核验项目
	generation     int32       // 当前代次
	asset          int64       // 原件
	edition        int64       // 原件版本
	explanation    string      // 人工说明
	ownerConfirmed bool        // 已向本人核实无印名卡
}

// viewKeyForAsset36 查看指定原件并确认完整展示，返回本次查阅键。
func viewKeyForAsset36(t *testing.T, o *originals21, asset, edition int64) string {
	t.Helper()
	target := object{"caseId": fmt.Sprint(o.d.CaseID), "assetId": fmt.Sprint(asset), "edition": fmt.Sprint(edition)}
	// 先取本次查阅键，再确认已完整展示。
	view := o.reader.call(t, verifyPath+"material/view", target, 200)
	key := view["readKey"].(string)
	shown := object{"caseId": fmt.Sprint(o.d.CaseID), "assetId": fmt.Sprint(asset), "edition": fmt.Sprint(edition), "readKey": key}
	o.reader.call(t, verifyPath+"material/shown", shown, 200)
	return key
}

// run 查看原件、确认展示并逐项通过后回读最新页面版本。
func (q itemView36) run() {
	q.t.Helper()
	ctx, db := viewer.NewSystemViewerContext(q.t.Context()), q.v.db.Client
	withVerifyForm36(q.t, q.v.originals21, func() {
		// 先取本次查阅键，再按同一版本提交核验。
		key := viewKeyForAsset36(q.t, q.v.originals21, q.asset, q.edition)
		req := itemRequest36(itemTarget36(q.t, q.v.originals21), q.item, q.generation)
		req["readKey"] = key
		if q.explanation != "" {
			req["explanation"] = q.explanation
		}
		if q.ownerConfirmed {
			req["ownerConfirmed"] = true
		}
		// 持卡人通过须留下向本人核实无印名的方式。
		holderDefaults36(req, q.item)
		q.v.reader.call(q.t, verifyPath+"item/verify", req, 200)
	})
	q.v.d = db.HcmPerDocket.GetX(ctx, q.v.d.ID)
}

// holderDefaults36 为持卡人通过补上本人核实标记和说明，其余项目保持原请求。
func holderDefaults36(req object, item string) {
	if item != "bank.holder" {
		return
	}
	req["ownerConfirmed"] = true
	if _, ok := req["explanation"]; !ok {
		req["explanation"] = "已向本人核实持卡人无印名"
	}
}

// itemCall36 一次逐项核验 HTTP 调用；有原件时自动查看并确认。
type itemCall36 struct {
	t              *testing.T   // 测试上下文
	o              *originals21 // 当前合成原单
	item           string       // 核验项目
	generation     int32        // 页面代次
	asset          int64        // 原件，零表示无原件材料或电话
	edition        int64        // 原件版本
	pass           bool         // 通过或退回
	note           string       // 人工说明
	ownerConfirmed bool         // 已向本人核实无印名卡
}

// call 按当前页面版本执行核验并返回受理回执。
func (q itemCall36) call() object {
	q.t.Helper()
	var out object
	withVerifyForm36(q.t, q.o, func() {
		req := q.request()
		out = q.o.reader.call(q.t, verifyPath+"item/verify", req, 200)
	})
	ctx, db := viewer.NewSystemViewerContext(q.t.Context()), q.o.db.Client
	q.o.d = db.HcmPerDocket.GetX(ctx, q.o.d.ID)
	return out
}

// photoSpec36 七项照片对照字段与新入口项目键的对应。
var photoSpec36 = []struct {
	field per.PhotoField // 照片字段
	item  string         // 核验项目键
}{
	{per.IDName, "name"}, {per.IDType, "identity.kind"}, {per.IDNumber, "identity.number"},
	{per.IDExpiry, "identity.expiry"}, {per.CardBank, "bank.name"}, {per.CardNumber, "bank.number"}, {per.CardHolder, "bank.holder"},
}

// verifyAllItems36 用真实 HTTP 逐项查看并核验本单全部照片、证件、卡照和电话项。
func verifyAllItems36(t *testing.T, v *intake0035) {
	t.Helper()
	// 七项照片对照按当前比对代次逐项核验。
	verifyPhotoFields36(t, v)
	// 整张证件与卡照原件各核一次，手机号留密封说明。
	verifyWholeItems36(t, v)
}

// verifyPhotoFields36 七项照片对照逐项取当前原件和展示凭据。
func verifyPhotoFields36(t *testing.T, v *intake0035) {
	t.Helper()
	day := v.d.EffectiveOn.Format(time.DateOnly)
	for _, spec := range photoSpec36 {
		// 每项按当前比对版本定位原件和版本。
		j, err := data.CurrentPhoto(v.d, spec.field, day, "MANUAL")
		ensure(t, err)
		itemView36{t: t, v: v, item: spec.item, generation: int32(j.Generation), asset: j.Asset, edition: j.Edition}.run()
	}
}

// verifyWholeItems36 核验证件整件、卡照整件和手机号。
func verifyWholeItems36(t *testing.T, v *intake0035) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), v.db.Client
	var content data.FormContent
	ensure(t, json.Unmarshal(v.d.Form, &content))
	// 多面证件按当前原件首个文件和编辑版本核验整件。
	itemView36{t: t, v: v, item: "identity.photo", generation: 1, asset: content.Originals.Files[0].ID, edition: content.Originals.Files[0].Edition}.run()
	itemView36{t: t, v: v, item: "bank.photo", generation: 1, asset: content.Card.ID, edition: content.Card.Edition}.run()
	// 手机号只留经本次核验命令密封的电话核实说明。
	req := itemRequest36(itemTarget36(t, v.originals21), "phone", 1)
	req["explanation"] = "已电话核实本人"
	v.reader.call(t, verifyPath+"item/verify", req, 200)
	v.d = db.HcmPerDocket.GetX(ctx, v.d.ID)
}

// fullIntake36 准备带可读安排占位、写集合已收回的正式核验场景。
func fullIntake36(t *testing.T) *intake0035 {
	t.Helper()
	v := start0035(t)
	q := v.form0035(t)
	ensure(t, v.capture0035(q))
	// 正式提交后原单不再保留本人可写集合，并保留核准安排引用。
	var raw map[string]any
	ensure(t, json.Unmarshal(v.d.Form, &raw))
	raw["offer"] = "41"
	body, err := json.Marshal(raw)
	ensure(t, err)
	v.d = v.db.Client.HcmPerDocket.UpdateOneID(v.d.ID).SetForm(body).SetAllowedFields([]byte("[]")).AddVersion(1).SaveX(viewer.NewSystemViewerContext(t.Context()))
	return v
}

// clearOffer36 旧批准夹具没有可读安排密文，移除测试注入的占位安排。
func clearOffer36(t *testing.T, v *intake0035) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	var raw map[string]any
	ensure(t, json.Unmarshal(v.d.Form, &raw))
	delete(raw, "offer")
	body, err := json.Marshal(raw)
	ensure(t, err)
	v.d = v.db.Client.HcmPerDocket.UpdateOneID(v.d.ID).SetForm(body).AddVersion(1).SaveX(ctx)
}

// TestPER0036VerifyAllSubmit 新入口逐项核验全部项目后，正式送审闸门才放行。
func TestPER0036VerifyAllSubmit(t *testing.T) {
	v := fullIntake36(t)
	verifyAllItems36(t, v)
	ctx := viewer.NewSystemViewerContext(t.Context())
	if v.db.Client.HcmPerReview.Query().Where(hcmperreview.RevisionID(v.d.RevisionID), hcmperreview.State("PASSED")).CountX(ctx) != 10 {
		t.Fatal("逐项核验未覆盖全部必核项")
	}
	// 核验完整后原单才允许送审和批准。
	clearOffer36(t, v)
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	v.view(t, v.checker, sent)
	approvalConfirm(t, v.checker, approvalAction(sent, "APPROVE"))
}

// TestPER0036VerifyItemManual 识别或页面勾选不能代替人工核实，他人卡不能通过。
func TestPER0036VerifyItemManual(t *testing.T) {
	o := prepareItem36(t)
	key := viewKey36(t, o)
	// 未勾人工核实不能通过。
	q := itemRequest36(itemTarget36(t, o), "name", 1)
	delete(q, "verified")
	q["readKey"] = key
	o.reader.call(t, verifyPath+"item/verify", q, 400)
	// 明确他人卡即使有说明也只能退回。
	q = itemRequest36(itemTarget36(t, o), "bank.holder", 1)
	q["readKey"], q["otherOwner"], q["explanation"] = key, true, "已核为他人卡"
	o.reader.call(t, verifyPath+"item/verify", q, 400)
}

// request 按本次已展示的原件、逐项判断与说明生成提交请求。
func (q itemCall36) request() object {
	req := itemRequest36(itemTarget36(q.t, q.o), q.item, q.generation)
	if q.asset > 0 {
		req["readKey"] = viewKeyForAsset36(q.t, q.o, q.asset, q.edition)
	}
	// 退回时不带已核实和通过标记。
	if !q.pass {
		delete(req, "pass")
		delete(req, "verified")
	}
	if q.note != "" {
		req["explanation"] = q.note
	}
	if q.ownerConfirmed {
		req["ownerConfirmed"] = true
	}
	return req
}
