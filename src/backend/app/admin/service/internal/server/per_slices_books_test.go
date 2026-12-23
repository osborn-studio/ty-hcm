// 汇总账套只读展示同一真实源段，不能取得主核算可采用结论。
package server_test

import (
	"encoding/json"
	"fmt"
	"slices"
	// 以下依赖仅为合成预约夹具：在事务内用真实记录建立尚未生效的分账归属。
	"go-wind-admin/app/admin/service/internal/cleanup"
	// 以下依赖用于真实映射和名册范围回读。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbookorg"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	// 以下依赖用于成员、角色投影、模板上限和目录回读。
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/memberwrite"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopelimit"
	"go-wind-admin/pkg/entgo/viewer"
	// 独立目录和批准件只写入本用例的临时文件。
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// TestPERSlicesBooks 通过真实开账和切账核验：先证无资格 403，补齐独立资格后同源跨账可见且旧快照失效。
func TestPERSlicesBooks(t *testing.T) {
	a, spec := livePayrollRoster(t)
	primary := payrollPreview(t, a.reader, payrollQuery(spec), 200)
	book := payrollSummaryBook(t, a, spec)
	requirePayrollSummaryMapping(t, a, spec, book)
	// 仅开账时查阅人没有第二账套资格，开账不是授权。
	requirePayrollNoSummaryQualification(t, a, book)
	// 补齐第二账套目录、企业角色模板和分账成员范围后，查阅人才能跨账进入。
	payrollSummaryAccess(t, a, book)
	a.reader.token = a.reader.call(t, "books/select", object{"bookId": book}, 200)["access_token"].(string)
	// 切换到获权汇总账套后，原主账套快照不得继续使用。
	q := payrollQuery(spec)
	q["snapshot"] = primary["snapshot"]
	payrollPreview(t, a.reader, q, 409)
	delete(q, "snapshot")
	reply := payrollPreview(t, a.reader, q, 200)
	checkPayrollSummaryReply(t, a, spec, reply)
	requireSamePayrollSource(t, primary, reply)
}

// payrollSummaryBook 以独立批准件开设汇总账套，映射自入职月首日当地零点起生效。
func payrollSummaryBook(t *testing.T, a *approvalEnv, spec object) any {
	t.Helper()
	approval := payrollSummaryApproval(t, a, spec["arrivalDate"].(string)[:7])
	path := filepath.Join(t.TempDir(), "payroll-summary.json")
	raw, err := json.Marshal([]object{approval})
	ensure(t, err)
	// 批准原件只写入本用例的临时目录。
	ensure(t, os.WriteFile(path, raw, 0600))
	t.Setenv("PLAT_BOOK_APPROVAL_FILE", path)
	return a.call(t, "books", bookPayload(approval, "PAYROLL_SUMMARY"), 200)["id"]
}

// payrollSummaryApproval 汇总范围覆盖甲公司及其门店，不授予额外名册字段。
// 首管为开账管理员，以便其后在初始账套配置企业模板、在第二账套办理成员范围；映射自入职月首日当地零点生效，日内起点没有批准的起算日。
func payrollSummaryApproval(t *testing.T, a *approvalEnv, month string) object {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	org := db.OrgUnit.Query().Where(orgunit.Code("A")).OnlyIDX(ctx)
	id := db.User.Query().Where(user.Username(a.login["username"].(string))).OnlyIDX(ctx)
	member := db.Membership.Query().Where(membership.UserID(id)).OnlyIDX(ctx)
	epoch := db.HcmAccountEpoch.GetX(ctx, int64(id)).Version
	// 历史映射须覆盖观察月份，起点取账套当地零点而不是日内时刻。
	loc, err := time.LoadLocation(a.book.TimeZone)
	ensure(t, err)
	from, err := time.ParseInLocation("2006-01", month, loc)
	ensure(t, err)
	return object{"tenantId": a.book.TenantID, "operatorId": id, "memberId": member, "epoch": epoch,
		"approvalId": "grant-payroll-summary", "orgId": org, "adminId": id, "adminMemberId": member, "adminEpoch": epoch,
		"from": from.Format(time.RFC3339), "until": time.Now().UTC().Add(time.Hour).Format(time.RFC3339),
		"business": "HR", "purpose": "SUMMARY", "includeChildren": true, "evidence": "工资预览独立汇总核准"}
}

// payrollSummaryID 把开账回执的十进制账套文本还原为编号。
func payrollSummaryID(t *testing.T, book any) int64 {
	t.Helper()
	id, err := strconv.ParseInt(fmt.Sprint(book), 10, 64)
	ensure(t, err)
	return id
}

// requirePayrollSummaryMapping 回读真实映射：第二账套只有汇总用途，且自入职月首日当地零点整段覆盖观察月份。
func requirePayrollSummaryMapping(t *testing.T, a *approvalEnv, spec object, id any) {
	t.Helper()
	mapping := a.db.Client.HcmBookOrg.Query().Where(hcmbookorg.BookID(payrollSummaryID(t, id))).OnlyX(viewer.NewSystemViewerContext(t.Context()))
	if mapping.Purpose != "SUMMARY" || !mapping.IncludeChildren {
		t.Fatal("第二账套不是获准的汇总映射", mapping.Purpose)
	}
	// 日内起点没有批准的起算日决定，映射须按当地零点覆盖该月。
	loc, err := time.LoadLocation(a.book.TimeZone)
	ensure(t, err)
	first, err := time.ParseInLocation("2006-01", spec["arrivalDate"].(string)[:7], loc)
	ensure(t, err)
	if !mapping.ValidFrom.Equal(first) || mapping.ValidUntil != nil {
		t.Fatal("汇总映射未按批准零点覆盖观察月份", mapping.ValidFrom, first)
	}
}

// requirePayrollNoSummaryQualification 仅开账而未授权时，查阅人没有第二账套候选，选账必须 403。
func requirePayrollNoSummaryQualification(t *testing.T, a *approvalEnv, book any) {
	t.Helper()
	a.reader.call(t, "books/select", object{"bookId": book}, 403)
	// 被拒的切换不签发新会话，候选和当前选择都不含第二账套。
	candidates := a.reader.call(t, "books", nil, 200)
	items, _ := candidates["items"].([]any)
	for _, item := range items {
		if item.(object)["id"] == book {
			t.Fatal("未授权的第二账套进入候选")
		}
	}
	if candidates["selectedId"] == book {
		t.Fatal("无资格时仍选中了第二账套")
	}
}

// payrollSummaryAccess 补齐第二账套资格：独立目录、企业角色模板和分账成员范围，开账本身不授予任何权限。
// 分账只能对本账已有当前或预约分配者的账号办理，合成预约只建立归属；实际名册范围仍走真实分配流程。
func payrollSummaryAccess(t *testing.T, a *approvalEnv, book any) {
	t.Helper()
	// 第二账套目录沿用主账套的名册事项字段和管理人，须先于企业模板发布。
	version := payrollSummaryCatalog(t, book)
	// 企业角色模板只能在初始账套由全企业管理人合规配置，不改动主账套既有授权。
	role := payrollSummaryTemplate(t, a.fixture, book, version)
	// 分账不能对从未归属的账号直接分配；合成预约只以真实记录建立本账归属，不是授权。
	reserved := payrollSummaryReservation(t, a, payrollSummaryID(t, book), role)
	// 尚未生效的预约不等于当前名册权，无资格选账仍须 403。
	requirePayrollNoSummaryQualification(t, a, book)
	// 成员范围由管理员重新登录的独立会话在第二账套办理，不占用主账套会话。
	admin := payrollSummaryAdmin(t, a, book)
	// 实际名册范围走真实分配流程，memberwrite 随之关闭同角色的旧预约。
	payrollSummaryMember(t, a, admin, role)
	requirePayrollSummaryMember(t, a, payrollReaderID(t, a), payrollSummaryID(t, book))
	requirePayrollReservationClosed(t, a, reserved)
}

// payrollSummaryAdmin 为管理员建立重新登录的独立会话并选中第二账套；选账会作废原令牌，故不占用主账套会话。
func payrollSummaryAdmin(t *testing.T, a *approvalEnv, book any) *fixture {
	t.Helper()
	admin := *a.fixture
	admin.token = admin.call(t, "login", admin.login, 200)["access_token"].(string)
	admin.token = admin.call(t, "books/select", object{"bookId": book}, 200)["access_token"].(string)
	return &admin
}

// payrollSummaryTemplate 在初始账套新建并启用独立企业角色，再经真实模板为第二账套核准名册事项上限。
func payrollSummaryTemplate(t *testing.T, f *fixture, book any, version string) uint32 {
	t.Helper()
	draft := bookRoleAction(t, f, object{"action": "CREATE", "name": "工资汇总查看", "code": "payroll-summary", "description": "汇总账套只读查看工资分段"})
	enabled := bookRoleAction(t, f, object{"action": "ENABLE", "id": draft["id"], "expectedVersion": draft["version"]})
	// 模板规则只覆盖第二账套的名册事项和门店，期限短于主账套名册直授。
	rule := object{"bookId": fmt.Sprint(book), "sourceVersion": version, "itemId": "per.roster", "objectIds": []string{"a"},
		"until": time.Now().UTC().Add(6 * time.Hour).Format(time.RFC3339)}
	f.approveTemplate(t, templateRequest(f.roleView(t, enabled["id"]), "EDIT", []object{rule}))
	return uint32(enabled["id"].(float64))
}

// payrollSummaryMember 由管理员在第二账套经真实分配流程办理成员范围：模板上限内选择名册事项与门店，业务日覆盖入职当月及次月。
func payrollSummaryMember(t *testing.T, a *approvalEnv, admin *fixture, role uint32) {
	t.Helper()
	c := allocationCase{fixture: admin, roleID: role}
	in := c.input(t, payrollReaderID(t, a), choice("per.roster", "a"))
	pick := in["choices"].([]object)[0]
	days := payrollRosterDays(t, a.book.TimeZone)
	// 成员业务日与主账套名册直授同口径，期限不超过模板核准的上限。
	pick["dateFrom"], pick["dateTo"] = days.first, days.last
	in["until"] = time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	c.call(t, allocationChange, c.review(t, in), 200)
}

// payrollReservation 记录合成预约的分配与范围编号，供实际分配后单独核对被关闭。
type payrollReservation struct {
	assignment int64 // 尚未生效的预约分配编号
	scope      int64 // 预约分配对应的成员范围编号
}

// payrollSummaryReservation 仅为合成测试夹具：分账不能对从未归属的账号直接分配，故按 holo_members_books_test.go 的预约先例，
// 在事务内以真实核准的第二账套角色、模板修订及其门店对象、查阅人当前有效人员绑定和管理人操作者，建立一条尚未生效的预约作为本账归属。
func payrollSummaryReservation(t *testing.T, a *approvalEnv, book int64, role uint32) payrollReservation {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := a.db.Client.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	// 预约输入只取真实记录：两小时后生效、三小时后结束，位于模板上限内。
	in := payrollSummaryReserveInput(t, a, book, role)
	id, err := memberwrite.Apply(ctx, tx, in)
	ensure(t, err)
	ensure(t, tx.Commit())
	// 提交后回读预约分配及其范围编号，核实此刻尚未生效、未撤销：建立的是归属而不是当前名册权。
	reserved := payrollReservation{assignment: id, scope: a.db.Client.HcmMemberScope.Query().Where(hcmmemberscope.AssignmentID(id)).OnlyIDX(ctx)}
	if row := a.db.Client.HcmAssignment.GetX(ctx, id); row.RevokedAt != nil || !row.ValidFrom.After(time.Now().Add(time.Hour)) {
		t.Fatal("合成预约不是尚未生效的待生效段", row.RevokedAt, row.ValidFrom)
	}
	return reserved
}

// payrollSummaryReserveInput 预约输入全部取自真实记录：查阅人的成员与当前有效人员绑定、管理人操作者，
// 以及刚经真实模板核准的第二账套名册修订及其门店对象；来源版本即本账套目录版本。
func payrollSummaryReserveInput(t *testing.T, a *approvalEnv, book int64, role uint32) memberwrite.Input {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	now, reader := time.Now().UTC(), payrollReaderID(t, a)
	// 成员、当前有效人员绑定和操作者均为真实记录，不伪造身份。
	member := db.Membership.Query().Where(membership.UserID(reader)).OnlyIDX(ctx)
	binding := db.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(reader)), hcmpersonbinding.EndedAtIsNil(), hcmpersonbinding.BoundAtLTE(now)).OnlyX(ctx)
	operator := db.User.Query().Where(user.Username(a.login["username"].(string))).OnlyIDX(ctx)
	// 上限取模板为第二账套核准的名册修订及其门店对象。
	grant := db.HcmGrant.Query().Where(hcmgrant.BookID(book), hcmgrant.RoleID(int64(role)), hcmgrant.ActionCode("roster"), hcmgrant.Effect("ALLOW")).OnlyX(ctx)
	object := payrollSummaryObject(t, grant)
	// 预约两小时后生效、三小时后结束，须落在模板核准的上限之内。
	from, until := now.Add(2*time.Hour), now.Add(3*time.Hour)
	if !grant.ValidUntil.After(until) {
		t.Fatal("合成预约越过模板核准上限", grant.ValidUntil, until)
	}
	scope := memberwrite.Scope{GrantID: grant.ID, Kind: object.Kind, Key: object.Key, Source: object.Source, DateFrom: from, DateTo: until}
	return memberwrite.Input{TenantID: a.book.TenantID, BookID: book, RoleID: int64(role), MembershipID: int64(member), BindingID: binding.ID,
		ActorID: int64(operator), At: now, From: from, Until: until, Reason: "第二账套合成预约", Scopes: []memberwrite.Scope{scope}}
}

