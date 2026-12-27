// 验证同一任职段按日只占一个单位，替代修订只能写入核准清单内的切片。
package migrations

import (
	"database/sql"
	"testing"
)

// seatBoundaryDB9 在隔离模式安装保护，复用原单、相邻主岗和已转实的席位。
func seatBoundaryDB9(t *testing.T) *sql.DB {
	t.Helper()
	db := orgDB(t)
	checkOK(t, applyPERGuard(t.Context(), db))
	// 原单的席位 71 在任职段 41 使用单位 U1，至二月十六日零时结束。
	seedPERRevisions(t, db)
	seedPERPeople(t, db)
	seedPERTimeline(t, db)
	seedSeats9(t, db)
	return db
}

// TestPER0009SliceBoundary 同一实占段的两片即使单位不同，也不能重叠一天。
func TestPER0009SliceBoundary(t *testing.T) {
	db := seatBoundaryDB9(t)
	// 沿用原片的任职段和凭据，第二片改占 U2，仅覆盖原片最后一天。
	const overlap = `INSERT INTO hcm_per_seat
 (id,tenant_id,origin_book_id,revision_id,segment_no,quota_key,unit_key,occupancy_key,
 share_key,amount,state,segment_id,slice_no,valid_from,valid_until)
 SELECT $1,tenant_id,origin_book_id,revision_id,segment_no,quota_key,$2,occupancy_key,
 share_key,amount,state,segment_id,$3,$4,valid_until FROM hcm_per_seat
 WHERE id=$5 AND unit_key=$6 AND state=$7 AND segment_id=$8`
	// 切片号不同，必须命中期间排他约束。
	policyCheck9{t, db}.expectState(overlap, "23P01", 75, "U2", 2, "2028-02-15", 71, "U1", "USED", 41)
}

// TestPER0009UnapprovedPiece 原片尚未标记替代时，已批准的清单也应限制单独写入的预占。
func TestPER0009UnapprovedPiece(t *testing.T) {
	db := seatBoundaryDB9(t)
	// 修订 5 的快照只核准席位 72 和 73，保留原片 71 不动。
	seed0004Memberships(t, db)
	perApproveBasis(t, db)
	approveSeats9(t, db)
	// 用新段号和空闲单位单独预占，避开原片的期间排他。
	tx := seatTx9(t, db)
	seatWrite9(t, tx, perInsertSeat, 75, 1, 1, 5, "S3", "Q1", "U2", "O3", "A", "1", "HELD", "2028-02-15", "2028-02-16")
	// 只提前执行归属约束，确认拒绝发生在本次核验。
	_, err := tx.ExecContext(t.Context(), "SET CONSTRAINTS tr_per_seat_owner IMMEDIATE")
	requirePER0004SQLState(t, err, "23514")
	// 在测试上下文取消前结束已拒绝的事务，避免驱动取消与清理回滚竞争。
	checkOK(t, tx.Rollback())
}
