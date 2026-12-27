// 切换后仅凭正式配置发单。组织、岗位和核对人均来自同一隔离企业，旧来源目录保持为空。
package server_test

import (
	"context"
	"crypto/rand"
	"fmt"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/service"
	"go-wind-admin/pkg/entgo/viewer"
)

// formal0037 共用同一批已核准的业务日和门店，不预置原单、待办和受理结论。
type formal0037 struct {
	proxy            service.ProxyReason           // 本次选择的代录原因，空值代表本人办理
	prior            *known0037                    // 既有人员的核实来源
	logins           map[string]string             // 仅本用例的随机登录凭据
	*approvalEnv                                   // 两位独立登录人
	*formalClock0037                               // 本用例的办理时刻
	keys             *data.PersonnelKeys           // 同企业独立材料和金额密钥
	supervisor       string                        // 由启用流程产生的实际人员键
	primary          int64                         // 正式上级主岗
	post             int64                         // 本店核准岗位
	firstDay         string                        // 默认入职日
	position         string                        // 当前核准岗位键
	person           formalApplicant0037           // 当前申请
	people           int                           // 已正式建档的申请人数
	companies        map[string]*formalCompany0037 // 每家公司独立的号段与岗位
	ctx              context.Context               // 本用例的企业上下文
	day              string                        // 本次到岗日
	maker, checkerHR directory.SelfAccess          // 正式配置的独立准备人和核准人
	store            data.SecretRepo               // 原件和录入资料共用的密钥目录
}

// formalCatalog0037 真实机构授权和独立配置权限。
func formalCatalog0037(items []object) []object {
	items[0]["objects"].([]object)[0]["key"] = "4001"
	// 代录原子动作与核验动作分权，字段仍使用同一份资料矩阵。
	proxy := object{"fields": entryFields0037("write"), "states": []string{"FILL", "SUPPLEMENT", "VERIFY", "RETURNED"}}
	items = append(items, object{"id": "per.proxyFill", "resource": "personnel", "action": "proxyFill", "name": "代录", "objects": items[0]["objects"], "profile": proxy})
	return openingCatalog60(policyActions11(laborCatalog0037(items)))
}

// entryFields0037 给代录目录配置完整资料项，不能跨角色借权。
func entryFields0037(mode string) object {
	fields := object{}
	for _, key := range []string{"name", "phone", "identity.kind", "identity.number", "identity.photo", "bank.name", "bank.number", "bank.holder", "bank.photo", "registration", "materials"} {
		fields[key] = []string{"read", mode}
	}
	for _, key := range []string{"identity.photo", "bank.photo", "registration", "materials"} {
		fields[key] = []string{"read", mode, "original"}
	}
	return fields
}

// startFormal0037 启动即切换，原来源目录没有任何片段或批准件。
func startFormal0037(t *testing.T) *formal0037 {
	t.Helper()
	return startFormalWith0037(t, formalOptions0037{})
}

// startFormalWith0037 目录扩展先于角色分配，不向未授权成员增授可见项。
func startFormalWith0037(t *testing.T, options formalOptions0037) *formal0037 {
	t.Helper()
	t.Setenv(legacySwitch18, "1")
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	dir := t.TempDir()
	t.Setenv("PLAT_PER_SOURCE_DIR", dir)
	f := personnelFixture(t, options.catalog0037)
	id, login := bindEditor(t, f)
	for _, action := range []string{"entry", per.ConfigLoad, "upload", "withdraw", "verify", "proxyFill"} {
		perDirect(t, f, id, action)
	}
	// 旧夹具 entryAt 会写入 LEGACY 核对规则及来源，因此只复用独立身份。
	ctx := viewer.NewSystemViewerContext(t.Context())
	book := f.db.Client.HcmBook.Query().OnlyX(ctx)
	a := approvalChecker(t, &matchEnv{"4001", f, perLoginHTTP(t, f, login), book, dir})
	perDirect(t, f, a.account, per.ConfigConfirm)
	return options.begin0037(t, a, ctx)
}

// begin0037 业务日默认使用原时刻，约定到岗日可单独指定。
func (options formalOptions0037) begin0037(t *testing.T, a *approvalEnv, ctx context.Context) *formal0037 {
	t.Helper()
	zone, err := time.LoadLocation(a.book.TimeZone)
	ensure(t, err)
	c := &formalClock0037{zone: zone}
	c.choose0037(t, options.Today)
	a.db.Client.HcmTenantGuard.Intercept(ent.InterceptFunc(c.shift0037))
	day := options.Entry
	if day == "" {
		day = c.today0037()
	}
	x := &formal0037{approvalEnv: a, ctx: ctx, formalClock0037: c, day: day, maker: configActor11(t, a.reader), checkerHR: configActor11(t, a.checker)}
	x.setup0037(t)
	// 初始化第一家公司的独立职位和号段。
	x.firstDay, x.position, x.person = x.day, "post1", (formalApplicant0037{}).applicant0037(1)
	x.companies = map[string]*formalCompany0037{"co1": {post: x.post, position: x.position, prefix: "ST"}}
	return x
}

