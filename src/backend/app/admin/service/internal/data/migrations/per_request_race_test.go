// PER_ 命令在企业、账套、身份和动作内并发互斥，更换对象也不能重复受理。
package migrations

import (
	"database/sql"
	"testing"
)

// TestPEREffectStoreRequestRace 两个合法命令并发使用同一请求号，仅一条受理成功。
func TestPEREffectStoreRequestRace(t *testing.T) {
	db := perRevisionDB(t)
	const insert = perCommandInsert + `($1,1,1,'U1','PER_ENTRY',$2` + perRequestTail
	// 主键和目标对象独立，相同请求号必须由人事部分唯一索引拦截。
	checkPERUniqueRace(t, db, "ux_hcm_per_request", [2]perRaceWrite{
		{insert, []any{201, "A"}},
		{insert, []any{202, "B"}},
	})
	checkPERRequestRaceRows(t, db)
}

// checkPERRequestRaceRows 回读该身份请求号 REQ 下的 PER_ENTRY 受理仅有一条，败者没有残留。
func checkPERRequestRaceRows(t *testing.T, db *sql.DB) {
	t.Helper()
	var total int
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT count(*) FROM hcm_command
	 WHERE tenant_id=$1 AND book_id=$2 AND actor_key=$3 AND action_code=$4 AND request_key=$5`,
		1, 1, "U1", "PER_ENTRY", "REQ").Scan(&total))
	// 唯一索引各键列完全相同，只能留下胜者的一条。
	if total != 1 {
		t.Fatalf("回读受理共 %d 条，期望 1 条", total)
	}
}
