// 从上一张卡的冻结目录升级，保留旧任职、政策、席位与企业读数。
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

// withoutPeriods6 在独立副本剥离本组新增表列与反查索引。
func withoutPeriods6(tables []*schema.Table) []*schema.Table {
	tables = withoutActions7(tables)
	cols := periodColumns6()
	// 逐表排除本版新增列和反查索引。
	for _, tb := range tables {
		trimPeriod6(tb)
	}
	return slices.DeleteFunc(tables, func(tb *schema.Table) bool {
		name, per := strings.CutPrefix(tb.Name, "hcm_per_")
		_, found := cols[name]
		return per && found
	})
}

// trimPeriod6 不改变旧席位唯一键，也不删除其他组的索引。
func trimPeriod6(tb *schema.Table) {
	extra := map[string][]string{
		"hcm_per_policy":     {"version", "state", "closed_by", "maker_binding_id", "checker_binding_id", "decision_at", "voided_at"},
		"hcm_per_employment": {"hired_on"}, "hcm_per_basis": {"proof_schema"}, "hcm_per_term": {"planned_until"},
		"hcm_per_segment": {"department_id", "supervisor_id", "seat_exempt", "exempt_ref"},
		"hcm_per_seat":    {"slice_no", "superseded_by"},
	}
	names := []string{"ix_per_identifier_lookup", "ux_per_policy_requested", "ix_per_policy_closed", "ix_per_policy_maker",
		"ix_per_policy_checker", "ix_per_segment_department", "ix_per_segment_supervisor", "ix_per_segment_exempt", "ix_per_seat_superseded"}
	// 只改 CopyTables 的返回值。
	tb.Indexes = slices.DeleteFunc(tb.Indexes, func(idx *schema.Index) bool { return slices.Contains(names, idx.Name) })
	tb.Columns = slices.DeleteFunc(tb.Columns, func(c *schema.Column) bool { return slices.Contains(extra[tb.Name], c.Name) })
}

// priorPeriod6 按生成器原入口建库再装手写保护。
func priorPeriod6(t *testing.T) *sql.DB {
	db := isolatedDB(t)
	sc := migrate.NewSchema(entsql.OpenDB(dialect.Postgres, db))
	tables, err := schema.CopyTables(migrate.Tables)
	checkOK(t, err)
	checkOK(t, migrate.Create(t.Context(), sc, withoutPeriods6(tables)))
	checkOK(t, Apply(t.Context(), db))
	// 已有人员、期间、依据、号段和名额必须真实存在。
	seedBaseOrg(t, db)
	seedPERRevisions(t, db)
	seedPERPeople(t, db)
	seedPERTimeline(t, db)
	seedPeriod6(t, db)
	return db
}

// TestPER0006Upgrade 真实升级和重启后同构，且历史版本、权属及水位不漂移。
func TestPER0006Upgrade(t *testing.T) {
	db := priorPeriod6(t)
	before, err := CapturePER(t.Context(), db)
	checkOK(t, err)
	// 必须从真实旧版和非空账面开始。
	if before.Stage != "0010" || before.Fingerprint != per0005TrustedFingerprint || len(before.Tenants) == 0 {
		t.Fatal("未复现资料扩展后的冻结目录", before.Fingerprint)
	}
	original := seatIndex6(t, db)
	// 首次升级与第二次启动均核账。
	upgradePERStore(t, db)
	checkPeriodUpgrade6(t, db, before, original)
	upgradePERStore(t, db)
	checkPeriodUpgrade6(t, db, before, original)
}

// seatIndex6 取目录对象身份，定义相同但原位删除重建仍须报错。
func seatIndex6(t *testing.T, db *sql.DB) int64 {
	var oid int64
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT 'ux_per_seat_revision'::regclass::oid`).Scan(&oid))
	return oid
}

// checkPeriodUpgrade6 即使改片号和可占单位也不能绕过原三列唯一。
func checkPeriodUpgrade6(t *testing.T, db *sql.DB, before PERInventory, original int64) {
	checkPeriod6(t, db)
	// 同名重建等同于越过扩展期边界。
	if seatIndex6(t, db) != original {
		t.Fatal("旧席位键被重建")
	}
	args := perSeatArgs(perSeatClaim{id: 92, segmentNo: "held-six", occupancyKey: "other-six", shareKey: "other-six"})
	args[6] = "U2"
	q := strings.Replace(perInsertSeat, "valid_until)", "valid_until,slice_no)", 1)
	q = strings.Replace(q, "$13)", "$13,$14)", 1)
	requirePER0004SQLState(t, execPER0004(t, db, q, append(args, 2)...), "23505")
	// 再按独立新装核对账面及目录。
	inv, err := InspectPER(t.Context(), db)
	checkOK(t, err)
	t.Log("升级目录指纹", inv.Fingerprint)
	comparePER0004Upgrade(t, db, before)
}