// setup0037 预先存在已批准的组织与账套，其余按正式配置双人发布。
func (x *formal0037) setup0037(t *testing.T) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	parent := db.OrgUnit.Query().Where(orgunit.Code("A")).OnlyIDX(ctx)
	org := db.OrgUnit.Create().SetID(4001).SetTenantID(1).SetParentID(parent).SetCode("S1").SetName("一店").SetType("DIVISION").SaveX(ctx).ID
	pos := db.Position.Create().SetTenantID(1).SetOrgUnitID(org).SetCode("post1").SetName("合成店员").SetStatus("ON").SaveX(ctx)
	start := onboardTree(t, x.approvalEnv)
	seedMatrix12(t, x.approvalEnv, "co1")
	db.HcmBookOrg.Create().SetTenantID(1).SetBookID(x.book.ID).SetOrgID(4001).SetPurpose("PRIMARY").SetBusiness("HR").SetValidFrom(start).SetEvidence("批准范围").ExecX(ctx)
	// 从未登记旧来源，安装现有完整数据库保护后才能发布。
	guardDocket14(t, x.fixture)
	o := db.HcmOrgVersion.Query().Where(hcmorgversion.OrgID(4001)).OnlyIDX(ctx)
	x.publish0037(t, "APPROVAL", "POST", object{"orgVersionId": o, "positionKey": "post1", "employerKey": "co1", "departmentId": 4001, "quotaKey": "quota1", "positionId": pos.ID, "locationKey": "S1", "rosterRevision": 1})
	x.post = db.HcmPerPostVersion.Query().OnlyIDX(ctx)
	x.publish0037(t, "APPROVAL", "CAPACITY", object{"positionKey": "post1", "postId": x.post, "quotaKey": "quota1", "rosterRevision": 1, "limit": 4})
	x.policies0037(t)
}

// publish0037 当前业务日期生效，批准前不取任何待核准版本。
func (x *formal0037) publish0037(t *testing.T, kind, subtype string, spec object) {
	t.Helper()
	d := x.publication11(t, kind, subtype, spec)
	d.Draft.From = min(x.day, x.today0037())
	if kind == "NUMBER" {
		d.Draft.Key = spec["seriesKey"].(string)
	}
	if subtype == "DUTY" {
		d.Draft.Key = "duty-co1"
	}
	t.Log("双人发布", subtype)
	x.confirmDraft11(t, x.maker, x.checkerHR, d)
}

// policies0037 工号与永久编号分别发布，核算责任与工资组按版本对应。
func (x *formal0037) policies0037(t *testing.T) {
	t.Helper()
	x.publish0037(t, "NUMBER", "PERSON", object{"seriesKey": "person-no-1", "prefix": "P", "width": 6, "start": 37, "maxEvidence": "max-a"})
	x.publish0037(t, "NUMBER", "STAFF", object{"seriesKey": "staff-no-co1", "prefix": "ST", "width": 5, "start": 1, "maxEvidence": "max-b"})
	x.publish0037(t, "MATCH", "CARD", object{"type": "ID", "normalization": "V1", "markerVersion": 1})
	x.publish0037(t, "APPROVAL", "DUTY", dutyBody44("co1"))
	x.publish0037(t, "APPROVAL", "PAYROLL", object{"group": "pay2", "payor": "co1", "currency": "CNY", "unit": "MONTH", "responsibilityVersion": 1})
	d := routeDraft11(t, x.approvalEnv, object{"mode": "PERSON", "personKey": "m2"})
	d.Draft.From = min(x.day, x.today0037())
	x.confirmDraft11(t, x.maker, x.checkerHR, d)
	// 与登记、密封、核验及审批共用企业，不直接注入审批核看结论。
	x.keys = keysFormal0037(t, "TEMP", "ASSET", "PHONE", "ID", "NAME", "CARD", "REASON", "READING", "PROFILE", "OFFER", "EXEMPT_REASON", "SALARY", "DECISION_REASON")
	x.store = data.SecretRepo{DB: x.db.Client, Keys: x.keys.Tenant(1), Jobs: photoJobs0035()}
	x.platform.Materials = func(int64) data.SecretRepo { return x.store }
	x.platform.ApprovalViews = nil
	if x.db.Client.HcmPerPolicy.Query().Where(hcmperpolicy.StateNEQ("CONFIRMED")).ExistX(x.ctx) {
		t.Fatal("正式政策之外还出现了其他来源")
	}
}

