// 历史替代不能靠非更正单解除，合法换版后原数据仍可回查。
package migrations

import "testing"

// TestPEREmploymentStoreSegmentHistory 同一更正单替代旧段时，主职仍完整覆盖，状态史仍可回查。
func TestPEREmploymentStoreSegmentHistory(t *testing.T) {
	db := perTimeline(t)
	perApproveBasis(t, db)
	mustExec(t, db, perInsertTerm+`(61,1,1,1,31,'STATUS','PROBATION','R1','2028-02-01','2028-02-16')`)
	expectState(t, db, "UPDATE hcm_per_term SET replaced_by=2 WHERE id=61", "23514")
	expectState(t, db, "UPDATE hcm_per_term SET value_key='REGULAR' WHERE id=61", "23514")
	// 先替代原段再写同期间的更正段，提交时仍应连续。
	mustExec(t, db, `BEGIN;
 UPDATE hcm_per_term SET replaced_by=4 WHERE id=61;
 UPDATE hcm_per_segment SET replaced_by=4,version=version+1 WHERE id=41;`+perInsertSegment+
		`(46,1,1,4,'S6',31,'PRIMARY',11,'W11','Asia/Shanghai','P13','A','1','Q1','O1','G1','C1','CNY','R4','2028-02-01','2028-02-16');COMMIT;`)
	expectState(t, db, "DELETE FROM hcm_per_term WHERE id=61", "23514")
	expectState(t, db, "DELETE FROM hcm_per_segment WHERE id=41", "23514")
	expectState(t, db, "UPDATE hcm_per_segment SET position_key='REWRITE' WHERE id=41", "23514")
	var n int
	checkOK(t, db.QueryRowContext(t.Context(), "SELECT count(*) FROM hcm_per_segment WHERE id=41 AND replaced_by=4 AND position_key='P11'").Scan(&n))
	// 更正前的岗位和版本必须保留。
	if n != 1 {
		t.Fatalf("原任职段未保留")
	}
}

// TestPEREmploymentStoreOpen 无上界雇佣必须始终覆盖，不得用远期日期冒充开放上界。
func TestPEREmploymentStoreOpen(t *testing.T) {
	db := perTimeline(t)
	mustExec(t, db, `BEGIN;
 UPDATE hcm_per_employment SET valid_until=NULL,version=version+1 WHERE id=31;
 UPDATE hcm_per_segment SET valid_until=NULL,version=version+1 WHERE id=42;COMMIT;`)
	expectState(t, db, "UPDATE hcm_per_segment SET valid_until='9999-12-31' WHERE id=42", "23514")
	expectState(t, db, "UPDATE hcm_per_segment SET replaced_by=2 WHERE id=42", "23514")
	checkOK(t, db.PingContext(t.Context()))
}
