// 启用名单跨账套补缺经正式入口验证：另一账套既有档案只保留，本公司只补新增任职。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbookorg"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpergrantbasis"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpostversion"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffowner"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// crossBook60 保存第二账套的两套真实会话及其独立授权。
type crossBook60 struct {
	x                  *formal0037 // 共享正式夹具
	book               int64       // 第二账套
	makerUI, checkerUI *fixture    // 第二账套经办与核对会话
	maker, checker     directory.SelfAccess
}

// policyBook60 描述第二账套的一条双签规则及其公司范围。
type policyBook60 struct {
	kind, subtype, key, company string
	spec                        object
}

// TestPER0060CrossBookSupplement 主账在册人员经另一账套名单补本公司任职，原公司资料保持原样。
func TestPER0060CrossBookSupplement(t *testing.T) {
	x := startFormal0037(t)
	b := setupCrossBook60(t, x)
	person, _ := bookEmployee60(t, b, "co1")
	before := snapshotCompany60(t, x, "co1")
	submitBookSupplement60(t, b, person.ID)
	assertCrossBookUnchanged60(t, x, before)
	assertCrossBookAdded60(t, x, person.ID)
	assertOpeningShares60(t, x)
}

// TestPER0060CrossBookScope 任一方缺少主账范围即拒绝，整组不写入第二账套任职。
func TestPER0060CrossBookScope(t *testing.T) {
	x := startFormal0037(t)
	b := setupCrossBook60(t, x)
	b.revokeIn(t, x.book.ID, x.maker.User.UserID, "enroll_submit")
	q := book2Supplement60(t, b)
	b.makerUI.call(t, openingPath60+"preview", q, 403)
	b.restoreIn(t, x.book.ID, x.maker.User.UserID, "enroll_submit")
	b.revokeIn(t, x.book.ID, x.checkerHR.User.UserID, "enroll_check")
	q["snapshot"] = b.makerUI.call(t, openingPath60+"preview", q, 200)["snapshot"]
	sent := b.makerUI.call(t, openingPath60+"submit", q, 200)
	b.checkerUI.call(t, openingPath60+"review", openingCheck60(sent), 403)
	require.Zero(t, x.db.Client.HcmPerEmployment.Query().Where(hcmperemployment.EmployerKey("co2")).CountX(x.ctx))
}

// setupCrossBook60 先经主账正式入口录入在册员工，再建立第二账套的公司规则。
func setupCrossBook60(t *testing.T, x *formal0037) *crossBook60 {
	t.Helper()
	openFirst60(t, x)
	b := &crossBook60{x: x, book: createBook60(t, x)}
	cloneCatalog60(t, x, b.book)
	for _, user := range []uint32{x.maker.User.UserID, x.checkerHR.User.UserID} {
		cloneUserGrants60(t, x, b.book, user)
	}
	b.makerUI, b.checkerUI = loginSelect60(t, x.reader, b.book), loginSelect60(t, x.checker, b.book)
	b.maker, b.checker = selfBook60(t, x, x.reader.login, b.book), selfBook60(t, x, x.checker.login, b.book)
	b.publishPolicies(t)
	return b
}

// createBook60 只建第二账套与独立门店，其余范围由真实授权与规则发布建立。
func createBook60(t *testing.T, x *formal0037) int64 {
	t.Helper()
	ctx, db := x.ctx, x.db.Client
	book := db.HcmBook.Create().SetTenantID(1).SetCode("other").SetName("另账").SetStatus("ENABLED").SetTimeZone(x.book.TimeZone).SaveX(ctx)
	org1 := db.OrgUnit.Query().Where(orgunit.ID(4001)).OnlyX(ctx)
	db.OrgUnit.Create().SetID(4002).SetTenantID(1).SetParentID(*org1.ParentID).SetCode("S2").SetName("二店").SetType("DIVISION").ExecX(ctx)
	// 第二账套按另一门店独立主核算，不能与主账套同一门店重叠主账关系。
	ver := db.HcmOrgVersion.Query().Where(hcmorgversion.OrgID(4001)).OnlyX(ctx)
	db.HcmOrgVersion.Create().SetTenantID(1).SetOrgID(4002).SetParentID(*ver.ParentID).SetKind("STORE").SetName("二店").SetCode("S2").
		SetStatus("ON").SetApprovalID("org-S2").SetEvidence("跨账套组织核准").SetActorID(1).SetValidFrom(ver.ValidFrom).
		SetEffectiveAt(ver.EffectiveAt).SetAppliedAt(*ver.AppliedAt).ExecX(ctx)
	from := db.HcmBookOrg.Query().Where(hcmbookorg.OrgID(4001), hcmbookorg.BookID(x.book.ID), hcmbookorg.Purpose("PRIMARY"), hcmbookorg.Business("HR")).OnlyX(ctx).ValidFrom
	db.HcmBookOrg.Create().SetTenantID(1).SetBookID(book.ID).SetOrgID(4002).SetPurpose("PRIMARY").SetBusiness("HR").
		SetIncludeChildren(true).SetValidFrom(from).SetEvidence("跨账套合成范围").ExecX(ctx)
	return book.ID
}

