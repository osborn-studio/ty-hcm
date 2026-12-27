// 真实 0011 保护目录仅安装到本例 OpenTest 创建的随机模式，绝不改变公共连接或写入开关。
package server_test

import (
	"crypto/rand"
	"database/sql"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/lib/pq"

	"go-wind-admin/app/admin/service/internal/data/migrations"
	"go-wind-admin/pkg/entgo/viewer"
)

// guardDB14 按合成账套的实际模式打开独立连接，清理责任仍属于原测试。
func guardDB14(t *testing.T, f *fixture) (*sql.DB, string) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	schema, err := f.db.Client.HcmBook.Query().Aggregate(func(*entsql.Selector) string { return "current_schema()" }).String(ctx)
	ensure(t, err)
	u, err := url.Parse(os.Getenv("PLAT_TEST_DSN"))
	ensure(t, err)
	if u.Hostname() != "127.0.0.1" || u.Path != "/plat_test" || !strings.HasPrefix(schema, "plat_") {
		t.Fatal("仅限随机回环测试模式")
	}
	// 新池不得借其他用例的默认搜索路径。
	args := u.Query()
	args.Set("search_path", schema)
	u.RawQuery = args.Encode()
	db, err := sql.Open("postgres", u.String())
	ensure(t, err)
	t.Cleanup(func() { ensure(t, db.Close()) })
	return db, schema
}

// guardFence14 只创建和删除本例模拟的已停用旧写入人，安装人及目标从测试数据库回读。
func guardFence14(t *testing.T, db *sql.DB, schema string) migrations.PERFence {
	t.Helper()
	var actual, installer string
	ensure(t, db.QueryRowContext(t.Context(), "SELECT current_schema(), session_user").Scan(&actual, &installer))
	if schema != actual {
		t.Fatal("连接模式与测试用例不一致")
	}
	role := "retired_" + strings.ToLower(rand.Text())
	_, err := db.ExecContext(t.Context(), "CREATE ROLE "+pq.QuoteIdentifier(role)+" NOLOGIN")
	ensure(t, err)
	// 仅删除上述新建的测试角色。
	t.Cleanup(func() {
		_, err := db.Exec("DROP ROLE " + pq.QuoteIdentifier(role))
		ensure(t, err)
	})
	return migrations.PERFence{Version: "0011", Installer: installer, Retired: []string{role}, Frozen: true}
}

// guardDocket14 通过现有迁移入口整组安装，不执行选择性的测试替身 DDL。
func guardDocket14(t *testing.T, f *fixture) {
	t.Helper()
	db, schema := guardDB14(t, f)
	ctx := t.Context()
	before, err := f.db.PERInventory(ctx)
	ensure(t, err)
	restored, err := migrations.CapturePER(ctx, db)
	ensure(t, err)
	// 仅模拟隔离模式的部署许可，目标版本不从待测数据库推导。
	p := migrations.PERPermit{Database: "plat_test", Schema: schema, Expires: time.Now().Add(time.Minute).Unix(),
		Before: before, Restored: restored, Fence: guardFence14(t, db, schema), Created: before.Fingerprint, Installed: migrations.PERGuardFingerprint()}
	ensure(t, migrations.PreparePER(ctx, db, p, func() error { t.Fatal("误入兼容扩展"); return nil }))
	after, err := f.db.PERInventory(ctx)
	ensure(t, err)
	if after.Stage != "0011" || after.Fingerprint != p.Installed {
		t.Fatal("保护目录不匹配")
	}
}

// TestPER0014Guard 整组保护下仍可保存未送草稿，不提前立受理和占用。
func TestPER0014Guard(t *testing.T) {
	a := rosterFixture(t)
	a.db.Client.OrgUnit.Create().SetID(4001).SetTenantID(1).SetCode("S1").SetName("一店").SetType("DIVISION").ExecX(viewer.NewSystemViewerContext(t.Context()))
	guardDocket14(t, a.fixture)
	a.reader.call(t, draftPath+"create", draftCreate(), 200)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmRevision.Query().OnlyX(ctx).ApprovalState != "DRAFT" || db.HcmPerExclusion.Query().ExistX(ctx) || db.HcmPerClaim.Query().ExistX(ctx) {
		t.Fatal("保存草稿提前立了在办或来源")
	}
}
