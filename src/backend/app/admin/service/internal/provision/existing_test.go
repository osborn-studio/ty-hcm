// 存量客户补建根和已有根、账套的核准复用。绝不按企业名接管历史。
package provision

import (
	"context"
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/adminseed"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/roles"
)

// must 只输出测试准备或开通错误分类。
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("隔离样本准备或开通失败 %T", err)
	}
}

// previous 创建未经过开通命令的原平台账号、预设、初始账套、授权和审计。
func previous(t *testing.T, ctx context.Context, db *ent.Client) Input {
	t.Helper()
	in := approved()
	tx, err := db.Tx(ctx)
	must(t, err)
	defer cleanup.Finish(tx.Rollback)
	a, err := localdb.AccountInTx(ctx, tx, in.Username, in.Password)
	must(t, err)
	must(t, roles.EnsurePresetsInTx(ctx, tx, a.TenantID))
	rid, err := localdb.BindInTx(ctx, tx, a)
	must(t, err)
	in.InitialBookID, err = adminseed.Create(ctx, tx, adminseed.Input{TenantID: a.TenantID, UserID: a.UserID, MembershipID: a.MembershipID,
		RoleID: rid, Code: in.BookCode, Name: in.BookName, TimeZone: in.TimeZone, Evidence: in.Evidence, From: in.From, Until: in.Until})
	must(t, err)
	must(t, tx.Commit())
	return oldInput(in, a)
}

// oldInput 已知原账号和账套时不重新指定授权或凭据。
func oldInput(in Input, a localdb.Account) Input {
	in.TenantID, in.AdminUserID = a.TenantID, a.UserID
	in.Name, in.CustomerKey, in.AdminName = "本地验收企业", "plat-local", "平台管理员"
	in.Password, in.From, in.Until = "", time.Time{}, time.Time{}
	return in
}

// TestExistingBook 缺根时补建，切换前后必须保留首管资格、原始授权和身份。
func TestExistingBook(t *testing.T) {
	ctx, db := isolated(t)
	in := previous(t, ctx, db)
	prior := db.HcmAssignment.Query().OnlyX(ctx)
	fake := in
	fake.AdminUserID++
	if _, err := Apply(ctx, db, fake); !errors.Is(err, ErrReview) || db.OrgUnit.Query().CountX(ctx) != 0 {
		t.Fatal("无权接管不能自动补根")
	}
	r, err := Apply(ctx, db, in)
	must(t, err)
	now := db.HcmAssignment.Query().OnlyX(ctx)
	if r.InitialBookID != in.InitialBookID || r.AdminUserID != int64(in.AdminUserID) || db.OrgUnit.Query().CountX(ctx) != 1 ||
		now.ID != prior.ID || !now.ValidUntil.Equal(prior.ValidUntil) || db.HcmBook.Query().CountX(ctx) != 1 {
		t.Fatal("补根重置了原始授权或账套")
	}
}

// makeRoot 复用原企业根的稳定标识，原外码与新客户号无须相同。
func makeRoot(ctx context.Context, db *ent.Client, in Input, code string) uint32 {
	return db.OrgUnit.Create().SetTenantID(in.TenantID).SetCode(code).SetName(in.Name).
		SetType("COMPANY").SetStatus("ON").SaveX(ctx).ID
}

// TestExistingRoot 已有企业和根只建缺少的部分，必须提供可验证的本企业原始编号。
func TestExistingRoot(t *testing.T) {
	ctx, db := isolated(t)
	in := approved()
	in.TenantID = db.Tenant.Create().SetCode(in.CustomerKey).SetName(in.Name).SetAuditStatus("APPROVED").SetStatus("ON").SaveX(ctx).ID
	id := makeRoot(ctx, db, in, "old")
	if _, err := Apply(ctx, db, in); !errors.Is(err, ErrReview) {
		t.Fatal("不能按名称猜测根编号")
	}
	in.RootOrgID = id
	r, err := Apply(ctx, db, in)
	must(t, err)
	if r.RootOrgID != int64(id) || db.OrgUnit.Query().CountX(ctx) != 1 || db.Tenant.Query().CountX(ctx) != 1 {
		t.Fatal("原企业或组织编号被替换")
	}
}

// TestAmbiguous 多根或跨客户编号不能靠图省事任选一个。
func TestAmbiguous(t *testing.T) {
	ctx, db := isolated(t)
	in := previous(t, ctx, db)
	in.RootOrgID = makeRoot(ctx, db, in, "old")
	makeRoot(ctx, db, in, "other")
	if _, err := Apply(ctx, db, in); !errors.Is(err, ErrReview) || db.HcmProvision.Query().CountX(ctx) != 0 ||
		db.HcmBookOrg.Query().CountX(ctx) != 0 || db.OrgUnit.Query().CountX(ctx) != 2 {
		t.Fatal("有歧义的根被合并或部分建账")
	}
}
