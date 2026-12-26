// 在隔离模式直接从旧表定义建库，证明新增列不改变旧账号与任务的账面。
package migrations

import (
	"database/sql"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/schema"
	"go-wind-admin/app/admin/service/internal/data/ent/migrate"
	"slices"
	"testing"
)

// TestPER0004Upgrade 先验证原版摘要，禁止用本次重建的目标冒充旧库。
func TestPER0004Upgrade(t *testing.T) {
	db := priorPER0004(t)
	seedBook(t, db)
	verifyFlow(t, db)
	insertPER0004LegacyCredential(t, db)
	before, err := CapturePER(t.Context(), db)
	checkOK(t, err)
	if before.Stage != "0010" || before.Fingerprint != per0010TrustedFingerprint || len(before.Tenants) == 0 {
		t.Fatal("未复现冻结的旧版 0010")
	}
	// 部署只允许添表添列，手写约束和外键必须保留。
	upgradePERStore(t, db)
	comparePER0004Upgrade(t, db, before)
	requirePER0004LegacyCredential(t, readPER0004LegacyCredential(t, db))
}

// priorPER0004 只在测试副本中过滤本组扩展，不触碰生成定义。
func priorPER0004(t *testing.T) *sql.DB {
	db := isolatedDB(t)
	sc := migrate.NewSchema(entsql.OpenDB(dialect.Postgres, db))
	tables, err := schema.CopyTables(migrate.Tables)
	checkOK(t, err)
	extra := []string{"hcm_per_registration", "hcm_per_entry_access", "hcm_per_activation", "hcm_per_docket",
		"hcm_per_involvement", "hcm_per_exclusion", "hcm_per_review", "hcm_per_task_pool", "hcm_per_evidence"}
	tables = slices.DeleteFunc(withoutMaterials(tables), func(table *schema.Table) bool { return slices.Contains(extra, table.Name) })
	// 旧表只删除本卡新增列，原有列序和约束不重新定义。
	for _, table := range tables {
		trimPER0004Columns(table)
	}
	checkOK(t, migrate.Create(t.Context(), sc, tables))
	checkOK(t, Apply(t.Context(), db))
	return db
}

// trimPER0004Columns 原任务没有池标记，旧凭据和代次没有发行或停止来源。
func trimPER0004Columns(t *schema.Table) {
	added := map[string][]string{"hcm_task": {"pool_mode"}, "sys_user_credentials": {"issue_no", "issue_epoch"}, "hcm_account_epoch": {"stop_sources"}}
	t.Columns = slices.DeleteFunc(t.Columns, func(c *schema.Column) bool { return slices.Contains(added[t.Name], c.Name) })
}

// comparePER0004Upgrade 同版同构，忽略已逐阶段核实的结构升级，事实和水位不得漂移。
func comparePER0004Upgrade(t *testing.T, db *sql.DB, before PERInventory) {
	fresh := orgDB(t)
	expected, err := CapturePER(t.Context(), fresh)
	checkOK(t, err)
	after, err := CapturePER(t.Context(), db)
	checkOK(t, err)
	if after.Fingerprint != expected.Fingerprint || after.Fingerprint == before.Fingerprint {
		t.Fatal("升级与新装目录不一致")
	}
	// 不接受未被核准的临时目录。
	if after.Stage != "0010" {
		t.Fatal("兼容扩展未核定")
	}
	for i := range after.Tenants {
		after.Tenants[i].Fingerprint = before.Fingerprint
	}
	if len(PERDrift(before, after)) != 0 {
		t.Fatal("兼容默认值改变旧企业账面")
	}
}

// checkPERTableNames 原二十张、开户九张、资料十四张、期间九张和报到八张逐名核实，同数异名同样拒绝。
func checkPERTableNames(t *testing.T, db *sql.DB) {
	t.Helper()
	const check = `SELECT count(*) FILTER (WHERE name IN
 ('access_link','artifact','basis','batch','change','claim','counter','effect','employment','group',
 'handoff','identifier','item','person','policy','resolution','seat','segment','slice','term')),
 count(*) FILTER (WHERE name IN ('registration','entry_access','activation','docket','involvement','exclusion','review','task_pool','evidence')),
 count(*) FILTER (WHERE name IN ('profile','secret','asset','recognition','view_log','stewardship','field_policy',
 'retention','upload','part','import_line','hold','note','archive_map')),
 count(*) FILTER (WHERE name IN ('series','staff_owner','number_hold','capacity','pay','period_lock','staff_use','post_version','slice_proof')),
 count(*) FILTER (WHERE name IN ('arrival','arrival_check','decision','exit_current','instruction','grant_basis','followup','delivery'))
 FROM (SELECT substr(tablename,9) AS name FROM pg_tables
 WHERE schemaname=current_schema() AND starts_with(tablename,'hcm_per_')) names`
	// 旧表和每版扩展分别回读。
	var old, added, material, periods, actions int
	checkOK(t, db.QueryRowContext(t.Context(), check).Scan(&old, &added, &material, &periods, &actions))
	// 每个模式内表名唯一，缺一不可。
	if old != 20 || added != 9 || material != 14 || periods != 9 || actions != 8 {
		t.Fatal("既有或扩展人事表名不符", old, added, material, periods, actions)
	}
}

// upgradePERStore 保留历史表中的列、索引与手写约束。
func upgradePERStore(t *testing.T, db *sql.DB) {
	sc := migrate.NewSchema(entsql.OpenDB(dialect.Postgres, db))
	checkOK(t, CreatePERCompatible(t.Context(), sc, schema.WithSkipChanges(schema.DropColumn|schema.DropIndex|schema.DropCheck|schema.DropForeignKey)))
	checkOK(t, Apply(t.Context(), db))
}
