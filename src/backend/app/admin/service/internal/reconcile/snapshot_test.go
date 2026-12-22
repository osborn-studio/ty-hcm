// 统一关系切换前按真实 PostgreSQL 数据核对新增、缺失和原编号内容变化。
package reconcile

import (
	"context"
	"crypto/rand"
	"os"
	"testing"

	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/pkg/entgo/viewer"
)

// testDB 严格限定本机 plat_test 专用库，一次测试只持有一个临时模式。
func testDB(t *testing.T) (*localdb.Database, context.Context) {
	t.Helper()
	dsn := os.Getenv("PLAT_TEST_DSN")
	// 缺少专用目标时不得连接其他实例。
	if dsn == "" {
		t.Skip("未提供隔离测试库")
	}
	ctx := viewer.NewSystemViewerContext(t.Context())
	db, err := localdb.OpenTest(ctx, dsn)
	check(t, err)
	t.Cleanup(db.Close)
	check(t, db.Prepare(ctx))
	return db, ctx
}

// check 任何准备或读取失败均使演练失败。
func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// TestSnapshotDiff 验证同一主键的内容变化与新增、缺失均能被识别。
func TestSnapshotDiff(t *testing.T) {
	db, ctx := testDB(t)
	a, err := db.Account(ctx, "synthetic", rand.Text())
	check(t, err)
	before, err := Capture(ctx, db.Client)
	check(t, err)
	// 数据库内实际修改姓名，并新增同客户角色。
	db.Client.User.UpdateOneID(a.UserID).SetRealname("改名验收").ExecX(ctx)
	r := db.Client.Role.Create().SetTenantID(a.TenantID).SetCode("test-role").SetName("测试角色").SaveX(ctx)
	after, err := Capture(ctx, db.Client)
	check(t, err)
	// 还原前出现真实增量必须阻断，不能无提示覆盖。
	verifyDiff(t, before, after, Key{Table: "sys_roles", ID: int64(r.ID)})
}

// verifyDiff 正向和反向比较，确保内容修改和记录丢失可定位。
func verifyDiff(t *testing.T, before, after Snapshot, want Key) {
	t.Helper()
	diff := Compare(before, after)
	if diff.CanRestore() || len(diff.Added) != 1 || diff.Added[0] != want || len(diff.Changed) != 1 || diff.Changed[0].Table != "sys_users" {
		t.Fatal(diff)
	}
	reverse := Compare(after, before)
	if len(reverse.Missing) != 1 || reverse.Missing[0] != want || reverse.CanSwitch() {
		t.Fatal(reverse)
	}
}
