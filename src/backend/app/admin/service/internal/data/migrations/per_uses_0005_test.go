// 多人同类资料与多次更正按不同用途逐笔登记。
package migrations

import (
	"database/sql"
	"strings"
	"testing"
)

// seedPurposes5 为两位合成人员建立四版资料，前三份是同人连续更正。
func seedPurposes5(t *testing.T, db *sql.DB) {
	const secret = `INSERT INTO hcm_per_secret(id,tenant_id,uid,item,person_id,object_key,key_version,digest)
 SELECT n,1,$1||n,$2,CASE n WHEN 4 THEN 12 ELSE 11 END,$3||n,1,$4 FROM generate_series(1,4) n`
	checkOK(t, execPER0004(t, db, secret, "uid-", "PHONE", "sealed-", strings.Repeat("c", 64)))
	// 不同人的同版允许共存，解释用途时必须能追溯到当时的资料版。
	const profile = `INSERT INTO hcm_per_profile(id,tenant_id,person_id,field_code,edition,secret_id,command_id,active_from,active_until)
 SELECT id,tenant_id,person_id,item,CASE id WHEN 4 THEN 1 ELSE id END,id,1,$1::timestamptz+id*interval '1 day',
 CASE WHEN id<3 THEN $1::timestamptz+(id+1)*interval '1 day' END FROM hcm_per_secret WHERE tenant_id=1`
	checkOK(t, execPER0004(t, db, profile, "2028-01-01T00:00:00Z"))
}

// TestPER0005Uses 不同主体、历史版本和同一密文的其他用途均独立保存。
func TestPER0005Uses(t *testing.T) {
	db := perAuditDB(t)
	seedPurposes5(t, db)
	const uses = `INSERT INTO hcm_per_retention(tenant_id,book_id,company_key,secret_id,subject_key,profile_id,scope_key,from_at,state,due_at)
 SELECT tenant_id,1,$1,secret_id,$2||person_id,id,$3,active_from,$4,active_from+interval '1 year'
 FROM hcm_per_profile WHERE tenant_id=1 AND id<=$5`
	checkOK(t, execPER0004(t, db, uses, "co", "p-", "job", "OPEN", 4))
	checkOK(t, execPER0004(t, db, uses, "co", "p-", "receipt", "OPEN", 1))
	requirePER0004SQLState(t, execPER0004(t, db, uses, "co", "p-", "job", "OPEN", 1), "23505")
	// 通过资料编号、原密文和主体共同回查，不能只检查行数。
	const q = `SELECT string_agg(concat_ws('/',r.subject_key,p.edition,r.secret_id,r.scope_key),',' ORDER BY p.id,r.scope_key)
 FROM hcm_per_retention r JOIN hcm_per_profile p ON (p.tenant_id,p.id,p.secret_id)=(r.tenant_id,r.profile_id,r.secret_id)
 WHERE r.tenant_id=$1 AND r.book_id=$2 AND r.from_at=p.active_from AND r.due_at IS NOT NULL`
	var got string
	checkOK(t, db.QueryRowContext(t.Context(), q, 1, 1).Scan(&got))
	// 核验旧用途还在，最后一条属于另一人。
	if got != "p-11/1/1/job,p-11/1/1/receipt,p-11/2/2/job,p-11/3/3/job,p-12/1/4/job" {
		t.Fatal("跨人串用或历史用途丢失")
	}
}
