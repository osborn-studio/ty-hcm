// 核实名称取自本企业的组织版本、岗位和账套目录。
package server_test

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"go-wind-admin/pkg/entgo/viewer"
	"os"
	"testing"
	"time"
)

// TestPERPage0003Names 同一批多种编号与没有匹配名称的行分开处理。
func TestPERPage0003Names(t *testing.T) {
	a := onboardSetup(t)
	onboardFixture(t, a)
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := a.db.Client
	row := db.HcmOrgVersion.Query().Where(hcmorgversion.OrgID(4001)).OnlyX(ctx)
	// 新旧版本在分界日只选一条。
	next := row.ValidFrom.AddDate(0, 0, 1)
	db.HcmOrgVersion.UpdateOne(row).SetValidUntil(next).ExecX(ctx)
	db.HcmOrgVersion.Create().SetTenantID(1).SetOrgID(4001).SetParentID(*row.ParentID).SetKind("STORE").SetName("新一店").SetCode("S1").SetStatus("ON").
		SetApprovalID("rename").SetEvidence("更名").SetActorID(1).SetValidFrom(next).SetEffectiveAt(row.EffectiveAt.Add(24 * time.Hour)).ExecX(ctx)
	checkNames3(t, a, row.ValidFrom, "一店")
	checkNames3(t, a, next, "新一店")
}

// checkNames3 核对顺序、空值与缺失占位。
func checkNames3(t *testing.T, a *approvalEnv, day time.Time, store string) {
	t.Helper()
	path := t.TempDir() + "/catalog.json"
	raw := fmt.Sprintf(`[{"tenantId":1,"bookId":"%d","version":"v1","payGroups":[{"id":"g","name":"月薪"}],"worksites":[{"id":"site","name":"东区"}]}]`, a.book.ID)
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PLAT_SCOPE_CATALOG_FILE", path)
	ctx := viewer.NewSystemViewerContext(t.Context())
	// 业务编码与组织编号均取历史名称。
	keys := data.NameKeys{Store: "4001", Department: "S1", Position: "post1", Relation: "FULL", PayGroup: "g", Worksite: "site", Company: "unknown"}
	got, err := data.LoadPersonnelNames(ctx, a.db.Client, data.NameBatch{Tenant: 1, Book: a.book.ID, Day: day, Rows: []data.NameKeys{keys, {}, keys}})
	want := data.NameKeys{Store: store, Department: store, Position: "合成店员", Relation: "全职", PayGroup: "月薪", Worksite: "东区", Company: "名称未设置"}
	if err != nil || len(got) != 3 || got[0] != want || got[2] != want || got[1].Store != "名称未设置" {
		t.Fatal("批量名称与业务日不符", err)
	}
}
