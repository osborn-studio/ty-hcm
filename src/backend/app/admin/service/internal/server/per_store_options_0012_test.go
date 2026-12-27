// 按真实直授和公司、单店资料版的交集验证店长可选原文与原件。
package server_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/pkg/entgo/viewer"
)

// storeOptions12 按资料种类明确用途，原件不用普通读取替代。
var storeOptions12 = map[string]string{
	"salary": "read", "history.salary": "read", "identity.kind": "read", "identity.number": "read", "identity.photo": "original",
	"bank.name": "read", "bank.number": "read", "bank.holder": "read", "bank.photo": "original", "exitReason": "read", "exitExplanation": "read",
}

// storeCatalog12 两店同样有平台授权，实际差异只来自资料版。
func storeCatalog12(items []object) []object {
	fields := object{"name": []string{"read"}, "staffNo": []string{"read"}}
	for key, use := range storeOptions12 {
		fields[key] = []string{use}
	}
	stores := []object{{"id": "a", "kind": "STORE", "name": "一店", "key": "4001", "group": ""}, {"id": "b", "kind": "STORE", "name": "二店", "key": "4002", "group": ""}}
	profile := object{"fields": fields, "states": []string{"ACTIVE"}}
	return append(fieldCatalog13(items), object{"id": "per.storeView", "name": "看本店资料", "action": "storeView", "resource": "personnel", "profile": profile, "objects": stores})
}

// TestPER0012StoreOptions 甲店始终沿用公司版，乙店另开只读后恢复，平台直授始终未变。
func TestPER0012StoreOptions(t *testing.T) {
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	a := approvalChecker(t, entryAt(t, personnelFixture(t, storeCatalog12), "4001", "upload", "withdraw", "verify"))
	for _, id := range []string{"a", "b"} {
		grant := directRequest(t, a.fixture, a.account, "GRANT")
		grant["itemId"], grant["objectId"] = "per.storeView", id
		directCommit(t, a.fixture, grant)
	}
	l := fieldLabWith13(t, a)
	l.appoint13(t)
	l.initMatrix13(t)
	l.checkOptions12(t, false)
	// 所有可选格只开放乙店读取。
	q := form13(t, l.reader, 4002)
	for key := range storeOptions12 {
		matrixCells13(q, "storeView")[key] = "read"
	}
	preview13(t, l.reader, q)
	save13(t, l.reader, q)
	l.checkOptions12(t, true)
	l.inheritOptions12(t)
	l.checkOptions12(t, false)
}

// inheritOptions12 按实际公司版恢复，不能重用最初保存的版本凭据。
func (l *fieldLab13) inheritOptions12(t *testing.T) {
	t.Helper()
	q := form13(t, l.reader, 4002)
	delete(q, "data")
	q["mode"], q["updateMask"] = "INHERIT", "mode"
	preview13(t, l.reader, q)
	save13(t, l.reader, q)
}

// checkOptions12 资料版本与两份真实直授在同一个事务中查得，不能拼接两店权限。
func (l *fieldLab13) checkOptions12(t *testing.T, enabled bool) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := l.db.Client.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	versions, err := perstore.LoadFieldVersions(ctx, tx.Client(), 1, []string{"A"})
	ensure(t, err)
	rows := tx.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.storeView")).AllX(ctx)
	if len(rows) != 2 {
		t.Fatal("两店直授不全")
	}
	// 用真实门店键查版，不能相信请求指定的版号。
	for _, row := range rows {
		org, err := per.RecordID(row.ScopeKey)
		ensure(t, err)
		v, ok := versions.Resolve("A", org)
		if !ok || row.ScopeKey != fmt.Sprint(org) {
			t.Fatal("门店资料版缺失")
		}
		checkOptionsGrant12(t, row, v.Matrix, enabled && org == 4002)
	}
}

// checkOptionsGrant12 同时核对名册授权的可用用途和正式业务读取，不能只检查矩阵格值。
func checkOptionsGrant12(t *testing.T, d *ent.HcmDirectGrant, m per.FieldMatrix, want bool) {
	t.Helper()
	now := time.Now().UTC()
	q := policy.Request{Tenant: d.TenantID, Book: d.BookID, Member: d.MembershipID, Actor: "manager", At: now, Date: now.Format(time.DateOnly), State: "ACTIVE", Action: d.ActionCode, Objects: []string{d.ObjectID}}
	g := policy.Grant{Tenant: q.Tenant, Book: q.Book, Member: q.Member, Menu: d.ResourceCode, Action: d.ActionCode, Enabled: d.MenuEnabled,
		From: d.ValidFrom, Until: d.ValidUntil, First: d.DateFrom.Format(time.DateOnly), Last: d.DateTo.Format(time.DateOnly), Objects: q.Objects, Ceiling: q.Objects}
	ensure(t, json.Unmarshal(d.FieldPolicy, &g.Fields))
	ensure(t, json.Unmarshal(d.StateSet, &g.State))
	// 名册先取平台核准上限，实际读取须再叠加门店版。
	upper := per.RosterReadFields(q.Action, q.State, g.Fields)
	a := per.FieldAccess{Subject: "employee"}
	for key, use := range storeOptions12 {
		q.Fields = map[string]string{key: use}
		if !slices.Contains(upper[key], use) || a.AllowsVersion(q, []policy.Grant{g}, m) != want || m.Allows(q.Action, key, false) != want {
			t.Errorf("门店 %s 资料 %s 期望可读 %t，授权筛选 %v，实际读取 %t", d.ScopeKey, key, want, upper[key], a.AllowsVersion(q, []policy.Grant{g}, m))
		}
	}
}

// TestPER0012OptionsRoster 原件按独立用途呈送，不能把合法名册整行筛空。切换门店版后旧页立即失效。
func TestPER0012OptionsRoster(t *testing.T) {
	a := approvalAt(t, storeCatalog12, "4001")
	spec := onboardFixture(t, a)
	out := executionReady(t, a)
	authorizeOnboard(t, a, spec)
	approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	perDirect(t, a.fixture, a.account, "storeView")
	// 先开证件原件和历史金额，不开放工资时只剔除历史金额。
	m := matrixRecord12{4001, "INDEPENDENT", per.InitialFieldMatrix()}
	m.fields["storeView"]["identity.photo"] = "read"
	m.fields["storeView"]["history.salary"] = "read"
	m.save(t, a)
	q := object{"day": spec["arrivalDate"]}
	page := rosterQuery(t, a.checker, q)
	row := oneRoster(t, page)
	if row["staffNo"] != "0007" || row["cardTail"] != nil {
		t.Fatal("原件用途影响了普通名册或越权带出卡尾")
	}
	(matrixRecord12{4001, "INHERIT", per.InitialFieldMatrix()}).save(t, a)
	q["snapshot"] = page["snapshot"]
	fieldClosed(t, a.checker.call(t, rosterPath+"detail", object{"query": q, "key": row["key"]}, 409))
}
