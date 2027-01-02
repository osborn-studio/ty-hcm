// 切换后仅凭正式配置发单。组织、岗位和核对人均来自同一隔离企业，旧来源目录保持为空。
package server_test

import (
	"context"
	"crypto/rand"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/server"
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
	limit            *int64                        // 核准岗位编制上限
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
	return organizationItem(openingCatalog60(policyActions11(laborCatalog0037(items))))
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
	x := &formal0037{approvalEnv: a, ctx: ctx, formalClock0037: c, day: day, maker: configActor11(t, a.reader), checkerHR: configActor11(t, a.checker), limit: options.Limit}
	x.setup0037(t)
	// 初始化第一家公司的独立职位和号段。
	x.firstDay, x.position, x.person = x.day, "post1", (formalApplicant0037{}).applicant0037(1)
	x.companies = map[string]*formalCompany0037{"co1": {post: x.post, position: x.position, prefix: "ST"}}
	observeFinalImport67(t, x)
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
	x.publish0037(t, "APPROVAL", "CAPACITY", object{"positionKey": "post1", "postId": x.post, "quotaKey": "quota1", "rosterRevision": 1, "limit": x.seatLimit0037()})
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
	x.keys = keysFormal0037(t, "TEMP", "ASSET", "PHONE", "ID", "NAME", "CARD", "REASON", "READING", "PROFILE", "OFFER", "EXEMPT_REASON", "SALARY", "DECISION_REASON", "REPORT", "NOTE")
	// 正式构造器连接本人入口、受控用途和临时件互斥，测试仅提供合成企业目录。
	x.http = server.NewPersonnelHTTP(x.platform, x.db.Client, x.keys)
	x.reader.http, x.checker.http = x.http, x.http
	x.store = x.platform.Materials(1)
	x.platform.ApprovalViews = nil
	if x.db.Client.HcmPerPolicy.Query().Where(hcmperpolicy.StateNEQ("CONFIRMED")).ExistX(x.ctx) {
		t.Fatal("正式政策之外还出现了其他来源")
	}
}

// register0037 经前台发单入口发起，同一事务开户、登记、原单与在办占用。
func (x *formal0037) register0037(t *testing.T) *ent.HcmPerDocket {
	t.Helper()
	x.manager0037(t)
	key := x.seedIssueRegistration0037(t)
	got := x.reader.call(t, issuePath, x.issueRequest0037(key), 200)
	require.Equal(t, "FILL", got["state"])
	id, err := strconv.ParseInt(got["docketId"].(string), 10, 64)
	ensure(t, err)
	return x.db.Client.HcmPerDocket.GetX(x.ctx, id)
}

// seedIssueRegistration0037 先按原证件核对既有本人，再预置本次已核登记。
func (x *formal0037) seedIssueRegistration0037(t *testing.T) string {
	t.Helper()
	key := "reg-" + rand.Text()
	subject, verified := x.person.Subject, "verified"
	// 复用既有人员时先按原证件核实身份并记下受控引用。
	if x.prior != nil {
		subject, verified = x.identifySeed0037(t, key, subject)
	}
	return x.seedRegistration0037(t, key, subject, verified)
}

// identifySeed0037 在锁内按原证件强命中确认既有人员根和核实引用。
func (x *formal0037) identifySeed0037(t *testing.T, key, subject string) (string, string) {
	t.Helper()
	login, name := x.issueLoginName0037(key)
	d := directory.NewEntryRegistrationDigests(directory.EntryRegistrationDigestInput{
		Tenant: 1, Book: x.book.ID, Company: x.person.Company, Store: "4001", Key: key, Login: login, Name: name,
	})
	v := data.EntryRegistration{Tenant: x.maker.User.TenantID, Book: x.maker.User.BookID, Issuer: x.maker.User.MembershipID,
		Company: x.person.Company, Key: key, Subject: subject, BodyDigest: d.Body, ScopeDigest: d.Scope,
		Login: login, Name: name, At: time.Now().UTC()}
	v.Owner = &x.prior.owner
	result := roles.AttemptTransaction(x.ctx, x.db.Client, func(tx *ent.Tx) error {
		a := x.maker.User
		actor := roles.Actor{TenantID: a.TenantID, BookID: a.BookID, UserID: a.UserID, MembershipID: a.MembershipID, Epoch: a.Epoch, Choice: a.Choice}
		// 沿用真实上级开启的账号、登录名和原企业锁。
		if _, e := roles.LockPersonnel(x.ctx, tx, actor, account0037(v)); e != nil {
			return e
		}
		// 只有强命中落在原人员根才保留核实引用。
		return x.identify0037(tx, &v)
	})
	ensure(t, result.Err)
	return v.Subject, v.VerifiedRef
}

