// 账套映射不允许跨企业引用或重复核算。
package migrations

import (
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent/migrate"
	"testing"
)

// TestBookMapping 在真实隔离模式内复核复合引用和主核算时间范围。
func TestBookMapping(t *testing.T) {
	db := isolatedDB(t)
	checkOK(t, migrate.NewSchema(entsql.OpenDB(dialect.Postgres, db)).Create(t.Context()))
	checkOK(t, Apply(t.Context(), db))
	seedBook(t, db)
	q := `INSERT INTO hcm_book_org(tenant_id,book_id,org_id,business,purpose,valid_from,evidence) VALUES `
	expectState(t, db, q+"(1,3,1,'HR','PRIMARY',now(),'ok')", "23503")
	expectState(t, db, q+"(1,1,1,'HR','OTHER',now(),'ok')", "23514")
	mustExec(t, db, q+"(1,1,1,'HR','PRIMARY',now(),'ok')")
	mustExec(t, db, q+"(1,2,1,'HR','SUMMARY',now(),'ok')")
	expectState(t, db, q+"(1,2,1,'HR','PRIMARY',now(),'ok')", "23P01")
}
