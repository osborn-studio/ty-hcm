// 合成身份与隔离 PostgreSQL 下通过真实 HTTP 检查负责人任期。
package server_test

import (
	"crypto/rand"
	"net/http"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperstewardship"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/pkg/entgo/viewer"
)

// fieldsPath13 独立服务避免复用旧 40 项操作。
const fieldsPath13 = "enterprise-personnel-fields/"

// fieldLab13 独立设置公司 A，甲乙店使用真实平台编号。
type fieldLab13 struct {
	*approvalEnv              // 三个分别登录的账号
	ids          []uint32     // 现行的两位候选成员
	plain        http.Handler // 未注入密封设施的处理器
	third        uint32       // 替补成员
	admin        uint32       // 实际管理员成员
}

// newFieldLab13 仅在测试请求的受控上下文传入合成密封设施。
func newFieldLab13(t *testing.T) *fieldLab13 {
	t.Helper()
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	a := approvalChecker(t, entryAt(t, personnelFixture(t, fieldCatalog13), "4001", "upload", "withdraw", "verify"))
	return fieldLabWith13(t, a)
}

// fieldLabWith13 保留测试事先核准的业务目录和企业成员，另行指定资料负责人。
func fieldLabWith13(t *testing.T, a *approvalEnv) *fieldLab13 {
	t.Helper()
	fieldOrigin13(t, a)
	(&transferEnv{termEnv: &termEnv{approvalEnv: a}}).receivingOrg(t)
	// 管理人与被指定人都要有独立自然人绑定。
	lab := &fieldLab13{approvalEnv: a, plain: a.http}
	lab.third = member13(t, a.approvalAgent(t), false)
	lab.admin = member13(t, a.fixture, true)
	a.token = perLoginHTTP(t, a.fixture, a.login).token
	lab.ids = []uint32{member13(t, a.reader, false), member13(t, a.checker, false)}
	vault := vault13(t)
	for _, f := range []*fixture{a.fixture, a.reader, a.checker} {
		next := f.http
		f.http = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(directory.WithFieldVault(r.Context(), vault)))
		})
	}
	return lab
}

// member13 批内三个账号各自在其登录身份下反查成员。
func member13(t *testing.T, f *fixture, admin bool) uint32 {
	t.Helper()
	db, ctx := f.db.Client, viewer.NewSystemViewerContext(t.Context())
	uid := db.User.Query().Where(user.Username(f.login["username"].(string))).OnlyIDX(ctx)
	if admin && !db.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(uid))).ExistX(ctx) {
		binding := db.HcmPersonBinding.Create().SetUserID(int64(uid)).SetPersonKey("field-admin").SetBoundAt(time.Now().Add(-time.Minute)).SetEvidenceRef("approved").SaveX(ctx)
		db.HcmAssignment.UpdateOne(db.HcmAssignment.Query().OnlyX(ctx)).SetBindingID(binding.ID).ExecX(ctx)
	}
	return db.Membership.Query().Where(membership.UserID(uid)).OnlyIDX(ctx)
}

// vault13 校验值仅用于本次合成库。
func vault13(t *testing.T) *per.Envelope {
	t.Helper()
	keys := per.EnvelopeKeys{Tenant: 1, Version: 1}
	rand.Read(keys.MatchKey[:])
	rand.Read(keys.SealKey[:])
	keys.SealCheck, keys.MatchCheck = keys.Checks()
	v, err := per.NewEnvelope(keys)
	ensure(t, err)
	return v
}

// appoint13 从管理员实际列表带回原版本，首配不传版本。
func (l *fieldLab13) appoint13(t *testing.T) object {
	t.Helper()
	q := object{"companyKey": "A", "memberIds": l.ids, "reason": "合成整组指定", "requestKey": rand.Text(), "updateMask": "memberIds"}
	saved := l.call(t, fieldsPath13+"stewards/set", q, 200)
	replay := l.call(t, fieldsPath13+"stewards/set", q, 200)
	if saved["version"] == "" || replay["commandId"] != saved["commandId"] {
		t.Fatal("负责人重放未复用命令")
	}
	q["reason"] = "同键异义"
	l.call(t, fieldsPath13+"stewards/set", q, 409)
	return saved
}

