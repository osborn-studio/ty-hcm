// 在同一合成库核对实占保护、核准重切、提交时校验及失败回滚。
package migrations

import (
	"database/sql"
	"testing"
)

// TestPER0009Seat 在空业务库重装约束，再使用真实原单、人员和任职。
func TestPER0009Seat(t *testing.T) {
	db := seatBoundaryDB9(t)
	// 在同一组原单和相邻主岗上追加命令事件。
	seedPERAudit(t, db)
	seed0004Memberships(t, db)
	// 同一额度先实占再释放第二段，历史期间仍受保护。
	checkOwners9(t, db)
	// 同一原单的普通核准不能冒充逐片核准。
	perApproveBasis(t, db)
	approveSeats9(t, db)
	rejectSeats9(t, db)
	applySeats9(t, db)
	// 重装必须保留经审批的原件、两片新占用及释放历史。
	checkOK(t, Apply(t.Context(), db))
	readSeats9(t, db)
}

// seatTx9 即使写入中途失败也归还事务连接。
func seatTx9(t *testing.T, db *sql.DB) *sql.Tx {
	t.Helper()
	tx, err := db.BeginTx(t.Context(), nil)
	checkOK(t, err)
	// 正常提交及拒绝提交后均可安全回收。
	t.Cleanup(func() {
		// 仅忽略事务已经结束的标准状态。
		if err := tx.Rollback(); err != sql.ErrTxDone {
			checkOK(t, err)
		}
	})
	return tx
}

// seatWrite9 统一检查事务内写入，防止零行更新造成假阳性。
func seatWrite9(t *testing.T, tx *sql.Tx, query string, args ...any) {
	t.Helper()
	result, err := tx.ExecContext(t.Context(), query, args...)
	checkOK(t, err)
	// 合成写入必须真实命中。
	n, err := result.RowsAffected()
	checkOK(t, err)
	// 约束应在预定环节发挥作用。
	if n == 0 {
		t.Fatal("席位合成写入未命中")
	}
}

// seatMark9 仅允许版本前进一版并标记替代修订。
const seatMark9 = `UPDATE hcm_per_seat SET superseded_by=$1,version=version+1 WHERE id=$2`

