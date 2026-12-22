// 组织移动只收回受影响的范围，未变化的门店、工资组和管理员资格继续有效。
package orgscope

import (
	"context"
	"os"
	"slices"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/orgperiod"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestAffected 直属门店移动时子部门也应复核，改名和新增节点不改变在任授权。
func TestAffected(t *testing.T) {
	before := map[uint32]orgperiod.Node{
		1: {ID: 1, Kind: "GROUP", Status: "ON"}, 2: {ID: 2, ParentID: 1, Kind: "BRAND", Brand: "A", Status: "ON"},
		3: {ID: 3, ParentID: 1, Kind: "BRAND", Brand: "B", Status: "ON"}, 4: {ID: 4, ParentID: 2, Kind: "STORE", Brand: "A", Status: "ON"},
		5: {ID: 5, ParentID: 4, Kind: "DEPARTMENT", Status: "ON"}, 6: {ID: 6, ParentID: 2, Kind: "STORE", Brand: "A", Status: "ON"},
	}
	after := map[uint32]orgperiod.Node{1: before[1], 2: before[2], 3: before[3], 5: before[5]}
	after[4] = orgperiod.Node{ID: 4, ParentID: 3, Brand: "B", Kind: "STORE", Status: "ON"}
	after[6] = orgperiod.Node{ID: 6, ParentID: 2, Brand: "A", Kind: "STORE", Status: "ON", LeaderID: 19, Name: "改名"}
	after[7] = orgperiod.Node{ID: 7, ParentID: 2, Brand: "A", Kind: "STORE", Status: "ON"}
	if got := Affected(before, after); !slices.Equal(got, []uint32{4, 5}) {
		t.Fatalf("移动范围错误 %v", got)
	}
}

// example 保存独立模式下同一核算企业的测试状态。
type example struct {
	ctx        context.Context // 企业核准操作上下文
	db         *ent.Client     // 隔离测试连接
	at         time.Time       // 变更生效时刻
	book       int64           // 所属账套
	grant      int64           // 真实角色修订
	assignment int64           // 目标成员在该角色的分配
}

// postgres 每次新建专用隔离模式，使用正式外键、范围排斥与有效期约束。
func postgres(t *testing.T) *example {
	t.Helper()
	raw := os.Getenv("PLAT_TEST_DSN")
	if raw == "" {
		t.Skip("未配置本机隔离库")
	}
	ctx := viewer.NewSystemViewerContext(t.Context())
	db, err := localdb.OpenTest(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	// 建立新的平台表和业务约束。
	if err = db.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	f := &example{ctx: ctx, db: db.Client, at: time.Now().UTC().Truncate(time.Second).Add(time.Hour)}
	f.prepare()
	return f
}

// prepare 使用合成账号和真实账套、授权、分配关系。
func (f *example) prepare() {
	f.book = f.db.HcmBook.Create().SetTenantID(1).SetCode("main").SetName("主账").SetStatus("ENABLED").SetTimeZone("UTC").SaveX(f.ctx).ID
	f.db.HcmRoleProfile.Create().SetID(8).SetTenantID(1).SetKind("CUSTOM").SetNameKey("manager").SetState("ENABLED").ExecX(f.ctx)
	from, until := f.at.Add(-time.Hour), f.at.AddDate(0, 0, 3)
	// 角色上限和成员分配各一份，只改变各叶级对象的核准范围。
	f.grant = f.db.HcmGrant.Create().SetTenantID(1).SetBookID(f.book).SetRoleID(8).SetRuleKey("scope:test").
		SetPermissionID(7).SetMenuID(9).SetMenuEnabled(true).SetEffect("ALLOW").SetResourceCode("attendance").SetActionCode("read").
		SetFieldPolicy([]byte(`{}`)).SetStateSet([]byte(`[]`)).SetCeiling([]byte(`[]`)).SetReason("核准").
		SetValidFrom(from).SetValidUntil(until).SaveX(f.ctx).ID
	f.assignment = f.db.HcmAssignment.Create().SetTenantID(1).SetBookID(f.book).SetRoleID(8).SetMembershipID(3).
		SetAssignedBy(9).SetValidFrom(from).SetValidUntil(until).SetReason("原有分配").SaveX(f.ctx).ID
}

// scope 同一成员可分别拥有各门店和工资组上的不同明示范围。
func (f *example) scope(kind, key string) *ent.HcmMemberScopeCreate {
	return f.db.HcmMemberScope.Create().SetTenantID(1).SetBookID(f.book).SetRoleID(8).
		SetAssignmentID(f.assignment).SetGrantID(f.grant).SetScopeKind(kind).SetScopeKey(key).SetSourceVersion("v1").
		SetValidFrom(f.at.Add(-time.Minute)).SetValidUntil(f.at.AddDate(0, 0, 2)).SetReason("原有范围").
		SetDateFrom(f.at).SetDateTo(f.at.AddDate(0, 0, 2))
}

// TestClose 预约开始前撤销使用独立撤销时刻，保留原有效期和更早的撤销时刻。
func TestClose(t *testing.T) {
	f := postgres(t)
	live := f.scope("STORE", "4").SetRevokedAt(f.at.Add(time.Minute)).SaveX(f.ctx)
	scheduled := f.scope("DEPARTMENT", "5").SetValidFrom(f.at.Add(time.Hour)).SaveX(f.ctx)
	old := f.scope("STORE", "9").SetRevokedAt(f.at.Add(-time.Second)).SaveX(f.ctx)
	other := f.scope("STORE", "6").SaveX(f.ctx)
	payroll := f.scope("PAY_GROUP", "4").SaveX(f.ctx)
	f.apply(t)
	// 当前与尚未开始的范围均应在同一组织时刻关闭。
	for _, sc := range []*ent.HcmMemberScope{live, scheduled} {
		r := f.db.HcmMemberScope.GetX(f.ctx, sc.ID)
		if r.RevokedAt == nil || !r.RevokedAt.Equal(f.at) || r.Version != 2 || !r.ValidUntil.Equal(sc.ValidUntil) {
			t.Fatal("未按变更时刻关闭")
		}
	}
	for _, sc := range []*ent.HcmMemberScope{old, other, payroll} {
		if f.db.HcmMemberScope.GetX(f.ctx, sc.ID).Version != 1 {
			t.Fatal("误撤其他范围")
		}
	}
}

// apply 组织变更与收回业务范围共用事务，重放不再次推进版本。
func (f *example) apply(t *testing.T) {
	t.Helper()
	tx, err := f.db.Tx(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup.Finish(tx.Rollback)
	c := Change{TenantID: 1, At: f.at, IDs: []uint32{4, 5, 9}}
	if n, err := Close(f.ctx, tx, c); err != nil || n != 2 {
		t.Fatalf("实际受影响范围 %d %v", n, err)
	}
	if n, err := Close(f.ctx, tx, c); err != nil || n != 0 {
		t.Fatalf("重放再次关闭 %d %v", n, err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
}