// cloneCatalog60 复制主账套目录到第二账套，保持同一对象编号与门店键。
func cloneCatalog60(t *testing.T, x *formal0037, book int64) {
	t.Helper()
	cat, err := scopecatalog.Load(1, x.book.ID)
	require.NoError(t, err)
	other := secondCatalog60(t, cat, book)
	// 主账保留原对象键，第二账套按独立门店键发布。
	raw, err := json.Marshal([]scopecatalog.Catalog{cat, other})
	require.NoError(t, err)
	file := filepath.Join(t.TempDir(), "cross-scopes.json")
	require.NoError(t, os.WriteFile(file, raw, 0600))
	t.Setenv("PLAT_SCOPE_CATALOG_FILE", file)
}

// secondCatalog60 深拷贝主账目录，只替换第二账套对象和门店键。
func secondCatalog60(t *testing.T, cat scopecatalog.Catalog, book int64) scopecatalog.Catalog {
	t.Helper()
	body, err := json.Marshal(cat)
	require.NoError(t, err)
	var other scopecatalog.Catalog
	require.NoError(t, json.Unmarshal(body, &other))
	other.BookID = fmt.Sprint(book)
	for i := range other.Items {
		// 每个事项的同一对象编号都指向本账独立门店。
		for j := range other.Items[i].Objects {
			if other.Items[i].Objects[j].ID == "a" {
				other.Items[i].Objects[j].Key = "4002"
			} else {
				other.Items[i].Objects[j].Key = "4003"
			}
		}
	}
	return other
}

// cloneUserGrants60 复制同一账号在主账已核准的直授到第二账套；管理员共享入口只服务初始账套。
func cloneUserGrants60(t *testing.T, x *formal0037, book int64, user uint32) {
	t.Helper()
	rows := x.db.Client.HcmDirectGrant.Query().Where(hcmdirectgrant.TenantID(1), hcmdirectgrant.BookID(x.book.ID),
		hcmdirectgrant.UserID(int64(user)), hcmdirectgrant.RevokedAtIsNil()).AllX(x.ctx)
	for _, g := range rows {
		cloneGrant60(t, x, book, g)
	}
}

// cloneGrant60 一笔授权只改所属账套和门店键，其余期限、字段与身份逐项保留。
func cloneGrant60(t *testing.T, x *formal0037, book int64, g *ent.HcmDirectGrant) {
	t.Helper()
	ceiling := moveCeiling60(t, g.Ceiling)
	// 只改所属账套与门店，期限、字段、对象和绑定逐项保留。
	b := x.db.Client.HcmDirectGrant.Create().SetTenantID(g.TenantID).SetBookID(book).SetVersion(1).
		SetValidFrom(g.ValidFrom).SetValidUntil(g.ValidUntil).SetUserID(g.UserID).SetMembershipID(g.MembershipID).
		SetBindingID(g.BindingID).SetAssignedBy(g.AssignedBy).SetItemID(g.ItemID).SetObjectID(g.ObjectID).SetSourceVersion(g.SourceVersion).
		SetScopeKind(g.ScopeKind).SetScopeKey("4002").SetDateFrom(g.DateFrom).SetDateTo(g.DateTo).SetPermissionID(g.PermissionID).
		SetMenuID(g.MenuID).SetMenuEnabled(g.MenuEnabled).SetEffect(g.Effect).SetResourceCode(g.ResourceCode).SetActionCode(g.ActionCode).
		// 字段与流程授权原样保留，仅受控对象改到第二账套门店。
		SetFieldPolicy(g.FieldPolicy).SetStateSet(g.StateSet).SetCeiling(ceiling).SetReason(g.Reason)
	if g.GroupKey != nil {
		b.SetGroupKey(*g.GroupKey)
	}
	if g.FlowAction != nil {
		b.SetFlowAction(*g.FlowAction)
	}
	if g.NodeCode != nil {
		b.SetNodeCode(*g.NodeCode)
	}
	cloned := b.SaveX(x.ctx)
	cloneBasis60(t, x, g, cloned)
}

