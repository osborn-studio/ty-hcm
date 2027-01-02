// 从期间扩展的真实目录升级，核对已确认月件、旧双键和企业账面。
package migrations

import (
	"database/sql"
	"slices"
	"strings"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/schema"
	"go-wind-admin/app/admin/service/internal/data/ent/migrate"
)

// withoutActions7 仅在传入的表副本中还原交接表并排除本卡八表。
func withoutActions7(tables []*schema.Table) []*schema.Table {
	// 所有早期目录均以原来的三列唯一键和未增加密钥查版索引的模型为起点。
	restoreCompatibleIndexes(tables)
	trimActionColumns7(tables)
	added := actionColumns7()
	// 个人令牌表也晚于所有这些版本。
	return slices.DeleteFunc(withoutAgentToken(tables), func(table *schema.Table) bool {
		name, per := strings.CutPrefix(table.Name, "hcm_per_")
		_, found := added[name]
		return per && found
	})
}

// trimActionColumns7 仅还原受本组增列影响的两张旧表。
func trimActionColumns7(tables []*schema.Table) {
	for _, table := range tables {
		// 旧雇佣没有原始报到键。
		if table.Name == "hcm_per_employment" {
			table.Indexes = slices.DeleteFunc(table.Indexes, func(idx *schema.Index) bool { return idx.Name == "ux_per_employment_episode" })
			table.Columns = slices.DeleteFunc(table.Columns, func(col *schema.Column) bool { return col.Name == "episode_key" })
		}
		// 交接表在前版已存在，只剥离本次扩展。
		if table.Name == "hcm_per_handoff" {
			trimActionHandoff7(table)
		}
	}
}

// trimActionHandoff7 按确切名称排除新索引和新列，保留原有指令键与事项键。
func trimActionHandoff7(table *schema.Table) {
	indexes := []string{"ux_per_handoff_followup", "ux_per_handoff_prior", "ix_per_handoff_period", "ix_per_handoff_paid_basis_id"}
	columns := []string{"format_code", "followup_id", "paid_basis_id"}
	// 先移除增量索引，再移除其引用的增量列。
	table.Indexes = slices.DeleteFunc(table.Indexes, func(idx *schema.Index) bool {
		return slices.Contains(indexes, idx.Name)
	})
	table.Columns = slices.DeleteFunc(table.Columns, func(col *schema.Column) bool {
		return slices.Contains(columns, col.Name)
	})
}

// priorActions7 从独立副本创建旧库，写入历史前先核准完整前版目录。
func priorActions7(t *testing.T) *sql.DB {
	t.Helper()
	db := isolatedDB(t)
	sc := migrate.NewSchema(entsql.OpenDB(dialect.Postgres, db))
	tables, err := schema.CopyTables(migrate.Tables)
	checkOK(t, err)
	// 沿用原生成入口和手写约束的安装顺序。
	checkOK(t, migrate.Create(t.Context(), sc, withoutActions7(tables)))
	checkOK(t, Apply(t.Context(), db))
	inv, err := InspectPER(t.Context(), db)
	checkOK(t, err)
	// 拒绝使用目标目录或其他历史版本模拟前版。
	if inv.Stage != "0010" || inv.Fingerprint != per0006TrustedFingerprint {
		t.Fatal("未复现期间扩展后的冻结目录", inv.Stage, inv.Fingerprint)
	}
	return db
}

