// 资料权限的版本、租户隔离、独立门店和恢复沿用。
package directory

import (
	"encoding/json"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPER0013FieldVersions 用一批现行记录核实两级版本与实际读取内容。
func TestPER0013FieldVersions(t *testing.T) {
	ctx, db := dirEntFixture(t)
	company := per.InitialFieldMatrix()
	store := per.InitialFieldMatrix()
	store["storeView"]["salary"] = "read"
	// 已关版、异公司和异租户都不能覆盖本次读取。
	db.HcmPerFieldPolicy.CreateBulk(
		matrixRow13(db, 1, company).SetEndedAt(time.Now()), matrixRow13(db, 2, company),
		matrixRow13(db, 3, store).SetOrgID(10), matrixRow13(db, 4, store).SetOrgID(20).SetMode("INHERIT"),
		matrixRow13(db, 5, store).SetTenantID(2), matrixRow13(db, 6, store).SetCompanyKey("other"),
	).ExecX(ctx)
	// 多门店共用一次读取。
	versions, err := perstore.LoadFieldVersions(ctx, db, 1, []string{"company"})
	if err != nil {
		t.Fatal(err)
	}
	checkVersions13(t, versions)
}

// matrixRow13 构造独立内存库的策略版本。
func matrixRow13(db *ent.Client, n int64, matrix per.FieldMatrix) *ent.HcmPerFieldPolicyCreate {
	raw, err := json.Marshal(matrix)
	// 合成资料不允许序列化失败。
	if err != nil {
		panic(err)
	}
	return db.HcmPerFieldPolicy.Create().SetTenantID(1).SetCompanyKey("company").SetActorKey("actor").
		SetMemberID(2).SetBindingID(3).SetCommandID(n).SetReasonRef(1).SetEdition(n).SetMode("INDEPENDENT").SetMatrix(raw)
}

// checkVersions13 独立店取原矩阵，恢复店即使保存过旧内容仍取公司当前矩阵。
func checkVersions13(t *testing.T, versions perstore.FieldVersions) {
	t.Helper()
	// 未授权范围不能用缺失版本作为默认开放。
	if _, ok := versions.Resolve("other", 10); ok {
		t.Fatal("越过公司边界")
	}
	// 未单设与已恢复都沿用公司，但要能区分锁内复核版本。
	for org, want := range map[int64]int64{0: 0, 10: 3, 20: 4, 30: 0} {
		v, ok := versions.Resolve("company", org)
		if !ok || v.Company != 2 || v.Store != want || v.Independent != (org == 10) ||
			v.Matrix.Allows("storeView", "salary", false) != (org == 10) || v.Matrix.Allows("storeView", "salary", true) {
			t.Fatalf("门店 %d 版本或权限错误", org)
		}
	}
}

// TestPER0013MissingMatrix 缺公司基线不授权，残缺矩阵不能回退到初始权限。
func TestPER0013MissingMatrix(t *testing.T) {
	ctx, db := dirEntFixture(t)
	versions, err := perstore.LoadFieldVersions(ctx, db, 1, []string{"company"})
	// 首次配置前仅管理端可以预览初始值。
	if _, ok := versions.Resolve("company", 0); err != nil || ok {
		t.Fatal("无配置误放行", err)
	}
	bad := per.InitialFieldMatrix()
	delete(bad["handle"], "name")
	matrixRow13(db, 1, bad).ExecX(ctx)
	// 读取异常必须上报。
	if _, err = perstore.LoadFieldVersions(ctx, db, 1, []string{"company"}); err == nil {
		t.Fatal("残缺版本误放行")
	}
}