// issueRequest0037 只提交已核登记和本次用工安排，员工账号与范围由服务端核对。
func (x *formal0037) issueRequest0037(key string) object {
	login, name := x.issueLoginName0037(key)
	q := object{"registration": key, "login": login, "name": name, "mode": x.mode0036(), "terms": x.issueTerms0037(),
		"requestId": rand.Text(), "confirmed": true}
	// 代录只带本次原因，本人模式不夹带说明。
	if x.mode0036() == "PROXY" {
		q["proxyKind"] = x.proxy.Kind
		if x.proxy.Detail != "" {
			q["proxyDetail"] = x.proxy.Detail
		}
	}
	return q
}

// issueLoginName0037 返回本次请求的账号选择；复用原账号只带占位文本。
func (x *formal0037) issueLoginName0037(key string) (string, string) {
	if x.prior != nil {
		return "reuse-" + key, "复用原账号"
	}
	return x.person.Login, x.person.Name
}

// issueTerms0037 按正式入口的 JSON 默认值投影本次用工安排。
func (x *formal0037) issueTerms0037() object {
	p := x.terms0037()
	terms := object{"company": p.Company, "store": strconv.FormatUint(uint64(p.Store), 10), "position": p.Position,
		"start": p.Start, "employment": p.Employment, "supervisor": p.Supervisor,
		"seat": p.Seat, "payGroup": p.PayGroup, "amount": p.Amount}
	// 发单只接受规范 JSON，约定试用时省略布尔默认值。
	if p.NoProbation {
		terms["noProbation"] = true
	}
	if p.ProbationEnd != "" {
		terms["probationEnd"] = p.ProbationEnd
	}
	if p.ExemptReason != "" {
		terms["exemptReason"] = p.ExemptReason
	}
	return terms
}

// seedRegistration0037 预置已核登记；无真实核实入口时按同一规范摘要生成引用。
func (x *formal0037) seedRegistration0037(t *testing.T, key, subject, verified string) string {
	t.Helper()
	login, name := x.issueLoginName0037(key)
	d := directory.NewEntryRegistrationDigests(directory.EntryRegistrationDigestInput{
		Tenant: 1, Book: x.book.ID, Company: x.person.Company, Store: "4001", Key: key, Login: login, Name: name,
	})
	x.db.Client.HcmPerRegistration.Create().SetTenantID(1).SetIssueBookID(x.book.ID).SetIssuerMember(int64(x.maker.User.MembershipID)).
		SetCompanyKey(x.person.Company).SetRegKey(key).SetSubjectKey(subject).SetState("VERIFIED").SetVerifiedRef(verified).
		SetBodyDigest(d.Body).SetScopeDigest(d.Scope).SaveX(x.ctx)
	return key
}

// TestPER0037FormalCycle 第一份新单不得依赖旧来源或旧占编批准件。
func TestPER0037FormalCycle(t *testing.T) {
	x := startFormal0037(t)
	x.employ0037(t, formalApplicant0037{})
}

// seatLimit0037 默认沿用四人编制，特定用例可显式改为零或一人。
func (x *formal0037) seatLimit0037() int64 {
	if x.limit != nil {
		return *x.limit
	}
	return 4
}

// fillFormal0037 完成正式发单、本人填写和十项核验，保留提交前状态供并发和冻结用例使用。
func (x *formal0037) fillFormal0037(t *testing.T, a formalApplicant0037) *intake0035 {
	t.Helper()
	x.prepareApplicant0037(t, a)
	d := x.register0037(t)
	v := x.fill0037(t, d)
	v.verifyAllEntries37(t)
	// 并发前记录最后一次电话核实后的原单版本，用来检查败方是否被改写。
	v.refresh0037(t)
	x.checker.call(t, approvalPath+"desk", object{"tab": "pending"}, 200)
	return v
}
