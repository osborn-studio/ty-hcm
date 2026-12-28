// 选账、原单与核验人沿用真实入职流程，不启用外部引擎。
package server_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/go-kratos/kratos/v2/transport"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/server"
	"go-wind-admin/app/admin/service/internal/service"
	"go-wind-admin/pkg/entgo/viewer"
)

// verification22 全程使用同一选账服务和登记。
type verification22 struct {
	*originals21                 // 当前原件和单据。
	card         per.Original    // 单独登记的合成工资卡。
	day          string          // 入职日。
	ctx          context.Context // 核验人登录态。
}

// setupVerification22 经办人独立取得 verify，普通审批人没有本单核验资格。
func setupVerification22(t *testing.T) *verification22 {
	t.Helper()
	return setupCatalog22(t, fieldCatalog13)
}

// setupCatalog22 分开核实证件与工资卡的查看范围。
func setupCatalog22(t *testing.T, catalog func([]object) []object) *verification22 {
	t.Helper()
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	a := approvalChecker(t, entryAt(t, personnelFixture(t, func(items []object) []object { return verifyCatalog22(catalog(items)) }), "4001", "upload", "withdraw", "verify"))
	o := &originals21{approvalEnv: a}
	o.platform.ApprovalViews = nil
	o.store = data.SecretRepo{DB: o.db.Client, Keys: verificationKeys22(t), Uses: data.UseGuard{Clock: o, Scopes: o.scopes}, Jobs: server.PersonnelMaterials().Jobs}
	o.platform.Materials = func(int64) data.SecretRepo { return o.store }
	// 在已启用两级资料矩阵的门店准备实际入职核验单。
	onboardFixture(t, a)
	day := time.Now().UTC().Format(time.DateOnly)
	a.completeEntryOn(t, true, day)
	o.d = docket0015(t, a, "entry", "registration")
	// 核验状态读取要求当前入职日，合成单补齐当天生效日和本人入口。
	at, err := time.Parse(time.DateOnly, day)
	ensure(t, err)
	o.d = o.db.Client.HcmPerDocket.UpdateOneID(o.d.ID).SetEffectiveOn(at).AddVersion(1).SaveX(viewer.NewSystemViewerContext(t.Context()))
	attachAccess22(t, o)
	o.photo(t)
	return &verification22{originals21: o, day: day, ctx: identity22(t, o.reader)}
}

// verifyCatalog22 为旧识别用例补齐逐项核验所需字段用途，不扩大权限范围。
func verifyCatalog22(items []object) []object {
	for _, row := range items {
		if row["action"] != "verify" {
			continue
		}
		fields := row["profile"].(object)["fields"].(object)
		for _, key := range []string{"phone", "identity.expiry", "bank.name", "bank.holder", "bank.number"} {
			fields[key] = []string{"read"}
		}
		// 原件用途沿用逐件核验口径，两类材料也按原件查看。
		for _, key := range []string{"identity.photo", "bank.photo", "registration", "materials"} {
			fields[key] = []string{"original"}
		}
	}
	return items
}

// attachAccess22 为旧夹具补当前登记和只读入口，使逐项核验能在原单锁内定位。
func attachAccess22(t *testing.T, o *originals21) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), o.db.Client
	binding := db.HcmPersonBinding.GetX(ctx, o.d.OwnerBindingID)
	// 已核登记与原单同主体、同公司和同账套。
	reg := db.HcmPerRegistration.Create().SetTenantID(o.d.TenantID).SetRegKey("reg-" + o.d.SubjectKey + "-" + fmt.Sprint(o.d.CaseID)).
		SetSubjectKey(o.d.SubjectKey).SetCompanyKey(o.d.CompanyKey).SetIssueBookID(o.d.BookID).SetIssuerMember(o.d.OwnerMember).
		SetScopeDigest(strings.Repeat("c", 64)).SetBodyDigest(strings.Repeat("d", 64)).SetVerifiedRef("verified-22").
		SetCaseID(o.d.CaseID).SetState("VERIFIED").SaveX(ctx)
	// 入口只读，当前账号绑定与原单经办一致。
	db.HcmPerEntryAccess.Create().SetTenantID(o.d.TenantID).SetBookID(o.d.BookID).SetCaseID(o.d.CaseID).
		SetRegistrationID(reg.ID).SetUserID(binding.UserID).SetMemberID(o.d.OwnerMember).SetEpoch(1).
		SetDedicated(false).SetState("READ_ONLY").SaveX(ctx)
}

