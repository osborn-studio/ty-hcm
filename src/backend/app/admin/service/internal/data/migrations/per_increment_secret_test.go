// 增量密封资料索引须在生成模型和实际目录中同名同义，旧版兼容目录须保持原样。
package migrations

import (
	"database/sql"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent/migrate"
)

// secretIndexID 核对非唯一普通索引、三列顺序、完整性和索引状态。
func secretIndexID(t *testing.T, db *sql.DB) int64 {
	t.Helper()
	const index = `SELECT i.indexrelid::bigint FROM pg_index i
 JOIN pg_class c ON c.oid=i.indexrelid JOIN pg_am a ON a.oid=c.relam
 WHERE i.indrelid='hcm_per_secret'::regclass AND c.relname='ix_per_secret_key_version'
 AND a.amname='btree' AND NOT i.indisunique AND i.indisready AND i.indisvalid AND i.indislive
 AND i.indpred IS NULL AND i.indnatts=3 AND i.indnkeyatts=3 AND i.indexprs IS NULL
 AND pg_get_indexdef(i.indexrelid,1,true)='tenant_id'
 AND pg_get_indexdef(i.indexrelid,2,true)='item'
 AND pg_get_indexdef(i.indexrelid,3,true)='key_version'`
	// 记录真实对象号，借此检验重启没有偷偷删除重建。
	var oid int64
	if err := db.QueryRowContext(t.Context(), index).Scan(&oid); err != nil {
		t.Fatalf("密封资料查版索引缺失或不符 %v", err)
	}
	return oid
}

// TestPERIncrementSecretEnt 目标模型具备新索引，兼容模型不提前改变历史摘要。
func TestPERIncrementSecretEnt(t *testing.T) {
	db := isolatedDB(t)
	target := migrate.NewSchema(entsql.OpenDB(dialect.Postgres, db))
	checkOK(t, target.Create(t.Context()))
	original := secretIndexID(t, db)
	old := orgDB(t)
	requirePER0003SameFingerprint(t, per0007TrustedFingerprint, requirePER0003Inventory(t, old, "0010").Fingerprint)
	checkOK(t, target.Create(t.Context()))
	if secretIndexID(t, db) != original {
		t.Fatal("兼容建表污染目标 Ent 或索引被重建")
	}
}

// priorProtection 从兼容库走第一批的完整安装脚本，以已登记的 948ec78 摘要校验夹具。
func priorProtection(t *testing.T) *sql.DB {
	t.Helper()
	db := perRevisionDB(t)
	seedPERPeople(t, db)
	checkOK(t, execPER0004(t, db, per0006SecretWrite, 71, "retained", "sealed", per0007Digest))
	mustExec(t, db, perInstallSQL(baseGuardSQL(true)+"\n"+seatReviewDDL))
	requirePER0003SameFingerprint(t, per0011TrustedFingerprint, guardFingerprint9(t, db))
	return db
}

// TestPERIncrementSecretUpgrade 老库和新装须收敛，升级保留旧资料、账面和有效席位排他。
func TestPERIncrementSecretUpgrade(t *testing.T) {
	db := priorProtection(t)
	before := seatExclusions(t, db)
	checkOK(t, PreparePER(t.Context(), db, signGuard9(t, db), func() error { return errPERGate }))
	original := secretIndexID(t, db)
	checkOK(t, Apply(t.Context(), db))
	if secretIndexID(t, db) != original || before != seatExclusions(t, db) {
		t.Fatal("升级或重装重建已登记索引")
	}
	// 旧密封件的对象定位、版号、摘要和归属均应保留。
	const retained = `SELECT count(*)=1 FROM hcm_per_secret WHERE tenant_id=1 AND id=71
 AND person_id=11 AND key_version=1 AND item='SALARY' AND object_key='sealed' AND digest=$1`
	requireRollbackRows9(t, db, retained, per0007Digest)
	fresh := orgDB(t)
	checkOK(t, applyPERGuard(t.Context(), fresh))
	requirePER0003SameFingerprint(t, guardFingerprint9(t, fresh), guardFingerprint9(t, db))
}

// TestPERIncrementSecretDrift 恢复同名但列序错误的索引不得骗过重启。
func TestPERIncrementSecretDrift(t *testing.T) {
	db := orgDB(t)
	checkOK(t, applyPERGuard(t.Context(), db))
	secretIndexID(t, db)
	rejectIncrementDrift(t, db, `DROP INDEX ix_per_secret_key_version;
 CREATE INDEX ix_per_secret_key_version ON hcm_per_secret(tenant_id,key_version,item)`)
}

// TestPERIncrementTarget 许可只接受登记的新目标，读取旧目录不能把它变成新期望值。
func TestPERIncrementTarget(t *testing.T) {
	want := PERGuardFingerprint()
	db := priorProtection(t)
	p := signGuard9(t, db)
	if want == per0011TrustedFingerprint || p.Installed != want || !p.valid() {
		t.Fatal("未签发增量目标")
	}
	// 合法的旧目录只能作起点，不能再签回旧的保护定义。
	p.Installed = per0011TrustedFingerprint
	if p.valid() || PERGuardFingerprint() != want {
		t.Fatal("回退到旧目标或期望值漂移")
	}
}
