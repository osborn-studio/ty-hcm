// 验证整片未用时的唯一退还路径及存量升级，保留旧保护的全部有效历史。
package migrations

import (
	"database/sql"
	"testing"
)

// TestPER0009ZeroRelease 只有转实后带凭据的一次释放可以收短到起日。
func TestPER0009ZeroRelease(t *testing.T) {
	db := seatBoundaryDB9(t)
	rejectZeroInsert9(t, db)
	const update = "UPDATE hcm_per_seat SET version=version+1,valid_until=valid_from"
	const release = ",state='RELEASED',released_at=now(),release_ref='whole' WHERE id=71"
	requirePER0004SQLState(t, execPER0004(t, db, update+" WHERE id=71"), "23514")
	requirePER0004SQLState(t, execPER0004(t, db, update+",state='RELEASED' WHERE id=71"), "23514")
	requirePER0004SQLState(t, execPER0004(t, db, update+"-1"+release), "23514")
	// 原单位可供另一预留使用，但初始占用不能重写、复活或转成替代。
	checkOK(t, execPER0004(t, db, update+release))
	requirePER0004SQLState(t, execPER0004(t, db, update+" WHERE id=71"), "23514")
	requirePER0004SQLState(t, execPER0004(t, db, update+",state='USED',release_ref=NULL,released_at=NULL WHERE id=71"), "23514")
	requirePER0004SQLState(t, execPER0004(t, db, seatMark9, 2, 71), "23514")
	checkOK(t, execPER0004(t, db, perInsertSeat, 75, 1, 1, 1, "S3", "Q1", "U1", "O3", "A", "1", "HELD", "2028-02-01", "2028-02-16"))
	checkOK(t, Apply(t.Context(), db))
	requireStoredBodies9(t, db, PERGuardFingerprint())
}

// rejectZeroInsert9 即使关联和释放依据俱全也不能从插入直接生成空片。
func rejectZeroInsert9(t *testing.T, db *sql.DB) {
	const direct = `INSERT INTO hcm_per_seat(id,tenant_id,origin_book_id,revision_id,segment_no,quota_key,unit_key,occupancy_key,
share_key,amount,state,segment_id,valid_from,valid_until,release_ref,released_at)
SELECT 75,tenant_id,origin_book_id,revision_id,segment_no,quota_key,unit_key,occupancy_key,
share_key,amount,$1,segment_id,valid_from,valid_from,$2,$3 FROM hcm_per_seat WHERE id=71`
	requirePER0004SQLState(t, execPER0004(t, db, direct, "USED", nil, nil), "23514")
	requirePER0004SQLState(t, execPER0004(t, db, direct, "RELEASED", "bad", "2028-02-01"), "23514")
	requirePER0004SQLState(t, execPER0004(t, db, perInsertSeat, 75, 1, 1, 1, "S3", "Q1", "U1", "O3", "A", "1", "HELD", "2028-02-01", "2028-02-01"), "23514")
}

// TestPER0009ZeroUpgrade 从上一次登记的增量及非空业务账升级，逐行核对原件。
func TestPER0009ZeroUpgrade(t *testing.T) {
	db := priorProtection(t)
	mustExec(t, db, perInstallSQL(incrementGuardDDL))
	requirePER0003SameFingerprint(t, per0011IncrementFingerprint, guardFingerprint9(t, db))
	seedPERTimeline(t, db)
	seedSeats9(t, db)
	const rows = "SELECT jsonb_agg(to_jsonb(s) ORDER BY id)::text FROM hcm_per_seat s"
	// 独立快照逐行比对，避免只数总量漏掉原件篡改。
	var before, after string
	checkOK(t, db.QueryRowContext(t.Context(), rows).Scan(&before))
	checkOK(t, applyPERGuard(t.Context(), db))
	checkOK(t, Apply(t.Context(), db))
	requireStoredBodies9(t, db, PERGuardFingerprint())
	checkOK(t, db.QueryRowContext(t.Context(), rows).Scan(&after))
	if before != after || per0011IncrementFingerprint == PERGuardFingerprint() {
		t.Fatal("保护未升级或席位被改写")
	}
}