// payrollSummaryObject 取模板为第二账套核准的名册门店对象：类型、稳定键和来源版本均沿用真实修订，与主账套名册直授同店。
func payrollSummaryObject(t *testing.T, grant *ent.HcmGrant) scopelimit.Object {
	t.Helper()
	objects, err := scopelimit.Decode(grant)
	ensure(t, err)
	// 模板规则只核准名册直授的同一家门店，须恰好命中一次。
	var found []scopelimit.Object
	for _, object := range objects {
		if object.Kind == "STORE" && object.Key == "4001" {
			found = append(found, object)
		}
	}
	if len(found) != 1 {
		t.Fatal("第二账套模板上限的名册门店不唯一", objects)
	}
	return found[0]
}

// requirePayrollReservationClosed 实际分配后预约记录被 memberwrite 关闭：分配及其范围均已撤销、版本随关闭递增，
// 且关闭早于原定生效时刻、此刻仍未生效，预约从未构成当前名册权。
func requirePayrollReservationClosed(t *testing.T, a *approvalEnv, reserved payrollReservation) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	assignment := db.HcmAssignment.GetX(ctx, reserved.assignment)
	scope := db.HcmMemberScope.GetX(ctx, reserved.scope)
	// 分配与范围均被同角色的实际分配关闭，版本各由新建的 1 递增为 2。
	if assignment.RevokedAt == nil || scope.RevokedAt == nil || assignment.Version != 2 || scope.Version != 2 {
		t.Fatal("合成预约未被实际分配关闭", assignment.Version, scope.Version)
	}
	// 关闭时刻早于原定生效时刻，且生效时刻仍在两小时后，预约未取得当前读权。
	if !assignment.RevokedAt.Before(assignment.ValidFrom) || !assignment.ValidFrom.After(time.Now().Add(time.Hour)) {
		t.Fatal("合成预约曾生效为当前名册权", assignment.RevokedAt, assignment.ValidFrom)
	}
}

