// 上传只存合成对象引用，重复序号拒绝后原登记必须仍可核对。
package migrations

import (
	"database/sql"
	"strings"
	"testing"
)

// TestPER0005Part 同一上传的序号和同企业的对象键分别受保护。
func TestPER0005Part(t *testing.T) {
	db := per0004OrgTaskDB(t)
	const upload = `INSERT INTO hcm_per_upload(id,tenant_id,book_id,member_id,binding_id,actor_key,command_id,
 root_id,attempt,target_key,first_at,deadline,expected_digest,state)
 VALUES($1,1,1,1,1,$2,1,$1,1,$3,now(),now()+interval '1 hour',$4,$5)`
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	checkOK(t, execPER0004(t, db, upload, 11, "writer", "intent", a, "RECEIVING"))
	// 换内容或换序号分别撞到独立的唯一键。
	const part = `INSERT INTO hcm_per_part(tenant_id,book_id,upload_id,ordinal,object_key,digest,size_bytes,state)
 VALUES(1,1,11,$1,$2,$3,128,$4)`
	checkOK(t, execPER0004(t, db, part, 1, "tmp-a", a, "READY"))
	requirePER0004SQLState(t, execPER0004(t, db, part, 1, "tmp-b", b, "READY"), "23505")
	requirePER0004SQLState(t, execPER0004(t, db, part, 2, "tmp-a", b, "READY"), "23505")
	checkFirstPart0005(t, db, a)
}

// checkFirstPart0005 失败不能改动原摘要和对象键。
func checkFirstPart0005(t *testing.T, db *sql.DB, a string) {
	var ok bool
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT count(*)=1 AND bool_and(ordinal=1 AND object_key=$1 AND digest=$2)
 FROM hcm_per_part WHERE tenant_id=1 AND book_id=1 AND upload_id=11`, "tmp-a", a).Scan(&ok))
	// 同时核对基数和内容。
	if !ok {
		t.Fatal("原临时块被覆盖")
	}
}
