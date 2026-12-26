// 在专用 PostgreSQL 随机模式中核实 Holo 原组织版本约束。
package migrations

import (
	"database/sql"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent/migrate"
)

// orgRevision 使用旧组织稳定编号和合成审批输入，预留节点与旧节点使用相同写法。
const orgRevision = `INSERT INTO hcm_org_version
 (tenant_id,org_id,kind,name,code,status,valid_from,valid_until,effective_at,approval_id,actor_id,evidence)
 VALUES `

// orgDB 创建原 Holo 树及关联表，基线和未来版本共用原组织标识。
func orgDB(t *testing.T) *sql.DB {
	t.Helper()
	db := isolatedDB(t)
	orgInstall(t, db)
	seedBaseOrg(t, db)
	return db
}

// seedBaseOrg 为不同目录版本装入相同合成事实，不改变原夹具顺序。
func seedBaseOrg(t *testing.T, db *sql.DB) {
	t.Helper()
	mustExec(t, db, `INSERT INTO sys_org_units(id,tenant_id,name,code) VALUES
 (11,1,'甲店','A'),(12,1,'乙店','B'),(21,2,'甲店','A')`)
	mustExec(t, db, orgRevision+`(1,11,'STORE','甲店','A','ON','2028-01-01','2028-02-01','2027-12-31 16:00Z','initial-11',1,'approved')`)
}

// orgInstall 测试使用与启动一致的表及约束安装顺序。
func orgInstall(t *testing.T, db *sql.DB) {
	t.Helper()
	checkOK(t, CreatePERCompatible(t.Context(), migrate.NewSchema(entsql.OpenDB(dialect.Postgres, db))))
	checkOK(t, Apply(t.Context(), db))
}

// TestOrgVersionPeriod 生效期半开，允许精确交接，拒绝预约冲突及旧版延长后覆盖未来。
func TestOrgVersionPeriod(t *testing.T) {
	db := orgDB(t)
	mustExec(t, db, orgRevision+`(1,11,'STORE','新甲店','A','OFF','2028-02-01',NULL,'2028-01-31 16:00Z','second',1,'approved')`)
	// 另一企业可独立使用同一个核准号。
	mustExec(t, db, orgRevision+`(2,21,'STORE','甲店','A','ON','2028-02-01',NULL,'2028-01-31 16:00Z','second',2,'approved')`)
	orgInstall(t, db)
	expectState(t, db, orgRevision+`(1,11,'STORE','重复','A','ON','2028-03-01',NULL,'2028-02-29 16:00Z','third',1,'approved')`, "23P01")
	expectState(t, db, `UPDATE hcm_org_version SET valid_until='2028-02-02' WHERE org_id=11 AND approval_id='initial-11'`, "23P01")
	// 重跑迁移不得清空原记录或放松核准号唯一性。
	expectState(t, db, orgRevision+`(1,12,'STORE','乙店','B','ON','2028-01-01',NULL,'2027-12-31 16:00Z','initial-11',1,'approved')`, "23505")
	checkOrgVersions(t, db)
}

// checkOrgVersions 原始时刻、业务日与待生效状态分别保留。
func checkOrgVersions(t *testing.T, db *sql.DB) {
	t.Helper()
	var n int
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT count(*) FROM hcm_org_version
 WHERE tenant_id=1 AND org_id=11 AND brand='' AND applied_at IS NULL
 AND effective_at AT TIME ZONE 'Asia/Shanghai'=valid_from::timestamp`).Scan(&n))
	if n != 2 {
		t.Fatalf("重复安装后版本数或业务日期不符 %d", n)
	}
}

// TestOrgVersionValues 直接写数据库也必须受保护，禁止空依据、逆向日期、非法状态和越界标识。
func TestOrgVersionValues(t *testing.T) {
	db := orgDB(t)
	expectState(t, db, `UPDATE hcm_org_version SET valid_until=valid_from`, "23514")
	expectState(t, db, `UPDATE hcm_org_version SET status='PENDING'`, "23514")
	expectState(t, db, `UPDATE hcm_org_version SET parent_id=org_id`, "23514")
	expectState(t, db, `UPDATE hcm_org_version SET merge_id=org_id`, "23514")
	// 平台编号必须为正 uint32，首管和核准材料不得省略。
	expectState(t, db, `UPDATE hcm_org_version SET leader_id=4294967296`, "23514")
	expectState(t, db, `UPDATE hcm_org_version SET actor_id=0`, "23514")
	expectState(t, db, `UPDATE hcm_org_version SET approval_id='  '`, "23514")
	expectState(t, db, `UPDATE hcm_org_version SET evidence='  '`, "23514")
}