// cloneBasis60 复制原直授的独立批准依据到第二账套，授权投影才能继续识别。
func cloneBasis60(t *testing.T, x *formal0037, old, next *ent.HcmDirectGrant) {
	t.Helper()
	book := next.BookID
	rows := x.db.Client.HcmPerGrantBasis.Query().Where(hcmpergrantbasis.TenantID(old.TenantID),
		hcmpergrantbasis.BookID(old.BookID), hcmpergrantbasis.GrantRowID(old.ID), hcmpergrantbasis.AccessLinkIDIsNil()).AllX(x.ctx)
	for _, src := range rows {
		// 原直授均为独立批准，只改账套和授权行主键。
		x.db.Client.HcmPerGrantBasis.Create().SetTenantID(src.TenantID).SetBookID(book).SetVersion(1).
			SetKind(src.Kind).SetGrantRowID(next.ID).SetSourceKey(src.SourceKey).SetBindingID(src.BindingID).
			SetProofRef(src.ProofRef).SetStartAt(src.StartAt).SetNillableEndAt(src.EndAt).SetState(src.State).ExecX(x.ctx)
	}
}

// moveCeiling60 将受控对象键从主账门店改为第二账套门店。
func moveCeiling60(t *testing.T, raw []byte) []byte {
	t.Helper()
	var items []map[string]any
	require.NoError(t, json.Unmarshal(raw, &items))
	for i := range items {
		if items[i]["key"] == "4001" {
			items[i]["key"] = "4002"
		}
	}
	out, err := json.Marshal(items)
	require.NoError(t, err)
	return out
}

// loginSelect60 以独立会话登录并明确选中指定账套，不改变夹具原会话。
func loginSelect60(t *testing.T, f *fixture, book int64) *fixture {
	t.Helper()
	c := *f
	c.token = ""
	c.token = c.call(t, "login", f.login, 200)["access_token"].(string)
	c.token = c.call(t, "books/select", object{"bookId": fmt.Sprint(book)}, 200)["access_token"].(string)
	return &c
}

// selfBook60 经真实登录及选账解析目录服务身份，不借用夹具会话对象。
func selfBook60(t *testing.T, x *formal0037, login object, book int64) directory.SelfAccess {
	t.Helper()
	auth := identity.New(x.db.Client, x.key)
	auth.EnableBookSelection()
	tokens, err := auth.Login(t.Context(), login["username"].(string), login["password"].(string))
	require.NoError(t, err)
	tokens, err = auth.SelectBook(t.Context(), tokens.Access, book)
	require.NoError(t, err)
	a, err := auth.Resolve(t.Context(), tokens.Access)
	require.NoError(t, err)
	return directory.SelfAccess{User: a, Store: roles.New(x.db.Client)}
}

// publish 一次发布第二账套的公司规则，仍由真实准备人与核对人双签。
func (b *crossBook60) publish(t *testing.T, q policyBook60) {
	t.Helper()
	d := b.x.publication11(t, q.kind, q.subtype, q.spec)
	var raw object
	require.NoError(t, json.Unmarshal(d.Draft.Spec, &raw))
	raw["companyKey"], raw["bookScope"], raw["orgScope"] = q.company, []int64{b.book}, []int64{4002}
	raw["zone"], raw["subtype"], raw["schemaVersion"], raw["business"], raw["basis"] = b.x.book.TimeZone, q.subtype, 1, "PER", "source"
	d.Draft.Spec, _ = json.Marshal(raw)
	d.Draft.Kind, d.Draft.Key, d.Draft.From = q.kind, q.key, min(b.x.day, b.x.today0037())
	b.x.confirmDraft11(t, b.maker, b.checker, d)
}