// TestPER0013Stewards 只有管理员可以整组指定，不能给自己或撤至不足。
func TestPER0013Stewards(t *testing.T) {
	l := newFieldLab13(t)
	path := fieldsPath13 + "stewards/set"
	in := object{"companyKey": "A", "memberIds": l.ids[:1], "reason": "首次", "requestKey": rand.Text(), "updateMask": "memberIds"}
	l.reader.call(t, path, in, 403)
	l.call(t, path, in, 400)
	in["memberIds"] = []uint32{l.admin, l.ids[0]}
	l.call(t, path, in, 400)
	// 缺原因和不在当前公司都不得留下原受理。
	in["memberIds"], in["reason"] = l.ids, " "
	l.call(t, path, in, 400)
	saved := l.appoint13(t)
	in["reason"], in["memberIds"], in["expectedVersion"] = "主动撤销", l.ids[:1], saved["version"]
	l.call(t, path, in, 400)
	l.checkStewards13(t)
}

// checkStewards13 确定审计、原因与任期均唯一，未指定人不得读取配置。
func (l *fieldLab13) checkStewards13(t *testing.T) {
	t.Helper()
	db, ctx := l.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmPerStewardship.Query().Where(hcmperstewardship.EndedAtIsNil()).CountX(ctx) != 2 ||
		db.HcmEvent.Query().Where(hcmevent.EventCode("PER_STEWARDS_SET")).CountX(ctx) != 1 ||
		db.HcmPerSecret.Query().CountX(ctx) != 1 {
		t.Fatal("任期或审计记录异常")
	}
	// 被动失去绑定后只提醒补人，不自动降低首次指定门槛。
	db.Membership.UpdateOneID(l.ids[1]).SetEndAt(time.Now().Add(-time.Second)).ExecX(ctx)
	list := l.call(t, fieldsPath13+"stewards/read", object{"companyKey": "A"}, 200)
	if list["needsBackup"] != true || len(list["memberIds"].([]any)) != 1 {
		t.Fatal("被动失权未提示管理员")
	}
}

// fieldOrigin13 创建与 onboardFixture 一致的真实门店，不预建资料版本。
func fieldOrigin13(t *testing.T, a *approvalEnv) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	parent := db.OrgUnit.Query().Where(orgunit.Code("A")).OnlyIDX(ctx)
	db.OrgUnit.Create().SetID(4001).SetTenantID(1).SetParentID(parent).SetCode("S1").SetName("一店").SetType("DIVISION").SaveX(ctx)
	start := onboardTree(t, a)
	db.HcmBookOrg.Create().SetTenantID(1).SetBookID(a.book.ID).SetOrgID(4001).SetPurpose("PRIMARY").SetBusiness("HR").SetValidFrom(start).SetEvidence("批准范围").ExecX(ctx)
}

// TestPER0013Employer 同店管理须对应真实雇主，不能按组织编码猜另一家公司。
func TestPER0013Employer(t *testing.T) {
	l := newFieldLab13(t)
	l.call(t, fieldsPath13+"stewards/read", object{"companyKey": "unknown"}, 404)
	q := object{"companyKey": "co1", "memberIds": l.ids, "reason": "雇主明确指定", "requestKey": rand.Text(), "updateMask": "memberIds"}
	l.call(t, fieldsPath13+"stewards/set", q, 200)
	l.reader.call(t, fieldsPath13+"read", object{"companyKey": "A"}, 403)
	l.reader.call(t, fieldsPath13+"read", object{"companyKey": "co1", "orgId": 4002}, 404)
	old := l.reader.call(t, fieldsPath13+"read", object{"companyKey": "co1"}, 200)
	in := object{"scope": object{"companyKey": "co1"}, "data": old["data"], "mode": "INDEPENDENT", "updateMask": "data,mode"}
	preview13(t, l.reader, in)
	save13(t, l.reader, in)
	if l.reader.call(t, fieldsPath13+"read", object{"companyKey": "co1", "orgId": 4001}, 200)["companyVersion"] != "1" {
		t.Fatal("未沿用本店实际雇主版本")
	}
}