// register0037 既有独立上级按任职资格核对。申请人没有任何档案或编号。
func (x *formal0037) register0037(t *testing.T) *ent.HcmPerDocket {
	t.Helper()
	day, err := time.Parse(time.DateOnly, x.day)
	ensure(t, err)
	pos := x.manager0037(t)
	v := x.issue0037(t)
	pos.Subject = v.Registration.Subject
	a := x.maker.User
	actor := roles.Actor{TenantID: a.TenantID, BookID: a.BookID, UserID: a.UserID, MembershipID: a.MembershipID, Epoch: a.Epoch, Choice: a.Choice}
	// 账号与企业锁位于发单事务内，事前不创建来源及修订。
	result := roles.AttemptTransaction(x.ctx, x.db.Client, func(tx *ent.Tx) error {
		if _, e := roles.LockPersonnel(x.ctx, tx, actor, account0037(v.Registration)); e != nil {
			return e
		}
		if err := x.identify0037(tx, &v.Registration); err != nil {
			return err
		}
		return x.seal0037(tx, v, pos, day)
	})
	ensure(t, result.Err)
	return x.db.Client.HcmPerDocket.Query().Where(hcmperdocket.SubjectKey(v.Registration.Subject), hcmperdocket.CompanyKey(v.Registration.Company)).OnlyX(x.ctx)
}

// issue0037 本次真实经办人、已核本人及一次发单命令。
func (x *formal0037) issue0037(t *testing.T) data.EntryIssue {
	t.Helper()
	db, ctx, u := x.db.Client, x.ctx, x.maker.User
	b := db.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(u.UserID)), hcmpersonbinding.EndedAtIsNil()).OnlyX(ctx)
	g := data.EntryRegistration{Tenant: u.TenantID, Book: u.BookID, Issuer: u.MembershipID, Company: x.person.Company, Key: rand.Text(), Subject: x.person.Subject,
		VerifiedRef: "verified", BodyDigest: strings.Repeat("a", 64), ScopeDigest: strings.Repeat("b", 64), Login: x.person.Login, Name: x.person.Name, At: time.Now().UTC()}
	g.Command = db.HcmCommand.Create().SetTenantID(int64(g.Tenant)).SetBookID(g.Book).SetActorKey(b.PersonKey).SetActionCode("PER_ISSUE").
		SetObjectKey(g.Key).SetRequestKey(rand.Text()).SetRequestDigest(g.BodyDigest).SetTraceID(rand.Text()).SetOutcome("ACCEPTED").SetResultRef("accepted").SaveX(ctx).ID
	// 只按当前登记真实归根，禁止预分配正式人员。
	g.AfterVerified = data.AssociateEntry(g.Tenant)
	if x.prior != nil {
		g.Owner, g.VerifiedRef = &x.prior.owner, ""
	}
	fields := []string{"name", "phone", "identity.kind", "identity.number", "identity.photo", "bank.name", "bank.number", "bank.photo"}
	return data.EntryIssue{Registration: g, Binding: b.ID, Store: 4001, Start: x.day, Mode: x.mode0036(), Writable: fields}
}

// seal0037 密封时工资与单位来自正式组合，门店与上级由发单岗位重新核准。
func (x *formal0037) seal0037(tx *ent.Tx, v data.EntryIssue, pos data.IssuePosition, day time.Time) error {
	q := perstore.Lookup{Tenant: 1, Book: x.book.ID, Store: "4001", Day: day}
	duty, err := q.Duty(x.ctx, tx.Client(), perstore.DutyRequest{Company: x.person.Company, Group: "pay2"})
	if err != nil {
		return fmt.Errorf("取正式职责 %w", err)
	}
	p := x.terms0037()
	terms := per.IssueTerms{PayGroup: p.PayGroup, Currency: duty.Currency, Unit: duty.Unit, NoTrial: true, Capacity: p.Seat, Reason: p.ExemptReason}
	terms.Arrangement = per.EntryArrangement{Company: p.Company, Store: "4001", Position: p.Position, Relation: x.person.Relation, Start: x.day, Supervisor: p.Supervisor, PayAmount: p.Amount}
	a, err := pos.Arrange(x.ctx, tx, terms)
	if err != nil {
		return fmt.Errorf("岗位 %w", err)
	}
	// 使用第 4 批的密封格式与传递用途。
	plan, err := p.Resolve(per.EntryCatalog{Company: a.Company, Store: 4001, Position: a.Position, Department: a.Department, Worksite: a.Location, Eligible: []string{a.Supervisor}, CanExempt: p.Employment == "LABOR", PayGroup: p.PayGroup, Currency: duty.Currency, Unit: duty.Unit})
	if err != nil {
		return err
	}
	seal := (service.IssuedTerms{Offer: plan, Proxy: x.proxy}).Seal(x.store, v)
	_, err = data.IssueEntry(x.ctx, tx, v, seal)
	return err
}

// TestPER0037FormalCycle 第一份新单不得依赖旧来源或旧占编批准件。
func TestPER0037FormalCycle(t *testing.T) {
	x := startFormal0037(t)
	x.employ0037(t, formalApplicant0037{})
}