// payrollSummaryCatalog 在隔离目录文件中补入第二账套的独立目录：同一门店名册事项与字段、同一管理人，返回其目录版本。
func payrollSummaryCatalog(t *testing.T, book any) string {
	t.Helper()
	catalogs := payrollCatalogs(t)
	// 此时目录文件只含主账套，第二账套尚未发布。
	if len(catalogs) != 1 {
		t.Fatal("主账套目录数量错误", len(catalogs))
	}
	// 管理人沿用开账管理员，版本与主账套一致。
	second := scopecatalog.Catalog{TenantID: catalogs[0].TenantID, BookID: fmt.Sprint(book), Version: catalogs[0].Version, Managers: catalogs[0].Managers}
	second.Items = payrollRosterCatalogItems(catalogs[0].Items)
	publishPayrollCatalog(t, append(catalogs, second))
	return second.Version
}

// payrollCatalogs 读取当前已发布的隔离目录文件。
func payrollCatalogs(t *testing.T) []scopecatalog.Catalog {
	t.Helper()
	raw, err := os.ReadFile(os.Getenv("PLAT_SCOPE_CATALOG_FILE"))
	ensure(t, err)
	var catalogs []scopecatalog.Catalog
	ensure(t, json.Unmarshal(raw, &catalogs))
	return catalogs
}

