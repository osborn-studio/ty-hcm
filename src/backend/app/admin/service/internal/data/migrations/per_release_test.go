// 预占取消与真实占用结束必须区分，历史名额不能重新出售。
package migrations

import "testing"

// perSeatRow 同一核准名额的不同有效期间。
const perSeatRow = `INSERT INTO hcm_per_seat
 (id,tenant_id,origin_book_id,revision_id,segment_no,quota_key,unit_key,occupancy_key,
 share_key,amount,state,segment_id,valid_from,valid_until) VALUES `

// perHeldSeat 预占半个月的单位。
const perHeldSeat = `(71,1,1,1,'S0','Q1','U1','O1','A','1','HELD',NULL,'2028-02-01','2028-02-16')`

// TestPEREmploymentStoreRelease 取消预占应腾出名额，释放实占必须保留历史排他。
func TestPEREmploymentStoreRelease(t *testing.T) {
	db := perTimeline(t)
	mustExec(t, db, perSeatRow+perHeldSeat)
	const release = "UPDATE hcm_per_seat SET state='RELEASED',version=version+1,release_ref='R',released_at=now() WHERE id="
	mustExec(t, db, release+"71")
	// 同一单位已解除预留，可以由真正的任职占用。
	mustExec(t, db, perSeatRow+`(72,1,1,1,'S1','Q1','U1','O1','A','1','USED',41,'2028-02-01','2028-02-16')`)
	mustExec(t, db, release+"72")
	expectState(t, db, perSeatRow+`(73,1,1,1,'S3','Q1','U1','O3','C','1','HELD',NULL,'2028-02-15','2028-03-01')`, "23P01")
	mustExec(t, db, perSeatRow+`(73,1,1,1,'S2','Q1','U1','O1','A','1','USED',42,'2028-02-16','2028-03-01')`)
	// 清空引用、撤掉历史或倒退状态都不得使旧期间重新可用。
	expectState(t, db, "UPDATE hcm_per_seat SET segment_id=NULL WHERE id=72", "23514")
	expectState(t, db, "UPDATE hcm_per_seat SET state='HELD',segment_id=NULL,release_ref=NULL,released_at=NULL WHERE id=72", "23514")
	expectState(t, db, "DELETE FROM hcm_per_seat WHERE id=72", "23514")
	var n int
	checkOK(t, db.QueryRowContext(t.Context(), "SELECT count(*) FROM hcm_per_seat WHERE segment_id IS NOT NULL").Scan(&n))
	if n != 2 {
		t.Fatalf("实际使用历史行数 %d，期望 2", n)
	}
}

// TestPEREmploymentStoreSeatProof 校验原单、段号、状态和数量，过时的预占版本不能再释放。
func TestPEREmploymentStoreSeatProof(t *testing.T) {
	db := perTimeline(t)
	mustExec(t, db, perSeatRow+perHeldSeat)
	const change = "UPDATE hcm_per_seat SET "
	// 用同租户其他段冒领预占也必须失败。
	expectState(t, db, change+"segment_id=41,state='USED',version=2 WHERE id=71", "23503")
	expectState(t, db, perSeatRow+`(72,1,1,3,'S3','Q1','U2','O2','A','1','HELD',NULL,'2028-02-16',NULL)`, "23503")
	for _, key := range []string{"state='UNKNOWN'", "state='USED'", "state='RELEASED'", "release_ref='R'",
		"amount='-1'", "unit_key=' '", "valid_until=valid_from", "version=0"} {
		expectState(t, db, change+key+" WHERE id=71", "23514")
	}
	// 正确版本首先释放。旧版本更新影响零行，不能覆盖已确认结果。
	const release = change + "state='RELEASED',version=version+1,release_ref='R',released_at=now() WHERE id=71 AND tenant_id=1 AND version=1"
	mustExec(t, db, release)
	result, err := db.ExecContext(t.Context(), release)
	checkOK(t, err)
	rows, err := result.RowsAffected()
	checkOK(t, err)
	if rows != 0 {
		t.Fatalf("过期版本仍可覆盖，影响行数 %d", rows)
	}
}

// TestPEREmploymentStoreSeatOwner 支援不另占名额，真实任职不能冒领另一份核准占用。
func TestPEREmploymentStoreSeatOwner(t *testing.T) {
	db := perSupportDB(t)
	// 即使凭据相同、期间合法，支援段也只能共享派出段，不得新增实占。
	expectState(t, db, perSeatRow+`(71,1,1,1,'S5','Q1','U1','O1','A','1','USED',45,'2028-02-10','2028-02-16')`, "23514")
	expectState(t, db, perSeatRow+`(71,1,1,1,'S1','Q2','U1','O1','A','1','USED',41,'2028-02-01','2028-02-16')`, "23514")
	expectState(t, db, perSeatRow+`(71,1,1,1,'S1','Q1','U1','O1','B','1','USED',41,'2028-02-01','2028-02-16')`, "23514")
	expectState(t, db, perSeatRow+`(71,1,1,1,'S1','Q1','U1','O1','A','1e0','USED',41,'2028-02-01','2028-02-16')`, "23514")
	// 实占支持从预占转入，随后从任职侧改错占用凭证也必须回滚。
	mustExec(t, db, perSeatRow+`(71,1,1,1,'S1','Q1','U1','O1','A','1','HELD',NULL,'2028-02-01','2028-02-16')`)
	mustExec(t, db, "UPDATE hcm_per_seat SET state='USED',segment_id=41,version=2 WHERE id=71 AND version=1")
	expectState(t, db, "UPDATE hcm_per_segment SET occupancy_key='OTHER' WHERE id=41", "23514")
	expectState(t, db, "UPDATE hcm_per_seat SET state='HELD',segment_id=NULL,version=3 WHERE id=71", "23514")
}
