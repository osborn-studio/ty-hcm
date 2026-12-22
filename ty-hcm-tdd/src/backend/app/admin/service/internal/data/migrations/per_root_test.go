// 已合并人员不可成为另一人的保留人员，原号码始终留在旧档案。
package migrations

import "testing"

// TestPERPersonStoreRoot 自合并、跨企业、链和环都不能被采用。
func TestPERPersonStoreRoot(t *testing.T) {
	db := perPeople(t)
	mustExec(t, db, perInsertPerson+`(13,1,2,2,'P3','0009','乔松','ACTIVE','E')`)
	expectState(t, db, "UPDATE hcm_per_person SET state='MERGED',canonical_id=11 WHERE id=11", "23514")
	expectState(t, db, "UPDATE hcm_per_person SET state='MERGED',canonical_id=21 WHERE id=11", "23503")
	// 11 指向 12 后禁止形成 11→12→13，也不能将 13 指向 11。
	mustExec(t, db, "UPDATE hcm_per_person SET state='MERGED',canonical_id=12 WHERE id=11")
	expectState(t, db, "UPDATE hcm_per_person SET state='MERGED',canonical_id=13 WHERE id=12", "23514")
	expectState(t, db, "UPDATE hcm_per_person SET state='MERGED',canonical_id=11 WHERE id=13", "23514")
	expectState(t, db, "UPDATE hcm_per_person SET state='MERGED',canonical_id=11 WHERE id=12", "23514")
	// 已合并人员的永久号也不能重新发给其他人员。
	expectState(t, db, perInsertPerson+`(14,1,2,2,'P4','0007','乔松','ACTIVE','E')`, "23505")
}