// publishPolicies 发布第二账套的岗位、编制、责任、启用、编号与模板规则。
func (b *crossBook60) publishPolicies(t *testing.T) {
	t.Helper()
	ctx, db := b.x.ctx, b.x.db.Client
	pos := db.Position.Create().SetTenantID(1).SetOrgUnitID(4002).SetCode("post2").SetName("合成店员乙").SetStatus("ON").SaveX(ctx)
	org := db.HcmOrgVersion.Query().Where(hcmorgversion.OrgID(4002)).OnlyIDX(ctx)
	b.publish(t, policyBook60{"APPROVAL", "POST", "rule-POST-co2", "co2", object{"orgVersionId": org, "positionKey": "post2", "employerKey": "co2", "departmentId": 4002, "quotaKey": "quota2", "positionId": pos.ID, "locationKey": "S2", "rosterRevision": 1}})
	post := db.HcmPerPostVersion.Query().Where(hcmperpostversion.BookID(b.book), hcmperpostversion.CompanyKey("co2")).OnlyX(ctx)
	b.publish(t, policyBook60{"APPROVAL", "CAPACITY", "rule-CAPACITY-co2", "co2", object{"positionKey": "post2", "postId": post.ID, "quotaKey": "quota2", "rosterRevision": 1, "limit": 4}})
	b.publish(t, policyBook60{"APPROVAL", "DUTY", "duty-co2", "co2", dutyBody44("co2")})
	b.publish(t, policyBook60{"APPROVAL", "PAYROLL", "rule-PAYROLL-co2", "co2", object{"group": "pay2", "payor": "co2", "currency": "CNY", "unit": "MONTH", "responsibilityVersion": 1}})
	b.publish(t, policyBook60{"APPROVAL", "ENABLE", "rule-ENABLE-co2", "co2", object{"employerKey": "co2", "enabledFrom": b.x.day}})
	b.publish(t, policyBook60{"TEMPLATE", "HISTORY", "rule-HISTORY-co2", "co2", object{"columns": openingHeader60(t), "checkVersion": 1, "signature": strings.Repeat("a", 64)}})
}

// openingHeader60 取专用启用模板实际表头，规则按核准列发布。
func openingHeader60(t *testing.T) []string {
	t.Helper()
	raw, err := perfile.OpeningLayout.Template(nil)
	require.NoError(t, err)
	sheets, err := perfile.ReadWorkbook(raw)
	require.NoError(t, err)
	return sheets[0].Rows[0]
}

// openingRequest60 只构造当前名单原请求。
func openingRequest60(template, content string) object {
	return object{"objectId": "a", "templateKey": template, "requestId": rand.Text(), "content": content}
}

// openingCheck60 核对决定沿用已受理原组及快照。
func openingCheck60(sent object) object {
	return object{"objectId": "a", "requestId": rand.Text(), "groupId": sent["groupId"], "decision": "PASS", "snapshot": sent["snapshot"]}
}

// book2Supplement60 第二账套只受理本公司补缺，原公司共用资料沿用现值。
func book2Supplement60(t *testing.T, b *crossBook60) object {
	t.Helper()
	row := openingRow60(openingSpec60{"0009", "co2", "post2", "4275.00", "2022-06-15"})
	row[6], row[7] = "4002", "4002"
	return openingRequest60("rule-HISTORY-co2", supplementFile60(t, row))
}

// submitBookSupplement60 经第二账套正式入口补本公司任职，原公司档案不变。
func submitBookSupplement60(t *testing.T, b *crossBook60, person int64) {
	t.Helper()
	q := book2Supplement60(t, b)
	prev := b.makerUI.call(t, openingPath60+"preview", q, 200)
	require.Equal(t, "ELIGIBLE", prev["state"])
	q["snapshot"] = prev["snapshot"]
	sent := b.makerUI.call(t, openingPath60+"submit", q, 200)
	require.Equal(t, "APPLIED", b.checkerUI.call(t, openingPath60+"review", openingCheck60(sent), 200)["state"])
	require.Equal(t, person, b.x.db.Client.HcmPerEmployment.Query().Where(hcmperemployment.EmployerKey("co2")).OnlyX(b.x.ctx).PersonID)
}

// bookEmployee60 按公司定位第二账套既有工作及其人员。
func bookEmployee60(t *testing.T, b *crossBook60, company string) (*ent.HcmPerPerson, *ent.HcmPerEmployment) {
	t.Helper()
	job := b.x.db.Client.HcmPerEmployment.Query().Where(hcmperemployment.EmployerKey(company)).OnlyX(b.x.ctx)
	person := b.x.db.Client.HcmPerPerson.GetX(b.x.ctx, job.PersonID)
	return person, job
}

