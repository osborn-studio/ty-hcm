// 本机开发库初始化只允许明确的隔离目标。
package localdb

import (
	"context"
	"crypto/rand"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/pkg/entgo/viewer"
	"os"
	"testing"
)

// 未指定隔离库也必须验证连接保护。
func TestLocalTarget(t *testing.T) {
	for _, v := range []string{"", "postgres://127.0.0.1/hr", "postgres://db/plat_dev", "postgres://127.0.0.1/plat_dev?host=db", "postgres://127.0.0.1/plat_dev?options=bad"} {
		if validTarget(v) {
			t.Fatal("连接范围校验失败")
		}
	}
	if !validTarget("postgres://127.0.0.1:56432/plat_dev?sslmode=disable") {
		t.Fatal("无法识别开发库")
	}
}

// 空库建立账号后重复引导也不能覆盖密码或追加第二名管理员。
func TestBootstrapAccount(t *testing.T) {
	raw := os.Getenv("PLAT_TEST_DSN")
	if raw == "" {
		t.Skip("未提供专用测试库")
	}
	db, err := OpenTest(t.Context(), raw)
	if err != nil {
		t.Fatal("建立隔离测试模式失败", err)
	}
	defer db.Close()
	ctx := viewer.NewSystemViewerContext(t.Context())
	a := seedAccount(t, ctx, db)
	if a.UserID == 0 || a.TenantID == 0 || a.MembershipID == 0 {
		t.Fatal("初始化缺少成员")
	}
	if _, err = db.Account(ctx, "operator", rand.Text()); err == nil {
		t.Fatal("重复初始化被接受")
	}
	count, err := db.Client.User.Query().Where(user.TenantIDEQ(a.TenantID)).Count(ctx)
	if err != nil || count != 1 {
		t.Fatal("账号重复")
	}
}

// 生成合成凭据，仅用于本次测试。
func seedAccount(t *testing.T, ctx context.Context, db *Database) Account {
	if err := db.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	a, err := db.Account(ctx, "operator", rand.Text())
	if err != nil {
		t.Fatal(err)
	}
	return a
}
