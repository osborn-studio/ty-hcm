// 在两个独立实库核对生成目标和升级前受保护的兼容结构。
package migrations

import (
	"database/sql"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent/migrate"
)

// TestPER0009Ent 生成定义须只认四列，兼容建表仍保持既有三列。
func TestPER0009Ent(t *testing.T) {
	old := orgDB(t)
	requireSeatKey9(t, old, "tenant_id,revision_id,segment_no")
	db := isolatedDB(t)
	target := migrate.NewSchema(entsql.OpenDB(dialect.Postgres, db))
	checkOK(t, target.Create(t.Context()))
	requireSeatKey9(t, db, "tenant_id,revision_id,segment_no,slice_no")
	// 两次建表不得退回原键，亦不能改动另一模式。
	oid := seatIndex6(t, db)
	checkOK(t, target.Create(t.Context()))
	if seatIndex6(t, db) != oid {
		t.Fatal("重启重建席位唯一键")
	}
	requireSeatKey9(t, old, "tenant_id,revision_id,segment_no")
}

// requireSeatKey9 同时核验列序、作用表、无条件唯一和生效状态。
func requireSeatKey9(t *testing.T, db *sql.DB, want string) {
	t.Helper()
	const query = `SELECT string_agg(a.attname,',' ORDER BY k.ord)
 FROM pg_index i CROSS JOIN LATERAL unnest(i.indkey) WITH ORDINALITY AS k(n,ord)
 JOIN pg_attribute a ON a.attrelid=i.indrelid AND a.attnum=k.n
 WHERE i.indexrelid='ux_per_seat_revision'::regclass AND i.indrelid='hcm_per_seat'::regclass
 AND i.indisvalid AND i.indisready AND i.indisunique AND i.indpred IS NULL AND i.indnkeyatts=i.indnatts`
	var got string
	checkOK(t, db.QueryRowContext(t.Context(), query).Scan(&got))
	if got != want {
		t.Fatalf("席位唯一列序 %s，期望 %s", got, want)
	}
}