// identity22 复用当前登录凭据，不从请求中指定成员。
func identity22(t *testing.T, f *fixture) context.Context {
	return transport.NewServerContext(viewer.NewSystemViewerContext(t.Context()), bearer21{token: f.token})
}

// verificationKeys22 隔离库的照片、读数和例外说明用途彼此独立。
func verificationKeys22(t *testing.T) *data.SecretKeys {
	t.Helper()
	rows := vaultRows19()
	defer clear(rows)
	var keys []data.SecretKey
	for _, item := range []string{"ASSET", "READING", "REASON", "NAME", "ID", "CARD"} {
		k := per.EnvelopeKeys{Tenant: 1, Version: 1, MatchKey: rows[0].MatchKey}
		rand.Read(k.SealKey[:])
		k.SealCheck, k.MatchCheck = k.Checks()
		keys = append(keys, data.SecretKey{Item: item, Keys: k})
	}
	defer clear(keys)
	r, err := data.NewSecretKeys(keys)
	ensure(t, err)
	return r
}

// job 比对原值只挂密文引用，不写进摘要、任务请求或核验提示。
func (v *verification22) job(t *testing.T, field per.PhotoField) per.PhotoRequest {
	t.Helper()
	f := issueInput(t, v.approvalEnv, v.db.Client.HcmRevision.GetX(v.ctx, v.d.RevisionID))
	ensure(t, roles.AttemptTransaction(v.ctx, v.db.Client, func(tx *ent.Tx) error {
		if _, err := roles.LockPersonnel(v.ctx, tx, f.actor, roles.AccountOperation{}); err != nil {
			return err
		}
		// 在同一业务事务内登记原件与必要的比对值。
		source := v.comparison22(t, tx, field)
		raw, err := v.form(field, source)
		if err != nil {
			return err
		}
		v.d = tx.HcmPerDocket.UpdateOneID(v.d.ID).SetForm(raw).AddVersion(1).SaveX(v.ctx)
		return nil
	}).Err)
	job, err := data.CurrentPhoto(v.d, field, v.day, "synthetic")
	ensure(t, err)
	return job
}

// comparison22 工资卡和证件姓名共用比对依据，到期日不需要封存原值。
func (v *verification22) comparison22(t *testing.T, tx *ent.Tx, field per.PhotoField) data.Comparison {
	t.Helper()
	source := data.Comparison{Asset: v.file.ID, Generation: 1}
	if field == per.IDName || field == per.CardHolder {
		v.name(t, tx, &source)
	}
	if field == per.CardHolder {
		v.bank22(t, tx)
	}
	return source
}

// name 仅为比对构造随机隔离库的姓名，不交引擎。
func (v *verification22) name(t *testing.T, tx *ent.Tx, in *data.Comparison) {
	t.Helper()
	row := tx.HcmPerSecret.GetX(v.ctx, v.file.Secret)
	u := data.SecretUse{Tenant: 1, Book: 1, Case: v.d.CaseID, Subject: v.d.SubjectKey, Company: v.d.CompanyKey, Command: *row.CommandID, Scope: rand.Text()}
	r, err := v.store.Write(v.ctx, tx, data.SecretWrite{Use: u, Item: "NAME", Plain: []byte("合成人员甲")})
	ensure(t, err)
	in.Value, in.Scope = r.Freeze(), u.Scope
}

