// 原组织树必须合法，开通只读核对，不能自动删除或拼接历史节点。
package provision

import (
	"context"
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/app/admin/service/internal/data/ent/tenant"
)

// blocked 检查待核分类、未产生映射且原始企业仍然保留。
func blocked(t *testing.T, ctx context.Context, db *ent.Client, in Input) {
	t.Helper()
	if _, err := Apply(ctx, db, in); !errors.Is(err, ErrReview) || db.HcmProvision.Query().CountX(ctx) != 0 ||
		db.HcmBookOrg.Query().CountX(ctx) != 0 || db.HcmBook.Query().CountX(ctx) != 1 {
		t.Fatal("冲突未被隔离或原账套发生变化")
	}
}

// TestInvalidTree 核准了唯一根也不能忽略现有的环、同级重名、跨企业父子关系和无效期限。
func TestInvalidTree(t *testing.T) {
	ctx, db := isolated(t)
	in := previous(t, ctx, db)
	in.RootOrgID = makeRoot(ctx, db, in, "principal")
	a := db.OrgUnit.Create().SetTenantID(in.TenantID).SetParentID(in.RootOrgID).SetCode("one").SetName("门店").SetStatus("ON").SaveX(ctx)
	b := db.OrgUnit.Create().SetTenantID(in.TenantID).SetParentID(in.RootOrgID).SetCode("two").SetName("其他门店").SetStatus("ON").SaveX(ctx)
	db.OrgUnit.UpdateOneID(a.ID).SetParentID(a.ID).ExecX(ctx)
	blocked(t, ctx, db, in)
	db.OrgUnit.UpdateOneID(a.ID).SetParentID(in.RootOrgID).SetName("其他门店 ").ExecX(ctx)
	blocked(t, ctx, db, in)
	// 恢复合法名称后，还要核实日期和父级企业。
	db.OrgUnit.UpdateOneID(a.ID).SetName("门店").SetStartAt(time.Now().Add(time.Hour)).SetEndAt(time.Now()).ExecX(ctx)
	blocked(t, ctx, db, in)
	checkParent(t, ctx, db, in)
	db.OrgUnit.UpdateOneID(a.ID).SetParentID(b.ID).ExecX(ctx)
	_, err := Apply(ctx, db, in)
	must(t, err)
}

// checkParent 子组织不能引用另一企业的父级，即使原根本身没有歧义。
func checkParent(t *testing.T, ctx context.Context, db *ent.Client, in Input) {
	t.Helper()
	id := db.OrgUnit.Query().Where(orgunit.Code("one")).OnlyIDX(ctx)
	in.TenantID = db.Tenant.Create().SetCode("foreign").SetName("其他客户").SaveX(ctx).ID
	foreign := makeRoot(ctx, db, in, "duplicate")
	db.OrgUnit.UpdateOneID(id).ClearStartAt().ClearEndAt().SetParentID(foreign).ExecX(ctx)
	in.TenantID = db.Tenant.Query().Where(tenant.Code(in.CustomerKey)).OnlyIDX(ctx)
	blocked(t, ctx, db, in)
}

// TestExistingMapping 受控存量初始账套已有完全一致的组织映射只能复用，不得新建一条重复汇总。
func TestExistingMapping(t *testing.T) {
	ctx, db := isolated(t)
	in := previous(t, ctx, db)
	in.RootOrgID = makeRoot(ctx, db, in, "source")
	original := db.HcmBookOrg.Create().SetTenantID(int64(in.TenantID)).SetBookID(in.InitialBookID).SetOrgID(int64(in.RootOrgID)).
		SetPurpose("SUMMARY").SetBusiness("HR").SetIncludeChildren(true).SetValidFrom(time.Now().Add(-time.Hour)).SetEvidence("原核准").SaveX(ctx)
	_, err := Apply(ctx, db, in)
	must(t, err)
	if db.HcmBookOrg.Query().CountX(ctx) != 1 || db.HcmBookOrg.Query().OnlyX(ctx).ID != original.ID {
		t.Fatal("原映射已存在仍重复建账")
	}
}
