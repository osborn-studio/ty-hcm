// 只剩非表对象的目录也不是空库，授权与行策略变化必须使旧指纹失效。
package migrations

import "testing"

// TestPER0003OtherObjects 仅预置一种目录对象，不能误判为空模式。
func TestPER0003OtherObjects(t *testing.T) {
	for name, ddl := range map[string]string{
		"视图": "CREATE VIEW orphan_view AS SELECT 1 AS id",
		"序列": "CREATE SEQUENCE orphan_no",
		"枚举": "CREATE TYPE orphan_status AS ENUM ('YES','NO')",
		"域":  "CREATE DOMAIN orphan_key AS bigint CHECK (VALUE>0)",
	} {
		t.Run(name, func(t *testing.T) {
			db := isolatedDB(t)
			mustExec(t, db, ddl)
			requirePER0003Inventory(t, db, "PARTIAL")
		})
	}
}

// TestPER0003CatalogAccess 改变授权、可见规则或列定义不允许被误认作基线。
func TestPER0003CatalogAccess(t *testing.T) {
	for name, ddl := range map[string]string{
		"行级安全": "ALTER TABLE hcm_per_person ENABLE ROW LEVEL SECURITY",
		"行策略":  "CREATE POLICY hidden ON hcm_per_person USING (false)",
		"写授权":  "GRANT UPDATE ON hcm_per_person TO PUBLIC",
		"列授权":  "GRANT SELECT (person_key) ON hcm_per_person TO PUBLIC",
		"额外视图": "CREATE VIEW extra_row AS SELECT id FROM hcm_per_person",
	} {
		t.Run(name, func(t *testing.T) { requirePER0003Damaged(t, isolatedDB(t), ddl) })
	}
}
