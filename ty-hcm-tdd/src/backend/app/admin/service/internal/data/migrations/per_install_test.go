// 空库和 B1 副本沿用相同的 Ent 建表和受控增量入口。
package migrations

import (
	"database/sql"
	"strings"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/schema"
	"go-wind-admin/app/admin/service/internal/data/ent/migrate"
)

// TestPERPersonStoreInstall 旧组织、版本、绑定和主键在两次安装后保持原值。
func TestPERPersonStoreInstall(t *testing.T) {
	t.Run("空库", func(t *testing.T) {
		db := isolatedDB(t)
		orgInstall(t, db)
		orgInstall(t, db)
		checkNoClaim(t, db)
	})
	t.Run("B1原组织与绑定", func(t *testing.T) {
		db := legacyPeopleDB(t)
		orgInstall(t, db)
		orgInstall(t, db)
		checkNoClaim(t, db)
		verifyPriorPeople(t, db)
	})
}

// legacyPeopleDB 在随机隔离模式建原有组织和绑定，不预置任何 PER 表。
func legacyPeopleDB(t *testing.T) *sql.DB {
	t.Helper()
	db := isolatedDB(t)
	prior := migrate.NewSchema(entsql.OpenDB(dialect.Postgres, db))
	var tables []*schema.Table
	// 按业务前缀排除本计划的新增表，不改写生成定义。
	for _, table := range migrate.Tables {
		if !strings.HasPrefix(table.Name, "hcm_per_") {
			tables = append(tables, table)
		}
	}
	checkOK(t, migrate.Create(t.Context(), prior, tables))
	installPriorPeople(t, db)
	return db
}

// installPriorPeople 原 0002 到 0006 顺序安装，再模拟原账号归属。
func installPriorPeople(t *testing.T, db *sql.DB) {
	t.Helper()
	mustExec(t, db, identityDDL)
	mustExec(t, db, flowDDL)
	mustExec(t, db, booksDDL)
	mustExec(t, db, orgDDL)
	mustExec(t, db, directDDL)
	seedBook(t, db)
	mustExec(t, db, `INSERT INTO sys_org_units(id,tenant_id,name,code) VALUES(19,1,'原店','ORIGINAL')`)
	mustExec(t, db, orgRevision+`(1,19,'STORE','原店','ORIGINAL','ON','2028-01-01',NULL,
        '2027-12-31 16:00Z','preserved',1,'approved')`)
	var present bool
	checkOK(t, db.QueryRowContext(t.Context(), "SELECT to_regclass('hcm_per_person') IS NOT NULL").Scan(&present))
	if present {
		t.Fatal("B1 副本错误包含员工表")
	}
}

// checkNoClaim 迁移不得从已有账号或目录推定正式人员。
func checkNoClaim(t *testing.T, db *sql.DB) {
	t.Helper()
	var total int
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT (SELECT count(*) FROM hcm_per_person)+
        (SELECT count(*) FROM hcm_per_identifier)+(SELECT count(*) FROM hcm_per_policy)+
        (SELECT count(*) FROM hcm_per_counter)+(SELECT count(*) FROM hcm_per_resolution)`).Scan(&total))
	if total != 0 {
		t.Fatal("安装擅自认领人员或创建规则")
	}
}

// verifyPriorPeople 原组织版本、人员绑定和账套只读回查，禁止主键重分配。
func verifyPriorPeople(t *testing.T, db *sql.DB) {
	t.Helper()
	var matches bool
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT
        (SELECT count(*) FROM sys_org_units)=1 AND
        EXISTS(SELECT FROM sys_org_units WHERE id=19 AND tenant_id=1 AND code='ORIGINAL' AND name='原店')
        AND EXISTS(SELECT FROM hcm_org_version WHERE org_id=19 AND approval_id='preserved' AND status='ON')
        AND (SELECT count(*) FROM hcm_person_binding)=2
        AND EXISTS(SELECT FROM hcm_person_binding WHERE id=1 AND user_id=1 AND person_key='A')
        AND EXISTS(SELECT FROM hcm_person_binding WHERE id=2 AND user_id=2 AND person_key='B')
        AND EXISTS(SELECT FROM hcm_book WHERE id=2 AND tenant_id=1 AND code='B')`).Scan(&matches))
	if !matches {
		t.Fatal("原组织、账号绑定或账套被修改")
	}
}