// publishPayrollCatalog 把完整目录写入本用例新的隔离文件。
func publishPayrollCatalog(t *testing.T, catalogs []scopecatalog.Catalog) {
	t.Helper()
	data, err := json.Marshal(catalogs)
	ensure(t, err)
	file := filepath.Join(t.TempDir(), "payroll-scopes.json")
	ensure(t, os.WriteFile(file, data, 0600))
	t.Setenv("PLAT_SCOPE_CATALOG_FILE", file)
}

// payrollRosterCatalogItems 第二账套只复用主账套的名册事项原样。
func payrollRosterCatalogItems(items []scopecatalog.Item) []scopecatalog.Item {
	var out []scopecatalog.Item
	// 其他经办、审批事项不在第二账套开放。
	for _, item := range items {
		if item.ID == "per.roster" {
			out = append(out, item)
		}
	}
	return out
}

// requirePayrollSummaryMember 回读查阅人在第二账套的独立角色成员来源：分配、名册范围、企业模板上限和平台投影，不借用主账套直授。
// 只读当前已生效且未撤销的分配及其范围；已关闭的合成预约由 requirePayrollReservationClosed 单独核对。
func requirePayrollSummaryMember(t *testing.T, a *approvalEnv, reader uint32, book int64) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	member := db.Membership.Query().Where(membership.UserID(reader)).OnlyIDX(ctx)
	// 排除已撤销和尚未生效的预约段，只回读实际分配建立的当前有效段。
	assignment := db.HcmAssignment.Query().Where(hcmassignment.BookID(book), hcmassignment.MembershipID(int64(member)),
		hcmassignment.RevokedAtIsNil(), hcmassignment.ValidFromLTE(time.Now())).OnlyX(ctx)
	scope := db.HcmMemberScope.Query().Where(hcmmemberscope.AssignmentID(assignment.ID), hcmmemberscope.BookID(book)).OnlyX(ctx)
	// 分配与范围归属同一独立角色和第二账套的名册门店，当前有效且未撤销。
	requirePayrollSummaryActive(t, scope, assignment)
	requirePayrollSummaryDays(t, scope, payrollRosterDays(t, a.book.TimeZone))
	requirePayrollSummaryLimit(t, db, scope)
	requirePayrollSummaryRole(t, db, member, assignment.RoleID)
	// 第二账套不出现任何直授，跨账资格只能来自角色成员范围。
	if db.HcmDirectGrant.Query().Where(hcmdirectgrant.UserID(int64(reader)), hcmdirectgrant.BookID(book)).CountX(ctx) != 0 {
		t.Fatal("第二账套出现名册直授")
	}
}

