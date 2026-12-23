// B1 随机副本通过可逆冲突验收人事迁移的原子失败、恢复与重复应用。
package migrations

import (
	"database/sql"
	"errors"
	"strings"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/lib/pq"
	"go-wind-admin/app/admin/service/internal/data/ent/migrate"
)

// TestPERAcceptanceUpgrade 验证真实 Ent 升级遇冲突整笔回滚，移除冲突后可重复恢复。
func TestPERAcceptanceUpgrade(t *testing.T) {
	db := legacyPeopleDB(t)
	checkOK(t, migrate.NewSchema(entsql.OpenDB(dialect.Postgres, db)).Create(t.Context()))
	verifyPriorPeople(t, db)
	// 同名普通索引只制造可逆冲突，不修改任何业务行或既有表结构。
	mustExec(t, db, `CREATE INDEX ex_per_identifier_staff ON hcm_per_identifier(tenant_id)`)
	err := Apply(t.Context(), db)
	requirePERAcceptanceConflict(t, err)
	verifyPERAcceptanceRollback(t, db)
	verifyPriorPeople(t, db)
	// 仅移除本次合成冲突，再连续执行两次真实增量迁移。
	mustExec(t, db, `DROP INDEX ex_per_identifier_staff`)
	checkOK(t, Apply(t.Context(), db))
	checkOK(t, Apply(t.Context(), db))
	// 恢复不得自动认领人员，原组织绑定和稳定主键必须保留。
	checkNoClaim(t, db)
	verifyPriorPeople(t, db)
	checkBatchSchema(t, db)
	verifyPERAcceptanceRelations(t, db)
}

// requirePERAcceptanceConflict 精确核对迁移阶段、SQLSTATE 和冲突对象。
func requirePERAcceptanceConflict(t *testing.T, err error) {
	t.Helper()
	var pgErr *pq.Error
	if !errors.As(err, &pgErr) {
		t.Fatalf("迁移冲突未返回 PostgreSQL 错误: %v", err)
	}
	want := `relation "ex_per_identifier_staff" already exists`
	if pgErr.Code != "42P07" || pgErr.Message != want {
		t.Fatalf("迁移冲突错误不精确: %v", err)
	}
	// 错误链还必须明确定位到人员与号码安装阶段。
	if !strings.HasPrefix(err.Error(), "人员与号码约束: ") {
		t.Fatalf("迁移阶段不正确: %v", err)
	}
}

// verifyPERAcceptanceRollback 核对各阶段新增对象均未残留且合成冲突仍在。
func verifyPERAcceptanceRollback(t *testing.T, db *sql.DB) {
	t.Helper()
	var intact bool
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT
	 NOT EXISTS(SELECT FROM pg_constraint WHERE connamespace=current_schema()::regnamespace
	  AND conname IN ('ex_per_policy_period','ck_per_person','fk_per_segment_employment','ck_per_batch'))
	 AND NOT EXISTS(SELECT FROM pg_indexes WHERE schemaname=current_schema() AND indexname='ux_hcm_per_request')
	 AND EXISTS(SELECT FROM pg_indexes WHERE schemaname=current_schema() AND indexname='ex_per_identifier_staff')`).Scan(&intact))
	if !intact {
		t.Fatal("迁移失败后残留部分约束、索引或丢失测试冲突")
	}
}

// verifyPERAcceptanceRelations 用系统目录核对关键约束和实际引用关系。
func verifyPERAcceptanceRelations(t *testing.T, db *sql.DB) {
	t.Helper()
	var valid bool
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT
	 EXISTS(SELECT FROM pg_constraint WHERE conrelid='hcm_per_person'::regclass AND conname='ck_per_person' AND convalidated)
	 AND EXISTS(SELECT FROM pg_constraint WHERE conrelid='hcm_per_identifier'::regclass AND conname='ex_per_identifier_staff' AND contype='x' AND convalidated)
	 AND EXISTS(SELECT FROM pg_constraint WHERE conrelid='hcm_per_employment'::regclass AND conname='fk_per_employment_person' AND confrelid='hcm_per_person'::regclass AND convalidated)
	 AND EXISTS(SELECT FROM pg_constraint WHERE conrelid='hcm_per_segment'::regclass AND conname='fk_per_segment_org' AND confrelid='sys_org_units'::regclass AND convalidated)
	 AND EXISTS(SELECT FROM pg_constraint WHERE conrelid='hcm_per_item'::regclass AND conname='fk_per_item_group' AND confrelid='hcm_per_group'::regclass AND convalidated)
	 AND EXISTS(SELECT FROM pg_indexes WHERE schemaname=current_schema() AND indexname='ux_hcm_per_request')`).Scan(&valid))
	if !valid {
		t.Fatal("恢复后关键约束、实际关系或人事请求索引缺失")
	}
}
