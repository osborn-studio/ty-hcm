// 兼容扩展只允许缺省值等价，任何新填写的值或新记录都必须改变账面。
package migrations

import (
	"database/sql"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/schema"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent/migrate"
	"slices"
	"testing"
)

// TestPER0004LedgerDefaults 持久数据的旧语义应在新列为空时保持，不能忽略非空来源。
func TestPER0004LedgerDefaults(t *testing.T) {
	db := priorPER0004(t)
	seedBook(t, db)
	verifyFlow(t, db)
	insertPER0004LegacyCredential(t, db)
	mustExec(t, db, "INSERT INTO sys_users(id,tenant_id,username) VALUES(1,1,'epoch-1'),(2,2,'epoch-2')")
	before := ledger0004Read(t, db)
	// 相同旧行沿正式兼容建表路径扩展。
	sc := migrate.NewSchema(entsql.OpenDB(dialect.Postgres, db))
	checkOK(t, CreatePERCompatible(t.Context(), sc, schema.WithSkipChanges(schema.DropColumn|schema.DropIndex|schema.DropCheck|schema.DropForeignKey)))
	checkOK(t, Apply(t.Context(), db))
	after := ledger0004Read(t, db)
	if !slices.Equal(before, after) {
		t.Error("默认空值改变历史账面")
	}
	mustExec(t, db, `UPDATE hcm_account_epoch SET stop_sources='[{"kind":"EXIT"}]' WHERE user_id=1`)
	ledger0004Changed(t, db, after)
}

// ledger0004Read 测试仅比对企业事实。结构指纹另由升级用例单独复核。
func ledger0004Read(t *testing.T, db *sql.DB) []PERTenantInventory {
	t.Helper()
	tx, err := db.BeginTx(t.Context(), &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	checkOK(t, err)
	defer cleanup.Finish(tx.Rollback)
	inv, err := inspectPER(t.Context(), tx)
	checkOK(t, err)
	rows, err := readPERTenants(t.Context(), tx, inv.Fingerprint)
	checkOK(t, err)
	for i := range rows {
		rows[i].Fingerprint = ""
	}
	return rows
}

// ledger0004Changed 非默认值只影响发生变化的企业。
func ledger0004Changed(t *testing.T, db *sql.DB, before []PERTenantInventory) {
	t.Helper()
	after := ledger0004Read(t, db)
	drift := PERDrift(PERInventory{Tenants: before}, PERInventory{Tenants: after})
	if !slices.Equal(drift, []int64{1}) {
		t.Error("未按企业识别新增事实")
	}
}