// requirePayrollSummaryActive 分配与范围须为同一角色的第二账套名册门店，半开时段覆盖当前且均未撤销。
func requirePayrollSummaryActive(t *testing.T, scope *ent.HcmMemberScope, assignment *ent.HcmAssignment) {
	t.Helper()
	now := time.Now()
	if scope.RoleID != assignment.RoleID || scope.BookID != assignment.BookID || scope.ScopeKind != "STORE" || scope.ScopeKey != "4001" {
		t.Fatal("第二账套名册范围与角色分配不对应", scope.RoleID, scope.BookID, scope.ScopeKey)
	}
	// 分配与范围都从办理时刻起生效，并保留到模板核准的期限。
	if assignment.RevokedAt != nil || scope.RevokedAt != nil || !assignment.ValidUntil.After(now) || !scope.ValidUntil.After(now) {
		t.Fatal("第二账套名册成员范围未生效或已撤销", assignment.ValidUntil, scope.ValidUntil)
	}
}

// requirePayrollSummaryDays 成员业务日须覆盖入职当月和次月整月，与主账套名册直授同口径。
func requirePayrollSummaryDays(t *testing.T, scope *ent.HcmMemberScope, days payrollDays) {
	t.Helper()
	// 闭区间首末均不得窄于主账套名册直授批准的业务日。
	if scope.DateFrom.Format(time.DateOnly) > days.first || scope.DateTo.Format(time.DateOnly) < days.last {
		t.Fatal("第二账套名册业务日未覆盖入职当月和次月", scope.DateFrom, scope.DateTo)
	}
}