// seedSeats9 首段预占转实，第二段真实释放。
func seedSeats9(t *testing.T, db *sql.DB) {
	t.Helper()
	tx := seatTx9(t, db)
	// 相邻的同一单位不应争用同一天。
	seatWrite9(t, tx, perInsertSeat, 71, 1, 1, 1, "S1", "Q1", "U1", "O1", "A", "1", "HELD", "2028-02-01", "2028-02-16")
	seatWrite9(t, tx, `UPDATE hcm_per_seat SET state=$1,segment_id=$2,version=$3 WHERE id=$4`, "USED", 41, 2, 71)
	// 已释放实占保留原末日和释放凭据。
	seatWrite9(t, tx, `INSERT INTO hcm_per_seat
        (id,tenant_id,origin_book_id,revision_id,segment_no,quota_key,unit_key,occupancy_key,
        share_key,amount,state,segment_id,valid_from,valid_until)
        VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
		74, 1, 1, 1, "S2", "Q1", "U1", "O1", "A", "1", "USED", 42, "2028-02-16", "2028-03-01")
	seatWrite9(t, tx, `UPDATE hcm_per_seat SET state=$1,version=$2,release_ref=$3,released_at=now() WHERE id=$4`,
		"RELEASED", 2, "R74", 74)
	checkOK(t, tx.Commit())
}

// checkOwners9 从任职和席位两侧验证原有保护及新增的不可改列。
func checkOwners9(t *testing.T, db *sql.DB) {
	t.Helper()
	// 任职侧的凭据漂移必须在提交时拦截。
	tx := seatTx9(t, db)
	seatWrite9(t, tx, `UPDATE hcm_per_segment SET occupancy_key=$1 WHERE id=$2`, "other", 41)
	expectCommitState(t, tx, "23514")
	// 释放过的真实历史不能出售或回写，首片也不能换号。
	err := execPER0004(t, db, perInsertSeat, 75, 1, 1, 1, "S3", "Q1", "U1", "O3", "A", "1", "HELD", "2028-02-16", "2028-02-17")
	requirePER0004SQLState(t, err, "23P01")
	const renumber = `UPDATE hcm_per_seat SET slice_no=$1,version=version+1 WHERE id=$2`
	requirePER0004SQLState(t, execPER0004(t, db, renumber, 2, 71), "23514")
	requirePER0004SQLState(t, execPER0004(t, db, renumber, 2, 74), "23514")
	// 不能在插入时直接把记录藏到排他条件之外。
	const hide = `INSERT INTO hcm_per_seat(id,tenant_id,origin_book_id,revision_id,segment_no,quota_key,
        unit_key,occupancy_key,share_key,amount,state,valid_from,superseded_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`
	err = execPER0004(t, db, hide, 76, 1, 1, 1, "S4", "Q1", "U1", "O4", "A", "1", "HELD", "2028-02-01", 1)
	requirePER0004SQLState(t, err, "23514")
}

// seatPlan9 只核准原实占第二版的两片。长编号和版本按十进制文本传递。
const seatPlan9 = `{"71":{
 "before":{"revisionId":"1","version":"2","segmentId":"41","sliceNo":1,"quotaKey":"Q1","unitKey":"U1",
 "occupancyKey":"O1","shareKey":"A","amount":"1","state":"USED","validFrom":"2028-02-01","validUntil":"2028-02-16"},
 "after":{
 "72":{"revisionId":"5","version":"1","segmentId":"41","sliceNo":1,"quotaKey":"Q1","unitKey":"U1",
 "occupancyKey":"O1","shareKey":"A","amount":"1","state":"USED","validFrom":"2028-02-01","validUntil":"2028-02-08"},
 "73":{"revisionId":"5","version":"1","segmentId":"41","sliceNo":2,"quotaKey":"Q1","unitKey":"U1",
 "occupancyKey":"O1","shareKey":"A","amount":"1","state":"USED","validFrom":"2028-02-08","validUntil":"2028-02-16"}}}}`

// approveSeats9 对同一原单另建冻结了替代清单的批准修订和待执行指令。
func approveSeats9(t *testing.T, db *sql.DB) {
	t.Helper()
	tx := seatTx9(t, db)
	approvePlan9(t, tx, seatPlan9)
	checkOK(t, tx.Commit())
}

// approvePlan9 原单锚点始终为办件一，允许同一事务核准完整受影响清单。
func approvePlan9(t *testing.T, tx *sql.Tx, plan string) {
	t.Helper()
	// 更正原单和当前修订须一并提交。
	seatWrite9(t, tx, `INSERT INTO hcm_case(id,tenant_id,book_id,business_code,object_key,company_key,correction_of_id)
        VALUES ($1,$2,$3,$4,$5,$6,$7)`, 5, 1, 1, "PER", "seat-correction", "one", 1)
	seatWrite9(t, tx, `INSERT INTO hcm_revision(id,tenant_id,book_id,case_id,revision_no,owner_member_id,owner_binding_id,
        form_key,form_version,payload,approval_state,submitted_at,snapshot,flow_rule_id,submitter_binding_id,accept_no)
        VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,now(),jsonb_build_object('seatReplacements',$12::jsonb),$13,$14,$15)`,
		5, 1, 1, 5, 1, 1, 1, "entry", "v1", "{}", "APPROVED", plan, 10, 1, "R-5")
	// 只有实际采用完成后才能提交切片。
	seatWrite9(t, tx, `INSERT INTO hcm_execution(id,tenant_id,book_id,revision_id,initiator_binding_id,executor_key,
        due_at,owner_member_id,handler_code,input_digest,instruction_key,effect_key)
        VALUES($1,$2,$3,$4,$5,$6,now(),$7,$8,$9,$10,$11)`,
		5, 1, 1, 5, 1, "worker", 1, "PER_EDIT", seatDigest9, "I5", "E5")
}

// seatDigest9 合成执行指令和证据共用的摘要。
const seatDigest9 = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

// splitSeats9 写入实占、原件变更和替代证据，允许专门构造错片和错凭据。
func splitSeats9(t *testing.T, db *sql.DB, secondUnit, before string) *sql.Tx {
	t.Helper()
	tx := seatTx9(t, db)
	writePieces9(t, tx, secondUnit)
	recordSeats9(t, tx, before)
	return tx
}

// writePieces9 核准主岗第一片与第二片，第二片可专门传入错误单位。
func writePieces9(t *testing.T, tx *sql.Tx, secondUnit string) {
	t.Helper()
	// 先标记再补齐事实，延迟归属核验必须看到事务最终状态。
	seatWrite9(t, tx, seatMark9, 5, 71)
	seatWrite9(t, tx, `INSERT INTO hcm_per_seat
        (id,tenant_id,origin_book_id,revision_id,segment_no,quota_key,unit_key,occupancy_key,
        share_key,amount,state,segment_id,slice_no,valid_from,valid_until) VALUES
        ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15),
        ($16,$2,$3,$4,$5,$6,$17,$8,$9,$10,$11,$12,$18,$15,$19)`,
		72, 1, 1, 5, "S1", "Q1", "U1", "O1", "A", "1", "USED", 41, 1, "2028-02-01", "2028-02-08",
		73, secondUnit, 2, "2028-02-16")
}

// recordSeats9 记录逐行变更和完整的核准前后像。
func recordSeats9(t *testing.T, tx *sql.Tx, before string) {
	t.Helper()
	recordPlan9(t, tx, before, seatPlan9)
}

// recordPlan9 原件和新增两片同属一份命令、事件与核准依据。
func recordPlan9(t *testing.T, tx *sql.Tx, before, plan string) {
	t.Helper()
	seatWrite9(t, tx, `INSERT INTO hcm_per_evidence(tenant_id,book_id,revision_id,event_key,edition,basis,digest,
        member_id,binding_id,actor_key,command_id) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		1, 1, 5, "SEAT_REPLACE", 1, plan, seatDigest9, 1, 1, "U1", 1)
	// 旧行版本递进，新行从第一版起保留各自的后像引用。
	seatWrite9(t, tx, `INSERT INTO hcm_per_change(id,tenant_id,book_id,command_id,revision_id,object_kind,
        object_id,object_version,before_ref,after_ref,event_id) VALUES
        ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11),
        ($12,$2,$3,$4,$5,$6,$13,$14,NULL,$15,$11),
        ($16,$2,$3,$4,$5,$6,$17,$14,NULL,$18,$11)`,
		1, 1, 1, 1, 5, "SEAT", 71, 3, before, "SEAT:71:3", 1, 2, 72, 1, "SEAT:72:1", 3, 73, "SEAT:73:1")
}