// TestPER0022Actual 使用当前核验人取合成件并比对密封字段，结论只由本人另行核实。
func TestPER0022Actual(t *testing.T) {
	v := setupVerification22(t)
	j := v.job(t, per.IDName)
	repo, err := v.platform.PersonnelRecognitionRepo(v.ctx, "synthetic")
	ensure(t, err)
	l, err := repo.Claim(v.ctx, j)
	ensure(t, err)
	raw, err := repo.Photo(v.ctx, l)
	ensure(t, err)
	defer clear(raw)
	if !bytes.Equal(raw, v.body) {
		t.Fatal("实际取图与挂接原件不同")
	}
	v.finish(t, repo, l)
}

// finish 合成读数仅与库内当前姓名比对。
func (v *verification22) finish(t *testing.T, repo data.RecognitionRepo, l per.PhotoLease) {
	t.Helper()
	j := l.Job
	h, err := repo.Finish(v.ctx, l, per.Observation{Text: "合成人员甲"})
	ensure(t, err)
	if h.Result != per.Same || v.db.Client.HcmPerReview.Query().ExistX(v.ctx) {
		t.Fatal("未核对原值或自动决定")
	}
	itemCall36{t: t, o: v.originals21, item: verifyItemKey37(j.Field), generation: j.Generation, asset: j.Asset, edition: j.Edition, pass: true}.call()
	if _, err = repo.Claim(v.ctx, j); err == nil {
		t.Fatal("人工决定后仍可重新领取")
	}
}

// TestPER0022Version 当前修订、到岗日与照片换版均不能沿用旧依据。
func TestPER0022Version(t *testing.T) {
	v := setupVerification22(t)
	j := v.job(t, per.IDExpiry)
	r, err := v.platform.PersonnelRecognitionRepo(v.ctx, "synthetic")
	ensure(t, err)
	stale, err := data.CurrentPhoto(v.d, per.IDExpiry, "2001-01-01", "synthetic")
	ensure(t, err)
	if _, err = r.Claim(v.ctx, stale); err == nil {
		t.Fatal("未检查真实入职日")
	}
	l, err := r.Claim(v.ctx, j)
	ensure(t, err)
	// 领取成功后再换图，原件和迟到结果均必须拒绝。
	v.photo(t)
	if b, err := r.Photo(v.ctx, l); err == nil || len(b) > 0 {
		t.Fatal("换图后取得旧件")
	}
	if _, err = r.Finish(v.ctx, l, per.Observation{Unavailable: true}); err == nil {
		t.Fatal("迟到结果覆盖当前版")
	}
}

// TestPER0022Permission 错误办理人和核验中途撤销的原件权限不能换成其他权限。
func TestPER0022Permission(t *testing.T) {
	v := setupVerification22(t)
	j := v.job(t, per.IDExpiry)
	other := identity22(t, v.checker)
	wrong, err := v.platform.PersonnelRecognitionRepo(other, "synthetic")
	ensure(t, err)
	if _, err = wrong.Claim(other, j); err == nil {
		t.Fatal("非核验人领取成功")
	}
	r, err := v.platform.PersonnelRecognitionRepo(v.ctx, "synthetic")
	ensure(t, err)
	l, err := r.Claim(v.ctx, j)
	ensure(t, err)
	// 通过真实目录撤销核验人的原件用途。
	revokeRecognition22(t)
	if raw, err := r.Photo(v.ctx, l); err == nil || len(raw) > 0 {
		t.Fatal("撤权后取到图片")
	}
	v.reader.call(t, verifyPath+"material/view", object{"caseId": fmt.Sprint(v.d.CaseID), "assetId": fmt.Sprint(j.Asset), "edition": fmt.Sprint(j.Edition)}, 403)
}

// revokeRecognition22 只收回核验用途，不影响送审和旧稿。
func revokeRecognition22(t *testing.T) {
	t.Helper()
	catalogs := payrollCatalogs(t)
	for _, c := range catalogs {
		for _, item := range c.Items {
			if item.Action == "verify" {
				delete(item.Profile.Fields, "identity.photo")
			}
		}
	}
	publishPayrollCatalog(t, catalogs)
}