// snapshotCompany60 取指定公司原档案及全部共享资料的只读规范投影。
func snapshotCompany60(t *testing.T, x *formal0037, company string) supplementRows60 {
	t.Helper()
	jobs := x.db.Client.HcmPerEmployment.Query().Where(hcmperemployment.EmployerKey(company)).AllX(x.ctx)
	ids := make([]int64, len(jobs))
	for i, job := range jobs {
		// 任职段与待遇按原公司工作编号批量取回。
		ids[i] = job.ID
	}
	return supplementRows60{
		profiles:    profileRows60(x),
		jobs:        jobRows60(x, jobs),
		segments:    segmentRows60(x, ids),
		pays:        payRows60(x, ids),
		owners:      ownerRowsCompany60(x, company),
		identifiers: identifierRowsCompany60(x, company),
		uses:        useRowsCompany60(x, company),
	}
}

// ownerRowsCompany60 取指定公司号主稳定投影。
func ownerRowsCompany60(x *formal0037, company string) []string {
	rows := x.db.Client.HcmPerStaffOwner.Query().Where(hcmperstaffowner.CompanyKey(company)).AllX(x.ctx)
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, fmt.Sprintf("%d|%s|%s|%s|%s|%d", r.ID, r.CompanyKey, r.StaffNo, r.SubjectKey, r.ProofKey, r.RevisionID))
	}
	return out
}

// identifierRowsCompany60 取指定公司工号标识稳定投影。
func identifierRowsCompany60(x *formal0037, company string) []string {
	rows := x.db.Client.HcmPerIdentifier.Query().Where(hcmperidentifier.Namespace(company)).AllX(x.ctx)
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, fmt.Sprintf("%d|%d|%s|%s|%s|%d|%d|%v|%v", r.ID, r.Version, r.Kind, r.Namespace, r.ValueKey, r.PersonID, r.RevisionID, r.ReplacedBy, r.ValidFrom))
	}
	return out
}

// useRowsCompany60 取指定公司工号用途稳定投影。
func useRowsCompany60(x *formal0037, company string) []string {
	rows := x.db.Client.HcmPerStaffUse.Query().Where(hcmperstaffuse.CompanyKey(company)).AllX(x.ctx)
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, fmt.Sprintf("%d|%d|%s|%s|%d|%d|%d|%d|%v|%v|%d", r.ID, r.Version, r.CompanyKey, r.Role, r.PersonID, ptrVal60(r.EmploymentID), r.OwnerID, ptrVal60(r.IdentifierID), r.ValidFrom, r.ValidUntil, r.RevisionID))
	}
	return out
}

// assertCrossBookUnchanged60 第二账套档案、号主和共享卡值均未被改写。
func assertCrossBookUnchanged60(t *testing.T, x *formal0037, before supplementRows60) {
	t.Helper()
	assertSupplementUnchanged60(t, before, snapshotCompany60(t, x, "co1"))
}

// assertCrossBookAdded60 只新增第二账套一条任职和号主，仍为同一员工与同一份共用资料。
func assertCrossBookAdded60(t *testing.T, x *formal0037, person int64) {
	t.Helper()
	require.Equal(t, 2, x.db.Client.HcmPerEmployment.Query().CountX(x.ctx))
	require.Equal(t, 1, x.db.Client.HcmPerPerson.Query().CountX(x.ctx))
	require.Equal(t, 4, x.db.Client.HcmPerProfile.Query().CountX(x.ctx))
	require.Equal(t, 2, x.db.Client.HcmPerStaffOwner.Query().CountX(x.ctx))
	job := x.db.Client.HcmPerEmployment.Query().Where(hcmperemployment.EmployerKey("co2")).OnlyX(x.ctx)
	require.Equal(t, person, job.PersonID)
	require.Equal(t, "0009", x.db.Client.HcmPerStaffOwner.Query().Where(hcmperstaffowner.CompanyKey("co2")).OnlyX(x.ctx).StaffNo)
}

// revokeIn 为指定账号撤销某账套真实直授；管理员共享入口只服务初始账套，故夹具只落撤销状态。
func (b *crossBook60) revokeIn(t *testing.T, book int64, user uint32, action string) {
	t.Helper()
	g := b.grantIn(t, book, user, action)
	b.x.db.Client.HcmDirectGrant.UpdateOneID(g.ID).SetRevokedAt(time.Now()).SetRevokedBy(1).
		SetRevokeReason("跨账套范围测试").AddVersion(1).ExecX(b.x.ctx)
}