// finishSeats9 最后写执行完成回执。
func finishSeats9(t *testing.T, tx *sql.Tx) {
	t.Helper()
	seatWrite9(t, tx, `UPDATE hcm_execution SET state=$1,version=version+1,finished_at=now(),
        receipt_key=$2,result_ref=$3 WHERE id=$4`, "APPLIED", "ACK5", "RESULT5", 5)
}

// rejectSeats9 区分未核准、未采用、错版本和冒用其他单位，失败后以同一主键重试。
func rejectSeats9(t *testing.T, db *sql.DB) {
	t.Helper()
	// 无清单或未列入清单的原行均不得放开排他。
	requirePER0004SQLState(t, execPER0004(t, db, seatMark9, 4, 71), "23514")
	requirePER0004SQLState(t, execPER0004(t, db, seatMark9, 5, 74), "23514")
	// 有完整切片而执行仍待处理，提交必须失败。
	expectCommitState(t, splitSeats9(t, db, "U1", "SEAT:71:2"), "23514")
	// 只有审计变更引用了过期前像。
	stale := splitSeats9(t, db, "U1", "SEAT:71:1")
	finishSeats9(t, stale)
	expectCommitState(t, stale, "23514")
	// 日期无缺口也不得换成清单外的单位。
	wrong := splitSeats9(t, db, "U2", "SEAT:71:2")
	finishSeats9(t, wrong)
	expectCommitState(t, wrong, "23514")
}

// applySeats9 仅准确两片能通过，原值与其他人的有效占用继续受保护。
func applySeats9(t *testing.T, db *sql.DB) {
	t.Helper()
	tx := splitSeats9(t, db, "U1", "SEAT:71:2")
	finishSeats9(t, tx)
	checkOK(t, tx.Commit())
	// 原行永留，不能回撤标记或用新片的排他范围再预占。
	requirePER0004SQLState(t, execPER0004(t, db, seatMark9, nil, 71), "23514")
	err := execPER0004(t, db, perInsertSeat, 77, 1, 1, 1, "S7", "Q1", "U1", "O7", "A", "1", "HELD", "2028-02-08", "2028-02-09")
	requirePER0004SQLState(t, err, "23P01")
	// 任职侧不能在切片成功之后解除有效归属。
	bad := seatTx9(t, db)
	seatWrite9(t, bad, `UPDATE hcm_per_segment SET share_key=$1 WHERE id=$2`, "other", 41)
	expectCommitState(t, bad, "23514")
	readSeats9(t, db)
}

// readSeats9 按原单和现用记录分别核对版本、状态、有效期与替代归属。
func readSeats9(t *testing.T, db *sql.DB) {
	t.Helper()
	const read = `SELECT count(*),
        count(*) FILTER (WHERE id=$1 AND revision_id=$2 AND version=$3 AND superseded_by=$4
          AND valid_from=$5 AND valid_until=$6 AND state=$7),
        count(*) FILTER (WHERE revision_id=$4 AND superseded_by IS NULL AND segment_id=$8 AND unit_key=$9
          AND ((slice_no=$10 AND valid_from=$5 AND valid_until=$11) OR (slice_no=$12 AND valid_from=$11 AND valid_until=$6))),
        count(*) FILTER (WHERE id=$13 AND state=$14 AND superseded_by IS NULL AND release_ref=$15) FROM hcm_per_seat`
	// 所有失败事务必须无残留。
	var total, original, current, released int
	checkOK(t, db.QueryRowContext(t.Context(), read, 71, 1, 3, 5, "2028-02-01", "2028-02-16", "USED",
		41, "U1", 1, "2028-02-08", 2, 74, "RELEASED", "R74").Scan(&total, &original, &current, &released))
	// 两个原行各留一条历史，只有两个新片在用。
	if total != 4 || original != 1 || current != 2 || released != 1 {
		t.Fatalf("席位回读异常，总数%d 原行%d 现用%d 释放%d", total, original, current, released)
	}
}