// form 同一修订只登记其受控引用和字段代次。
func (v *verification22) form(field per.PhotoField, source data.Comparison) ([]byte, error) {
	set := per.OriginalSet{Document: "ID", Confirmed: true, Files: []per.Original{v.file}}
	fields := map[per.PhotoField]data.Comparison{field: source}
	form := object{"revision": v.d.RevisionID, "originals": set, "comparisons": fields}
	if field == per.CardHolder {
		fields[per.IDName] = source
		fields[field] = data.Comparison{Asset: v.card.ID, Generation: 1}
		form["card"] = v.card
	}
	return json.Marshal(form)
}

// TestPER0022Matrix 处在原件领取和传输之间的独立店资料版也要重核。
func TestPER0022Matrix(t *testing.T) {
	v := setupVerification22(t)
	j := v.job(t, per.IDName)
	repo, err := v.platform.PersonnelRecognitionRepo(v.ctx, "synthetic")
	ensure(t, err)
	lease, err := repo.Claim(v.ctx, j)
	ensure(t, err)
	fields := per.InitialFieldMatrix()
	fields["handle"]["identity.photo"] = "none"
	(matrixRecord12{4001, "INDEPENDENT", fields}).save(t, v.approvalEnv)
	if raw, err := repo.Photo(v.ctx, lease); err == nil || len(raw) > 0 {
		t.Fatal("独立店失去查看权仍能取原件")
	}
}

// TestPER0022ManualService 没有安装本机引擎时不取图，不产生自动结论，授权经办仍可人工核实。
func TestPER0022ManualService(t *testing.T) {
	v := setupVerification22(t)
	j := v.job(t, per.IDExpiry)
	svc, err := v.platform.PersonnelRecognition(v.ctx, service.LocalRecognition{})
	ensure(t, err)
	// 机读依据不能通过改引擎名转为人工任务，也不能留下领取记录。
	db := v.db.Client
	if _, err = svc.Run(v.ctx, j); err == nil || db.HcmPerRecognition.Query().ExistX(v.ctx) {
		t.Fatal("人工服务接受了机读依据或留下领取记录")
	}
	// 停用时只落当前字段的转人工状态，不读取照片或代替人工决定。
	j, err = data.CurrentPhoto(v.d, j.Field, v.day, "MANUAL")
	ensure(t, err)
	h, err := svc.Run(v.ctx, j)
	ensure(t, err)
	row := db.HcmPerRecognition.Query().OnlyX(v.ctx)
	if row.EngineVersion != "MANUAL" || row.State != "MANUAL" || row.ResultSecretID != nil || row.BasisDigest != j.Basis {
		t.Fatal("未按当前依据转人工或产生了识别读数")
	}
	if h.Result != per.NoReading || db.HcmPerViewLog.Query().ExistX(v.ctx) || db.HcmPerReview.Query().ExistX(v.ctx) {
		t.Fatal("停用识别仍读取了原件或给出自动结果")
	}
	itemCall36{t: t, o: v.originals21, item: verifyItemKey37(j.Field), generation: j.Generation, asset: j.Asset, edition: j.Edition, pass: true, note: "合成人工说明"}.call()
}

// TestPER0022MissingValue 未登记完整比对密文不得领取。
func TestPER0022MissingValue(t *testing.T) {
	v := setupVerification22(t)
	src := data.Comparison{Asset: v.file.ID, Generation: 1, Value: data.SecretLink{Item: "NAME"}, Scope: "synthetic"}
	raw, err := v.form(per.IDName, src)
	ensure(t, err)
	v.d.Form = raw
	if _, err = data.CurrentPhoto(v.d, per.IDName, v.day, "synthetic"); err == nil {
		t.Fatal("不完整字段生成了可领任务")
	}
}
