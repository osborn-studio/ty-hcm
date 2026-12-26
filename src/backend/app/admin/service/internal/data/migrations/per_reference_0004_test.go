// 兼容期在随机模式试装本组外键。原迁移脚本和在线安装路径保持不变。
package migrations

import (
	_ "embed"
	"testing"
)

// perDocketReferences 仅供隔离验证，统一切换前不得接入 Apply。
//
//go:embed per_docket_references.sql
var perDocketReferences string

// TestPER0004ReferenceScope 有效原单与修订均存在也不得串企业、串账套或串单。
func TestPER0004ReferenceScope(t *testing.T) {
	db := orgDB(t)
	seedBook(t, db)
	verifyFlow(t, db)
	seed0004Memberships(t, db)
	mustExec(t, db, perDocketReferences)
	mustExec(t, db, docket0004Insert)
	// 改成存在的另一企业账套、同企业另一账套或同账套另一单的修订。
	expectState(t, db, "UPDATE hcm_per_docket SET tenant_id=2,book_id=3", "23503")
	expectState(t, db, "UPDATE hcm_per_docket SET book_id=2", "23503")
	expectState(t, db, "UPDATE hcm_per_docket SET revision_id=2", "23503")
}