// restoreIn 恢复刚撤销的指定账套直授，原期限与范围不变。
func (b *crossBook60) restoreIn(t *testing.T, book int64, user uint32, action string) {
	t.Helper()
	g := b.grantIn(t, book, user, action)
	b.x.db.Client.HcmDirectGrant.UpdateOneID(g.ID).ClearRevokedAt().ClearRevokedBy().
		ClearRevokeReason().AddVersion(1).ExecX(b.x.ctx)
}

// grantIn 锁定唯一同账套同账号同动作直授，不按撤销状态猜行。
func (b *crossBook60) grantIn(t *testing.T, book int64, user uint32, action string) *ent.HcmDirectGrant {
	t.Helper()
	g := b.x.db.Client.HcmDirectGrant.Query().Where(hcmdirectgrant.TenantID(1), hcmdirectgrant.BookID(book),
		hcmdirectgrant.UserID(int64(user)), hcmdirectgrant.ItemID("per."+action)).OnlyX(b.x.ctx)
	return g
}

// TestPER0060OpeningBookObject 两个独立目录中的门店对象编号不必相同。
func TestPER0060OpeningBookObject(t *testing.T) {
	x := startFormal0037(t)
	b := setupCrossBook60(t, x)
	first, err := scopecatalog.Load(1, x.book.ID)
	require.NoError(t, err)
	second, err := scopecatalog.Load(1, b.book)
	require.NoError(t, err)
	// 保持对象的业务键和授权门店一致，只改主账内部编号。
	renameOpeningObject60(t, x, first)
	raw, err := json.Marshal([]scopecatalog.Catalog{first, second})
	require.NoError(t, err)
	file := filepath.Join(t.TempDir(), "local-scopes.json")
	require.NoError(t, os.WriteFile(file, raw, 0600))
	t.Setenv("PLAT_SCOPE_CATALOG_FILE", file)
	person, _ := bookEmployee60(t, b, "co1")
	submitBookSupplement60(t, b, person.ID)
}

// renameOpeningObject60 目录与合法授权同步换号，乙账仍指向原编号。
func renameOpeningObject60(t *testing.T, x *formal0037, cat scopecatalog.Catalog) {
	t.Helper()
	for _, item := range cat.Items {
		for j := range item.Objects {
			if item.Objects[j].ID == "a" {
				item.Objects[j].ID = "first"
			}
		}
	}
	n := x.db.Client.HcmDirectGrant.Update().Where(hcmdirectgrant.BookID(x.book.ID), hcmdirectgrant.ObjectID("a")).SetObjectID("first").SaveX(x.ctx)
	require.Positive(t, n)
}

// TestPER0060OpeningBookDate 主账授权只覆盖当地今天，另一账套的日历值不能代替。
func TestPER0060OpeningBookDate(t *testing.T) {
	x := startFormal0037(t)
	b := setupCrossBook60(t, x)
	day, err := time.Parse(time.DateOnly, x.day)
	require.NoError(t, err)
	// 业务时钟推进至甲次日凌晨，乙仍在启用日，避免撞到模板尚未生效。
	day = day.AddDate(0, 0, 1)
	at, err := time.ParseInLocation(time.DateOnly, day.Format(time.DateOnly), x.zone)
	require.NoError(t, err)
	x.offset.Store(int64(max(time.Duration(0), time.Until(at.Add(-3*time.Hour)))))
	zone := "Pacific/Kiritimati"
	x.db.Client.HcmBook.UpdateOneID(x.book.ID).SetTimeZone(zone).ExecX(x.ctx)
	g := b.grantIn(t, x.book.ID, x.maker.User.UserID, "enroll_submit")
	g.Update().SetDateFrom(day).SetDateTo(day).ExecX(x.ctx)
	b.grantIn(t, x.book.ID, x.checkerHR.User.UserID, "enroll_check").Update().SetDateFrom(day).SetDateTo(day).ExecX(x.ctx)
	q := book2Supplement60(t, b)
	require.Equal(t, "ELIGIBLE", b.makerUI.call(t, openingPath60+"preview", q, 200)["state"])
	person, _ := bookEmployee60(t, b, "co1")
	submitBookSupplement60(t, b, person.ID)
}
