// 无日明细同一版本和同一更正凭据都只能写一次。
package migrations

import "testing"

// TestPER0007NullDate 同一企业不因账套、空日期或另起版本重办同一更正。
func TestPER0007NullDate(t *testing.T) {
	db := perTimeline(t)
	checkOK(t, execPER0004(t, db, followup7, dayItem7(71, nil, 1, nil)...))
	other := dayItem7(72, nil, 1, nil)
	other[2] = 2
	requirePER0004SQLState(t, execPER0004(t, db, followup7, other...), "23505")
	checkOK(t, execPER0004(t, db, followup7, dayItem7(73, nil, 2, "correction")...))
	requirePER0004SQLState(t, execPER0004(t, db, followup7, dayItem7(74, nil, 3, "correction")...), "23505")
	// 不同当地日是不同明细，同日不能靠另一次请求绕过。
	day := "2028-02-24"
	checkOK(t, execPER0004(t, db, followup7, dayItem7(75, day, 2, "correction")...))
	requirePER0004SQLState(t, execPER0004(t, db, followup7, dayItem7(76, day, 3, "correction")...), "23505")
}