// requirePayrollSummaryLimit 成员范围须逐项落在第二账套同一企业模板上限内，来源版本一致。
func requirePayrollSummaryLimit(t *testing.T, db *ent.Client, scope *ent.HcmMemberScope) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	grant := db.HcmGrant.Query().Where(hcmgrant.ID(scope.GrantID)).OnlyX(ctx)
	objects, err := scopelimit.Decode(grant)
	ensure(t, err)
	want := scopelimit.Object{Kind: scope.ScopeKind, Key: scope.ScopeKey, Source: scope.SourceVersion}
	// 上限为允许、菜单启用，并包含成员范围内的同一门店和目录版本。
	if grant.BookID != scope.BookID || grant.RoleID != scope.RoleID || grant.ActionCode != "roster" || grant.Effect != "ALLOW" || !grant.MenuEnabled || !slices.Contains(objects, want) {
		t.Fatal("第二账套名册成员范围不在企业模板上限内", grant.Effect, objects)
	}
}

// requirePayrollSummaryRole 角色须为本用例新建并启用的独立自定义企业角色，成员角色投影当前有效。
func requirePayrollSummaryRole(t *testing.T, db *ent.Client, member uint32, role int64) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	profile := db.HcmRoleProfile.GetX(ctx, role)
	link := db.MembershipRole.Query().Where(membershiprole.MembershipID(member), membershiprole.RoleID(uint32(role))).OnlyX(ctx)
	// 不借用预设角色；平台投影须已激活且尚未结束。
	if profile.Kind != "CUSTOM" || profile.State != "ENABLED" || link.Status != membershiprole.StatusActive || link.EndAt == nil || !link.EndAt.After(time.Now()) {
		t.Fatal("第二账套名册资格不是独立企业角色的成员来源", profile.Kind, profile.State, link.Status)
	}
}

// checkPayrollSummaryReply 全部行字段仍来自原主账套，汇总结果不可采用。
func checkPayrollSummaryReply(t *testing.T, a *approvalEnv, spec, reply object) {
	t.Helper()
	row := oneRoster(t, reply)
	checkPayrollRow(t, a, spec, row)
	requirePayrollSingle(t, reply, false)
	if row["bookId"] != spec["bookId"] {
		t.Fatal("跨账展示改写了主核算账套", row["bookId"], spec["bookId"])
	}
}

// requireSamePayrollSource 跨账前后的源段、批准修订和行摘要必须一致。
func requireSamePayrollSource(t *testing.T, primary, summary object) {
	t.Helper()
	before, after := oneRoster(t, primary), oneRoster(t, summary)
	// 同源字段不得因切账发生变化。
	for _, key := range []string{"segmentNo", "bookId", "revisionId", "approvalVersion", "digest"} {
		if after[key] != before[key] {
			t.Fatal("跨账展示改变真实来源", key, after[key], before[key])
		}
	}
}