// seedActionHistory7 沿用旧版组织、修订、人员、任职和期间夹具，按原流程确认工资月件。
func seedActionHistory7(t *testing.T, db *sql.DB) {
	t.Helper()
	seedBaseOrg(t, db)
	seedPERRevisions(t, db)
	seedPERPeople(t, db)
	seedPERTimeline(t, db)
	seedPeriod6(t, db)
	// 原交接必须依次经过待办、核验和确认，保留原指令号及确认回执。
	mustExec(t, db, perHandoffRow+perPayrollHandoff)
	mustExec(t, db, "UPDATE hcm_per_handoff SET state='CHECKING',version=2,attempt=1,next_check_at=now() WHERE id=1")
	const confirm = `UPDATE hcm_per_handoff SET state='CONFIRMED',receipt_ref='ACK',next_check_at=NULL,version=3
 WHERE id=1 AND state='CHECKING' RETURNING state='CONFIRMED' AND receipt_ref='ACK'`
	var confirmed bool
	checkOK(t, db.QueryRowContext(t.Context(), confirm).Scan(&confirmed))
	// 确保升级前已有原始回执，避免空历史误过。
	if !confirmed {
		t.Fatal("旧月件未确认")
	}
}

// handoffOIDs7 一次取回原指令键和事项键的对象编号，同名重建也会改变编号。
func handoffOIDs7(t *testing.T, db *sql.DB) [2]int64 {
	t.Helper()
	const query = `SELECT 'ux_per_handoff_number'::regclass::oid, 'ux_per_handoff_item'::regclass::oid`
	var ids [2]int64
	checkOK(t, db.QueryRowContext(t.Context(), query).Scan(&ids[0], &ids[1]))
	return ids
}

// checkActionHistory7 旧月件保持已确认，不补造逐日跟进或已付依据。
func checkActionHistory7(t *testing.T, db *sql.DB, original [2]int64) {
	t.Helper()
	// 双键须原位保留，不能只校验当前定义。
	if got := handoffOIDs7(t, db); got != original {
		t.Fatal("交接双键被重建", original, got)
	}
	const query = `SELECT EXISTS (SELECT 1 FROM hcm_per_handoff
 WHERE tenant_id=1 AND book_id=1 AND id=1 AND revision_id=1 AND employment_id=31
 AND kind='PAY' AND source_item='ITEM' AND period_key='202802' AND instruction_key='H1'
 AND state='CONFIRMED' AND receipt_ref='ACK' AND version=3 AND attempt=1 AND next_check_at IS NULL
 AND format_code='LEGACY' AND followup_id IS NULL AND paid_basis_id IS NULL AND prior_id IS NULL)`
	var ok bool
	checkOK(t, db.QueryRowContext(t.Context(), query).Scan(&ok))
	// 缺失、回执被覆盖或兼容默认值变化均须拒绝。
	if !ok {
		t.Fatal("原月件、确认回执或兼容默认值发生变化")
	}
}

// upgradeAndCheckActions7 每次安装均打印实际指纹，独立对比新装目录与原始账面。
func upgradeAndCheckActions7(t *testing.T, db *sql.DB, before PERInventory, original [2]int64) {
	t.Helper()
	upgradePERStore(t, db)
	inv, err := InspectPER(t.Context(), db)
	checkOK(t, err)
	t.Log("升级目录指纹", inv.Fingerprint)
	// 指纹不包含对象编号和业务值，另行核实旧双键与已确认月件。
	checkActionHistory7(t, db, original)
	comparePER0004Upgrade(t, db, before)
}

// TestPER0007Upgrade 从同一份非空历史验证首次升级和再次安装。
func TestPER0007Upgrade(t *testing.T) {
	db := priorActions7(t)
	seedActionHistory7(t, db)
	before, err := CapturePER(t.Context(), db)
	checkOK(t, err)
	// 历史必须来自已核准的前版，且包含真实的合成人员记录。
	if before.Fingerprint != per0006TrustedFingerprint || !slices.ContainsFunc(before.Tenants, func(row PERTenantInventory) bool {
		return row.Tenant == 1 && row.People > 0
	}) {
		t.Fatal("缺少期间扩展前版的非空企业账面", before.Fingerprint)
	}
	original := handoffOIDs7(t, db)
	// 两次均与升级前的对象和账面比较，不能重置基准。
	upgradeAndCheckActions7(t, db, before, original)
	upgradeAndCheckActions7(t, db, before, original)
}
