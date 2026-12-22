// 管理员交接的独立测试夹具，只使用合成身份和本地隔离数据库。
package adminwrite_test

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/accountdirectory"
	"go-wind-admin/app/admin/service/internal/adminwrite"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/enttest"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopetest"
	"go-wind-admin/pkg/entgo/viewer"
	_ "modernc.org/sqlite"
)

// fixture 提供一个已有受控管理员和一个已绑普通成员。
type fixture struct {
	db     *ent.Client      // 当前测试库
	ctx    context.Context  // 业务办理上下文
	roleID uint32           // 受保护预设
	in     adminwrite.Input // 默认在当地跨日边界前预约增设
}

// expect 对照稳定错误分类。
func expect(t *testing.T, got, want error) {
	t.Helper()
	// 业务错误须可经错误链识别。
	if !errors.Is(got, want) {
		t.Fatalf("得到 %v，预期 %v", got, want)
	}
}

// memory 建立单连接内存库并注册清理。
func memory(t *testing.T) *ent.Client {
	t.Helper()
	conn, err := sql.Open("sqlite", "file::memory:?_pragma=foreign_keys(1)")
	expect(t, err, nil)
	// 单连接防止事务切换到另一内存库。
	conn.SetMaxOpenConns(1)
	db := enttest.NewClient(t, enttest.WithOptions(ent.Driver(entsql.OpenDB(dialect.SQLite, conn))))
	t.Cleanup(func() { expect(t, db.Close(), nil) })
	return db
}

// member 建立可登录且有身份版本的普通成员。
func member(ctx context.Context, db *ent.Client, tenant uint32) accountdirectory.Row {
	name := rand.Text()
	u := db.User.Create().SetTenantID(tenant).SetUsername(name).SetStatus("NORMAL").SaveX(ctx)
	m := db.Membership.Create().SetTenantID(tenant).SetUserID(u.ID).SetIsPrimary(true).SetStatus("ACTIVE").SaveX(ctx)
	// 真实覆盖核验要求主凭据、账号和失效版本均有效。
	db.HcmAccountEpoch.Create().SetID(int64(u.ID)).ExecX(ctx)
	db.UserCredential.Create().SetTenantID(tenant).SetUserID(u.ID).SetIdentifier(name).
		SetIsPrimary(true).SetCredential(rand.Text()).SetStatus("ENABLED").ExecX(ctx)
	return accountdirectory.Row{ID: u.ID, MembershipID: m.ID, Status: "NORMAL", Epoch: 1}
}

// prepare 初始化本企业唯一受保护管理员预设和单项管理授权。
func prepare(t *testing.T, db *ent.Client) fixture {
	ctx := viewer.NewSystemViewerContext(t.Context())
	tenant := db.Tenant.Create().SetCode(rand.Text()).SetName("合成企业").SetStatus("ON").SaveX(ctx).ID
	u := member(ctx, db, tenant)
	r := db.Role.Create().SetTenantID(tenant).SetName("系统管理员").SetCode("platform:admin").
		SetIsProtected(true).SetType("TENANT").SetStatus("ON").SaveX(ctx)
	// 现有管理人由初始角色、分配和成员范围共同授权。
	db.HcmRoleProfile.Create().SetID(int64(r.ID)).SetTenantID(int64(tenant)).
		SetNameKey("系统管理员").SetKind("PRESET").SetState("ENABLED").ExecX(ctx)
	db.MembershipRole.Create().SetTenantID(tenant).SetMembershipID(u.MembershipID).SetRoleID(r.ID).SetStatus("ACTIVE").ExecX(ctx)
	book := scopetest.Grant(t, db, scopetest.Principal{Tenant: tenant, User: u.ID, Member: u.MembershipID})
	a := roles.Actor{UserID: u.ID, TenantID: tenant, MembershipID: u.MembershipID, BookID: book, Admin: true, Epoch: 1}
	return fixture{db: db, ctx: viewer.WithMember(t.Context(), u.ID, tenant), roleID: r.ID, in: planned(ctx, db, a)}
}

// planned 固定原管理员截止时刻和第二名账号的已核绑定，跨日终点不属于有效期。
func planned(ctx context.Context, db *ent.Client, a roles.Actor) adminwrite.Input {
	now := time.Now().UTC().Truncate(24 * time.Hour).Add(12 * time.Hour)
	until := now.Add(4 * time.Hour)
	// 每条授权均覆盖上海时区同一天的最后四小时。
	db.HcmAssignment.Update().SetValidFrom(now).SetValidUntil(until).ExecX(ctx)
	db.HcmGrant.Update().SetValidFrom(now).SetValidUntil(until).ExecX(ctx)
	db.HcmMemberScope.Update().SetValidFrom(now).SetValidUntil(until).SetDateFrom(now).SetDateTo(now).ExecX(ctx)
	u := member(ctx, db, a.TenantID)
	u.BoundAt, u.PersonKey = &now, rand.Text()
	u.BindingID = db.HcmPersonBinding.Create().SetUserID(int64(u.ID)).SetBoundAt(now).
		SetPersonKey(u.PersonKey).SetEvidenceRef("合成核验").SaveX(ctx).ID
	return adminwrite.Input{Action: "ADD", Actor: a, Target: u, Now: now, From: now.Add(time.Hour), Until: until, Reason: "合成交接"}
}

// apply 外层按真实业务错误决定提交或回滚。
func (f fixture) apply(t *testing.T, in adminwrite.Input, want error) {
	t.Helper()
	tx, err := f.db.Tx(f.ctx)
	expect(t, err, nil)
	// 失败或断言中止时不可影响后续回读。
	defer cleanup.Finish(tx.Rollback)
	err = adminwrite.Apply(f.ctx, tx, in)
	expect(t, err, want)
	if err == nil {
		expect(t, tx.Commit(), nil)
	}
}
