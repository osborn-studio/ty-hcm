// 从五个历史兼容目录和第一批保护目录逐一演练升级，不能用新装结果当作起点。
package migrations

import (
	"database/sql"
	"errors"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/schema"
	"go-wind-admin/app/admin/service/internal/data/ent/migrate"
)

// cleanHistory 创建同一代目录及原人员数据，尚无待清理的任职和预留。
func cleanHistory(trim func([]*schema.Table) []*schema.Table) func(*testing.T) *sql.DB {
	return func(t *testing.T) *sql.DB {
		db := isolatedDB(t)
		sc := migrate.NewSchema(entsql.OpenDB(dialect.Postgres, db))
		tables, err := schema.CopyTables(migrate.Tables)
		checkOK(t, err)
		checkOK(t, migrate.Create(t.Context(), sc, trim(tables)))
		checkOK(t, Apply(t.Context(), db))
		// 保留非空企业、修订和人员以检验许可账面。
		seedBaseOrg(t, db)
		seedPERRevisions(t, db)
		seedPERPeople(t, db)
		return db
	}
}

// historySource 保存每个历史目录的合成建库入口和不可变登记值。
type historySource struct {
	open        func(*testing.T) *sql.DB // 仅创建该版已有的结构。
	fingerprint string                   // 旧版独立核准的目录指纹。
}

// TestPERIncrementHistory 两套检出方式必须收敛到唯一登记的增量目标。
func TestPERIncrementHistory(t *testing.T) {
	sources := map[string]historySource{
		"0010":    {priorPER0004, per0010TrustedFingerprint},
		"0004":    {cleanHistory(withoutMaterials), per0004TrustedFingerprint},
		"0005":    {cleanHistory(withoutPeriods6), per0005TrustedFingerprint},
		"0006":    {priorActions7, per0006TrustedFingerprint},
		"0007":    {orgDB, per0007TrustedFingerprint},
		"948ec78": {priorProtection, per0011TrustedFingerprint},
	}
	// 检出环境仅在当前串行子测试内生效。
	for checkout, end := range map[string]string{"LF": "\n", "CRLF": "\r\n"} {
		t.Run(checkout, func(t *testing.T) {
			checkoutSQL9(t, end)
			for label, source := range sources {
				t.Run(label, source.upgrade)
			}
		})
	}
}

// TestPERIncrementUnresolved 验证旧卡的未清账夹具只可扩展，不能绕过切换试算直接进入保护阶段。
func TestPERIncrementUnresolved(t *testing.T) {
	for label, open := range map[string]func(*testing.T) *sql.DB{"0004": priorMaterialDB, "0005": priorPeriod6} {
		t.Run(label, func(t *testing.T) {
			db := open(t)
			upgradePERStore(t, db)
			p := signGuard9(t, db)
			tx := seatTx9(t, db)
			if p.clearGuard(t.Context(), tx) {
				t.Fatal("旧账尚未核实却可直接切换")
			}
			checkOK(t, tx.Rollback())
			// 失败后保留兼容结构，不能提前安装查版索引。
			if !errors.Is(PreparePER(t.Context(), db, p, func() error { return errPERGate }), errPERGate) {
				t.Fatal("旧账缺口未隔离")
			}
			requireStoredBodies9(t, db, per0007TrustedFingerprint)
		})
	}
}

// upgrade 兼容扩展先补齐旧表，再用实账签发许可。已经切换的库不再走兼容建表。
func (s historySource) upgrade(t *testing.T) {
	db := s.open(t)
	requireStoredBodies9(t, db, s.fingerprint)
	if s.fingerprint != per0011TrustedFingerprint {
		upgradePERStore(t, db)
		requireStoredBodies9(t, db, per0007TrustedFingerprint)
	}
	// 重启后同时核对目录、函数行尾和两类索引本体。
	checkOK(t, PreparePER(t.Context(), db, signGuard9(t, db), func() error { return errPERGate }))
	requireStoredBodies9(t, db, PERGuardFingerprint())
	before, idx := seatExclusions(t, db), secretIndexID(t, db)
	checkOK(t, Apply(t.Context(), db))
	requireStoredBodies9(t, db, PERGuardFingerprint())
	if seatExclusions(t, db) != before || secretIndexID(t, db) != idx {
		t.Fatal("重启替换了已校验的索引")
	}
}
