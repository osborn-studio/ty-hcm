// 受保护安装只能在完整兼容目录内原子切换，旧组织不得取得池化资格。
package migrations

import (
	"context"
	"database/sql"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"strings"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/schema"
	"go-wind-admin/app/admin/service/internal/data/ent/migrate"
)

// applyPERGuard 仅在随机测试模式模拟许可核验之后的单次事务。
func applyPERGuard(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer cleanup.Finish(tx.Rollback)
	if err = installGuarded(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

// TestPER0009Switch 空业务库及含已指派任务的兼容库都必须得到同一目标。
func TestPER0009Switch(t *testing.T) {
	empty := isolatedDB(t)
	orgInstall(t, empty)
	want := repeatGuard9(t, empty)
	// 两张组织修订分别验证原指定人和未指定人。
	db := per0004OrgTaskDB(t)
	per0004WriteDesignated(t, db, 41)
	if got := repeatGuard9(t, db); got != want {
		t.Fatal("升级与空库的目录不同")
	}
	per0004RequireDesignated(t, db, 41)
	per0004RequireCheckRejected(t, db, per0004UnassignedWrite, 42)
	pooled := strings.Replace(per0004PooledOffWrite, "false", "true", 1)
	if pooled == per0004PooledOffWrite {
		t.Fatal("未切换池化参数")
	}
	per0004RequireCheckRejected(t, db, pooled, 42)
}

// repeatGuard9 同事务重装和重启时 Ent 都不得改回三列或破坏已签发约束。
func repeatGuard9(t *testing.T, db *sql.DB) string {
	t.Helper()
	checkOK(t, applyPERGuard(t.Context(), db))
	first := guardFingerprint9(t, db)
	oid := seatIndex6(t, db)
	checkOK(t, applyPERGuard(t.Context(), db))
	// 重启走正式生成目标与常规安装入口。
	sc := migrate.NewSchema(entsql.OpenDB(dialect.Postgres, db))
	checkOK(t, sc.Create(t.Context(), schema.WithSkipChanges(schema.DropColumn|schema.DropIndex|schema.DropCheck|schema.DropForeignKey)))
	checkOK(t, Apply(t.Context(), db))
	if guardFingerprint9(t, db) != first || seatIndex6(t, db) != oid {
		t.Fatal("重装目录或席位键身份漂移")
	}
	return first
}

// guardFingerprint9 结构摘要涵盖触发器监听列、执行时机、延迟属性、函数体以及谓词。
func guardFingerprint9(t *testing.T, db *sql.DB) string {
	t.Helper()
	requireSeatKey9(t, db, "tenant_id,revision_id,segment_no,slice_no")
	inv, err := InspectPER(t.Context(), db)
	checkOK(t, err)
	t.Logf("切换摘要 %s", inv.Fingerprint)
	if inv.Stage != "0011" {
		t.Fatal("目标目录未核准")
	}
	return inv.Fingerprint
}
