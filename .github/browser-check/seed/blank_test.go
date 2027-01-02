//go:build uxacceptance

// 空白企业场景，只有一名管理员和预设角色，用于目录、单账套和开账用例。
package localdb

import (
	"os"
	"time"

	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopetest"
	"go-wind-admin/pkg/entgo/viewer"
)

// blankScenes 场景名到造数动作，只差运行模式和开账核准。
var blankScenes = map[string]func(x *otherRun){
	"legacy":    func(x *otherRun) { x.blank(directory.LegacyMode) },
	"directory": func(x *otherRun) { x.blank(directory.DirectoryMode) },
	"workspace": func(x *otherRun) { x.blank(directory.WorkspaceMode); x.manager() },
	"books":     func(x *otherRun) { x.blank(directory.BooksMode); x.openings() },
}

// blank 建立首名管理员、预设角色和一个账套的管理授权。
func (x *otherRun) blank(mode directory.Mode) {
	ctx := x.t.Context()
	a, err := x.db.Account(ctx, os.Getenv("PLAT_ADMIN"), os.Getenv("PLAT_PASSWORD"))
	checkFixture(x.t, err)
	checkFixture(x.t, roles.New(x.db.Client).EnsurePresets(ctx, a.TenantID))
	checkFixture(x.t, x.db.BindAdmin(ctx, a))
	scopetest.Grant(x.t, x.db.Client, scopetest.Principal{Tenant: a.TenantID, User: a.UserID, Member: a.MembershipID})
	if mode != directory.LegacyMode {
		checkFixture(x.t, directory.SeedPermissions(viewer.NewSystemViewerContext(ctx), x.db.Client))
	}
	x.assemble(mode)
}

// manager 首名管理员列为可转授人，旧角色入口才能读取业务上限。
func (x *otherRun) manager() {
	x.publish("PLAT_SCOPE_CATALOG_FILE", []kv{{"tenantId": 1, "bookId": "1", "version": demoVersion,
		"managers": []kv{{"userId": 1, "personKey": "operator"}}, "items": []kv{thing("schedule.view", "查看排班", "schedule", "view", selfObject)}}})
}

// openings 集团下两个品牌，各有一份已核准、未使用的开账组合。
func (x *otherRun) openings() {
	ctx, db := viewer.NewSystemViewerContext(x.t.Context()), x.db.Client
	root := db.OrgUnit.Create().SetTenantID(1).SetName("合成集团").SetCode("ROOT").SetType("COMPANY").SaveX(ctx)
	b := db.HcmBook.Query().OnlyX(ctx)
	db.HcmProvision.Create().SetTenantID(1).SetRootOrgID(int64(root.ID)).SetInitialBookID(b.ID).
		SetAdminUserID(1).SetState("ACTIVE").SetKind("GROUP").SetTimeZone(b.TimeZone).
		SetCustomerKey("approved-1").SetRequestKey("seed").SetOperator("setup").SetEvidence("review").SetDigest("test").ExecX(ctx)
	db.HcmBookOrg.Create().SetTenantID(1).SetBookID(b.ID).SetOrgID(int64(root.ID)).SetPurpose("SUMMARY").
		SetBusiness("HR").SetIncludeChildren(true).SetValidFrom(time.Now().Add(-time.Hour)).SetEvidence("approved").ExecX(ctx)
	now, rows := time.Now().UTC(), []kv{}
	for _, v := range [][2]string{{"A", "品牌甲"}, {"B", "品牌乙"}} {
		org := db.OrgUnit.Create().SetTenantID(1).SetParentID(root.ID).SetCode(v[0]).SetName(v[1]).SetType("COMPANY").SaveX(ctx)
		rows = append(rows, kv{"tenantId": 1, "operatorId": 1, "memberId": 1, "epoch": 1, "approvalId": "grant-" + v[0],
			"from": now.Add(-time.Minute).Format(time.RFC3339), "until": now.Add(3 * time.Hour).Format(time.RFC3339),
			"orgId": org.ID, "adminId": 1, "adminMemberId": 1, "adminEpoch": 1, "business": "HR", "purpose": "PRIMARY", "includeChildren": true, "evidence": "独立核准第1版"})
	}
	x.publish("PLAT_BOOK_APPROVAL_FILE", rows)
}
