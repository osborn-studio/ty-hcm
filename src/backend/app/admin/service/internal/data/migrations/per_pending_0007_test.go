// 原确认可以保留，企业内待确认的当前项只能有一条。
package migrations

import "testing"

// TestPER0007PendingExit 核对决定与实际关闭时刻分离，防止先排斥历史或漏拦待确认。
func TestPER0007PendingExit(t *testing.T) {
	db := perAccessDB(t)
	per0007SeedChain(t, db)
	checkOK(t, execPER0004(t, db, per0007ExitWrite, 101, 1, 1, nil, "2028-02-20", "CONFIRMED", nil, 1, nil))
	checkOK(t, execPER0004(t, db, per0007ExitWrite, 102, 7, 7, 101, "2028-02-25", "PENDING", nil, 2, "cut2"))
	requirePER0004SQLState(t, execPER0004(t, db, per0007ExitWrite, 103, 9, 9, 102, "2028-02-26", "PENDING", nil, 3, "cut3"), "23505")
	var intact bool
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT count(*)=2 AND count(*) FILTER(WHERE state=$1)=1
 AND count(*) FILTER(WHERE state=$2 AND prior_id=$3)=1 FROM hcm_per_exit_current WHERE closed_at IS NULL`,
		"CONFIRMED", "PENDING", 101).Scan(&intact))
	// 失败事务不得改变前件与已确认版本。
	if !intact {
		t.Fatal("确认前件或待确认项不唯一")
	}
}
