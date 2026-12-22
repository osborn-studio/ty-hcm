// 主职排他、组织租户与实际任职输入由同一 PostgreSQL 约束入口保护。
package migrations

import "testing"

// TestPEREmploymentStorePrimary 既不能挤占原主职，也不能通过空主职或换雇佣绕开历史。
func TestPEREmploymentStorePrimary(t *testing.T) {
	db := perTimeline(t)
	// 既有主职 16 日换店，两个主职在 15 日发生重叠。
	expectState(t, db, "UPDATE hcm_per_segment SET valid_from='2028-02-15' WHERE id=42", "23P01")
	expectState(t, db, "UPDATE hcm_per_segment SET org_id=21 WHERE id=41", "23503")
	expectState(t, db, "UPDATE hcm_per_segment SET revision_id=2 WHERE id=41", "23503")
	expectState(t, db, "UPDATE hcm_per_segment SET valid_until=valid_from WHERE id=41", "23514")
	// 缺岗位、币种格式错误、份额非法均直接阻止。
	expectState(t, db, "UPDATE hcm_per_segment SET position_key=' ' WHERE id=41", "23514")
	expectState(t, db, "UPDATE hcm_per_segment SET currency='usd' WHERE id=41", "23514")
	expectState(t, db, "UPDATE hcm_per_segment SET currency='U$$' WHERE id=41", "23514")
	expectState(t, db, "UPDATE hcm_per_segment SET fte='1.000000000' WHERE id=41", "23514")
	expectState(t, db, "UPDATE hcm_per_segment SET fte='1234567890123.12345678' WHERE id=41", "23514")
	expectState(t, db, "UPDATE hcm_per_segment SET fte='1e-6' WHERE id=41", "23514")
	checkTimelineRows(t, db)
}

// TestPEREmploymentStoreContract 期间不可倒置，不得换账套伪造原单或借用另一企业人员。
func TestPEREmploymentStoreContract(t *testing.T) {
	db := perTimeline(t)
	expectState(t, db, "UPDATE hcm_per_employment SET origin_book_id=2 WHERE id=31", "23503")
	expectState(t, db, "UPDATE hcm_per_employment SET person_id=21 WHERE id=31", "23503")
	expectState(t, db, "UPDATE hcm_per_employment SET valid_until='2028-01-31' WHERE id=31", "23514")
	expectState(t, db, "UPDATE hcm_per_employment SET relation_proof=' ' WHERE id=31", "23514")
	expectState(t, db, "UPDATE hcm_per_employment SET valid_from='2028-01-31' WHERE id=31", "23514")
	// 雇佣首尾必须同时适用于主职，缺首段或者末段为有限期均失败。
	expectState(t, db, "UPDATE hcm_per_employment SET valid_until=NULL WHERE id=31", "23514")
	expectState(t, db, "UPDATE hcm_per_segment SET employment_id=92 WHERE id=42", "23503")
	checkTimelineRows(t, db)
}
