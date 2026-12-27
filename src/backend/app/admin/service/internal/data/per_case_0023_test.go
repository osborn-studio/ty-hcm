// 发单使用本机 PostgreSQL 独立模式。只建 Ent 模型，跨表迁移另随整批核验。
package data

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/accountwrite"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/pkg/entgo/viewer"
)

// entryDB 每个用例只操作独立模式与合成资料。
func entryDB(t *testing.T) (context.Context, *ent.Client) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	dsn := os.Getenv("PLAT_TEST_DSN")
	// 避免普通单测误连本机服务。
	if dsn == "" {
		t.Skip("需要隔离 PostgreSQL")
	}
	db, err := localdb.OpenTest(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(db.Close)
	require.NoError(t, db.Client.Schema.Create(ctx))
	return ctx, db.Client
}

// entryFixture 合成已核实登记及其原单。
func entryFixture(ctx context.Context, c *ent.Client) EntryRegistration {
	tenant := c.Tenant.Create().SetCode("fixture").SetName("合成企业").SetStatus("ON").SaveX(ctx)
	original := c.HcmCase.Create().SetTenantID(int64(tenant.ID)).SetBookID(3).SetBusinessCode("PER").
		SetObjectKey("case-entry").SetCompanyKey("company").SaveX(ctx)
	return EntryRegistration{Tenant: tenant.ID, Book: 3, Case: original.ID, Command: 11, Issuer: 2, Company: "company",
		Key: "registration", Subject: "registration", VerifiedRef: "verified", BodyDigest: strings.Repeat("a", 64), ScopeDigest: strings.Repeat("b", 64),
		Login: "employee", Name: "合成员工", At: time.Now().UTC().Truncate(time.Second)}
}

// acceptEntry 提交合成发单。
func acceptEntry(t *testing.T, ctx context.Context, c *ent.Client, in EntryRegistration) {
	t.Helper()
	tx, err := c.Tx(ctx)
	require.NoError(t, err)
	id, err := RegisterEntry(ctx, tx, in)
	require.NoError(t, err)
	require.Equal(t, in.Case, id)
	require.NoError(t, tx.Commit())
}

// TestPER0023Register 本人和代录都从同一命令受理，重传不重复建立账号或通知。
func TestPER0023Register(t *testing.T) {
	ctx, c := entryDB(t)
	in := entryFixture(ctx, c)
	acceptEntry(t, ctx, c, in)
	in.Command++
	acceptEntry(t, ctx, c, in)
	// 只建立一个待核入口，不增加正式工作或人员。
	e := c.HcmPerEntryAccess.Query().OnlyX(ctx)
	require.Equal(t, "PENDING", e.State)
	require.True(t, e.Dedicated)
	require.Nil(t, e.BindingID)
	require.Equal(t, int64(c.Membership.Query().OnlyX(ctx).ID), e.MemberID)
	require.Equal(t, int64(c.User.Query().OnlyX(ctx).ID), e.UserID)
	require.Equal(t, 1, c.HcmPerDelivery.Query().CountX(ctx))
	require.Zero(t, c.HcmPerPerson.Query().CountX(ctx))
	require.Zero(t, c.HcmPerEmployment.Query().CountX(ctx))
}

// TestPER0023Conflict 已受理改内容与冒用其他企业账套都拒绝。
func TestPER0023Conflict(t *testing.T) {
	ctx, c := entryDB(t)
	in := entryFixture(ctx, c)
	acceptEntry(t, ctx, c, in)
	tx, err := c.Tx(ctx)
	require.NoError(t, err)
	in.BodyDigest = strings.Repeat("c", 64)
	_, err = RegisterEntry(ctx, tx, in)
	require.ErrorIs(t, err, accountwrite.ErrConflict)
	// 账号复用不能绕过登记范围。
	in.BodyDigest = strings.Repeat("a", 64)
	in.Book++
	_, err = RegisterEntry(ctx, tx, in)
	require.Error(t, err)
	require.NoError(t, tx.Rollback())
}

// TestPER0023Rollback 原单写入和开户由同一事务回滚。
func TestPER0023Rollback(t *testing.T) {
	ctx, c := entryDB(t)
	tx, err := c.Tx(ctx)
	require.NoError(t, err)
	in := entryFixture(ctx, tx.Client())
	_, err = RegisterEntry(ctx, tx, in)
	require.NoError(t, err)
	require.NoError(t, tx.Rollback())
	// 不得遗留已建用户、通知、登记或原单。
	require.Zero(t, c.HcmCase.Query().CountX(ctx))
	require.Zero(t, c.User.Query().CountX(ctx))
	require.Zero(t, c.HcmPerRegistration.Query().CountX(ctx))
	require.Zero(t, c.HcmPerDelivery.Query().CountX(ctx))
}
