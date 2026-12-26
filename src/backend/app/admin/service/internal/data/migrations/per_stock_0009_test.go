// 在未保护的三列兼容库中预填新字段，切换不得把它们视作已核事实。
package migrations

import "testing"

// TestPER0009ForgedPolicy 即使伪造完整的双人字段也不能代替受保护的核准过程。
func TestPER0009ForgedPolicy(t *testing.T) {
	t.Run("缺复核", func(t *testing.T) { forgedPolicy9(t, false) })
	t.Run("预填双人", func(t *testing.T) { forgedPolicy9(t, true) })
}

// forgedPolicy9 在安装前使用原入口登记终态，核对切换失败后的旧账和三列键。
func forgedPolicy9(t *testing.T, complete bool) {
	t.Helper()
	db := orgDB(t)
	preparePER0009(t, db)
	insertPER0009(t, db, perPolicy0009{id: 21, key: "forged", from: "2028-01-01", state: "CONFIRMED"})
	// 旧函数不监听这些列，字段齐全也无法证明曾经执行核准。
	if complete {
		const fill = `UPDATE hcm_per_policy SET checker_binding_id=$1,decision_at=$2,version=$3 WHERE id=$4`
		checkOK(t, execPER0004(t, db, fill, 2, "2028-01-03", 2, 21))
	}
	checkGuardRollback9(t, db, "23514", "ck_per_legacy_policy")
}

// TestPER0009PrefilledSeat 兼容库没有切片保护，预先拼齐编号和回执也不能隐藏原占用。
func TestPER0009PrefilledSeat(t *testing.T) {
	db := perTimeline(t)
	seedPERAudit(t, db)
	seed0004Memberships(t, db)
	seedSeats9(t, db)
	perApproveBasis(t, db)
	approveSeats9(t, db)
	// 在旧键下用两笔无关预占冒充已批准的两片，编号和命令前后像均对得上。
	tx := seatTx9(t, db)
	seatWrite9(t, tx, seatMark9, 5, 71)
	seatWrite9(t, tx, perInsertSeat, 72, 1, 1, 5, "S3", "Q1", "U2", "O3", "A", "1", "HELD", "2028-02-01", "2028-02-08")
	seatWrite9(t, tx, perInsertSeat, 73, 1, 1, 5, "S4", "Q1", "U2", "O4", "A", "1", "HELD", "2028-02-08", "2028-02-16")
	recordSeats9(t, tx, "SEAT:71:2")
	finishSeats9(t, tx)
	checkOK(t, tx.Commit())
	checkGuardRollback9(t, db, "23514", "ck_per_legacy_seat")
}

// TestPER0009OverlappingStock 原单和更正单各预占一个不同单位，段号相同且重叠一天。
func TestPER0009OverlappingStock(t *testing.T) {
	db := perTimeline(t)
	perApproveBasis(t, db)
	// 旧三列键允许不同修订并存，安装排他时必须整体回滚。
	checkOK(t, execPER0004(t, db, perInsertSeat, 71, 1, 1, 1, "S1", "Q1", "U1", "O1", "A", "1", "HELD", "2028-02-01", "2028-02-16"))
	checkOK(t, execPER0004(t, db, perInsertSeat, 72, 1, 1, 4, "S1", "Q1", "U2", "O1", "A", "1", "HELD", "2028-02-15", "2028-02-18"))
	checkGuardRollback9(t, db, "23P01", "ex_per_seat_segment")
}

// TestPER0009UnlistedStock 切换前已挂在替代修订下的清单外预占，不能因原件尚未标记而漏查。
func TestPER0009UnlistedStock(t *testing.T) {
	db := perTimeline(t)
	seedSeats9(t, db)
	perApproveBasis(t, db)
	approveSeats9(t, db)
	// 预占与既有单位和段号均不重叠，单独验证核准范围。
	checkOK(t, execPER0004(t, db, perInsertSeat, 75, 1, 1, 5, "S3", "Q1", "U2", "O3", "A", "1", "HELD", "2028-02-15", "2028-02-16"))
	checkGuardRollback9(t, db, "23514", "ck_per_seat_manifest")
}
