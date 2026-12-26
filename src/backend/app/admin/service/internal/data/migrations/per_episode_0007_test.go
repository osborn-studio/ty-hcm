// 报到转工作后通过企业内的原始报到键查询，不从姓名或日期猜测。
package migrations

import "testing"

// TestPER0007Episode 原工作不补造报到，转入时同一报到只关联一份工作。
func TestPER0007Episode(t *testing.T) {
	db := perTimeline(t)
	var empty bool
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT episode_key IS NULL FROM hcm_per_employment WHERE id=$1`, 31).Scan(&empty))
	// 旧关系不能凭空产生报到键。
	if !empty {
		t.Fatal("旧工作被回填了报到")
	}
	checkOK(t, execPER0004(t, db, `UPDATE hcm_per_employment SET episode_key=$1 WHERE id=$2`, "episode", 31))
	const add = `INSERT INTO hcm_per_employment(id,tenant_id,origin_book_id,revision_id,employment_no,person_id,employer_key,
 relation_kind,relation_proof,last_event_id,valid_from,valid_until,episode_key)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`
	requirePER0004SQLState(t, execPER0004(t, db, add, 32, 1, 2, 2, "E2", 11, "C2", "LABOR", "R2", 2, "2028-03-01", "2028-04-01", "episode"), "23505")
}
