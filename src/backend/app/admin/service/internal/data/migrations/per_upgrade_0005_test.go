// 将签发和批次终态放在真实旧目录上，再执行兼容升级和重装。
package migrations

import (
	"database/sql"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/schema"
	"go-wind-admin/app/admin/service/internal/data/ent/migrate"
	"slices"
	"strings"
	"testing"
)

// withoutMaterials 仅从测试副本中排除本卡的新表。
func withoutMaterials(tables []*schema.Table) []*schema.Table {
	cols := materialColumns5()
	return slices.DeleteFunc(withoutPeriods6(tables), func(tb *schema.Table) bool {
		_, found := cols[strings.TrimPrefix(tb.Name, "hcm_per_")]
		return found && strings.HasPrefix(tb.Name, "hcm_per_")
	})
}

// priorMaterialDB 从 0004 精确目录开始，不允许先装新表再删表模拟升级。
func priorMaterialDB(t *testing.T) *sql.DB {
	db := isolatedDB(t)
	sc := migrate.NewSchema(entsql.OpenDB(dialect.Postgres, db))
	tables, err := schema.CopyTables(migrate.Tables)
	checkOK(t, err)
	checkOK(t, migrate.Create(t.Context(), sc, withoutMaterials(tables)))
	checkOK(t, Apply(t.Context(), db))
	// 与旧批次同一套组织、人员和命令。
	seedBaseOrg(t, db)
	seedPERRevisions(t, db)
	seedPERPeople(t, db)
	seedPERTimeline(t, db)
	seedPERAudit(t, db)
	seedPERBatches(t, db)
	return db
}

// seedHistoricFiles5 原单行与工资签发资料分属两个批次。
func seedHistoricFiles5(t *testing.T, db *sql.DB) {
	seedAcceptedGroup(t, db)
	mustExec(t, db, perInsertBasis+perOriginalBasis)
	const item = `INSERT INTO hcm_per_item(id,tenant_id,book_id,group_id,source_system,source_kind,source_key,source_version,sheet_key,row_no,digest,data_ref,issues)
 VALUES(91,1,1,75,'IMPORT','ENTRY','row-1','v1','sheet-1',2,$1,$2,'[]')`
	checkOK(t, execPER0004(t, db, item, strings.Repeat("a", 64), "sealed-row"))
	// 签发时冻结引用，不重算后续人员资料。
	const file = `INSERT INTO hcm_per_artifact(id,tenant_id,book_id,batch_id,kind,file_id,file_version,digest,manifest,state,archive_ref)
 VALUES(77,1,1,72,'ROSTER',27,'v1',$1,'{"version":1,"count":1}','ISSUED',$2)`
	checkOK(t, execPER0004(t, db, file, strings.Repeat("b", 64), "proof"))
	checkOK(t, execPER0004(t, db, sliceRow+`(78,1,1,72,1,41,1,'2028-02-01','2028-02-16',1,'[51]','revision-1',$1,$2)`, strings.Repeat("c", 64), "sealed-snapshot"))
	checkOK(t, execPER0004(t, db, `UPDATE hcm_per_batch SET state='PROCESSING',lease_until=now()+interval '1 hour',version=2 WHERE id=$1`, 71))
	checkOK(t, execPER0004(t, db, `UPDATE hcm_per_batch SET state='COMPLETED',finished_at=now(),lease_until=NULL,version=3 WHERE id=$1`, 71))
}

// verifyHistoricFiles5 逐一核对摘要、签发引用及不可回退的受理终态。
func verifyHistoricFiles5(t *testing.T, db *sql.DB) {
	const q = `SELECT i.digest=$1 AND a.digest=$2 AND s.row_digest=$3 AND a.state='ISSUED'
 AND i.data_ref='sealed-row' AND a.archive_ref='proof' AND s.snapshot_ref='sealed-snapshot'
 AND b.state='COMPLETED' AND b.version=3 AND b.finished_at IS NOT NULL AND g.state='ACCEPTED'
 FROM hcm_per_batch b JOIN hcm_per_group g ON g.batch_id=b.id JOIN hcm_per_item i ON i.group_id=g.id
 JOIN hcm_per_artifact a ON a.tenant_id=i.tenant_id AND a.book_id=i.book_id
 JOIN hcm_per_slice s ON s.batch_id=a.batch_id WHERE b.id=71 AND i.id=91 AND a.id=77 AND s.id=78`
	var ok bool
	checkOK(t, db.QueryRowContext(t.Context(), q, strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)).Scan(&ok))
	// 不回显文件和摘要。
	if !ok {
		t.Fatal("历史三摘要、引用或终态改变")
	}
}

// TestPER0005LegacyFiles 核准旧指纹后只添新表，升级、再装和全新目录应一致。
func TestPER0005LegacyFiles(t *testing.T) {
	db := priorMaterialDB(t)
	seedHistoricFiles5(t, db)
	verifyHistoricFiles5(t, db)
	before, err := CapturePER(t.Context(), db)
	checkOK(t, err)
	// 锁定真实旧目录及非空企业账面。
	if before.Stage != "0010" || before.Fingerprint != per0004TrustedFingerprint || len(before.Tenants) == 0 {
		t.Fatal("未复现开户扩展版")
	}
	upgradePERStore(t, db)
	verifyHistoricFiles5(t, db)
	upgradePERStore(t, db)
	verifyHistoricFiles5(t, db)
	comparePER0004Upgrade(t, db, before)
	requirePER0004SQLState(t, execPER0004(t, db, `UPDATE hcm_per_batch SET state='RECEIVED',finished_at=NULL,version=4 WHERE id=$1`, 71), "23514")
}
