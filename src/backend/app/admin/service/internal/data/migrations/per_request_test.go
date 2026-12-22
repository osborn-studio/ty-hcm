// PER_ 请求号在同一企业、账套、身份和动作内唯一，换对象重试不得再次受理。
package migrations

import (
	"database/sql"
	"testing"
)

// perCommandInsert 是带账套的合成受理，沿用既有 hcm_command 的必填列。
const perCommandInsert = `INSERT INTO hcm_command(id,tenant_id,book_id,actor_key,action_code,object_key,
 request_key,request_digest,trace_id,outcome,result_ref) VALUES `

// perRequestTail 是请求号及其后各列的固定合成值：请求号 REQ、64 位摘要、链路号、结果和回执。
const perRequestTail = `,'REQ',repeat('a',64),'trace','COMPLETED','ref')`

// TestPEREffectStoreRequest 同企业同账套同身份同动作同请求号换对象必须冲突，其他账套及非 PER_ 动作保持原行为。
func TestPEREffectStoreRequest(t *testing.T) {
	db := perRevisionDB(t)
	// 账套 1 首次受理：身份 U1、动作 PER_ENTRY、请求号 REQ、对象 A。
	mustExec(t, db, perCommandInsert+"(1,1,1,'U1','PER_ENTRY','A'"+perRequestTail)
	// 同账套同身份同动作同请求号换成对象 B 重试，必须命中请求唯一约束。
	expectState(t, db, perCommandInsert+"(2,1,1,'U1','PER_ENTRY','B'"+perRequestTail, "23505")
	// 同企业另一账套 2 有独立的请求号空间，同一请求可以受理。
	mustExec(t, db, perCommandInsert+"(3,1,2,'U1','PER_ENTRY','B'"+perRequestTail)
	// 既有组织命令保持原行为，同请求号换对象仍可受理。
	mustExec(t, db, perCommandInsert+"(4,1,1,'U1','ORG_EDIT','A'"+perRequestTail)
	mustExec(t, db, perCommandInsert+"(5,1,1,'U1','ORG_EDIT','B'"+perRequestTail)
	// 前四字符不是 PER_ 的动作不在限制范围，同请求号换对象同样可用。
	mustExec(t, db, perCommandInsert+"(6,1,1,'U1','PERXENTRY','A'"+perRequestTail)
	mustExec(t, db, perCommandInsert+"(7,1,1,'U1','PERXENTRY','B'"+perRequestTail)
	checkPERRequestRows(t, db)
}

// checkPERRequestRows 回读该身份在请求号 REQ 下的受理行数，被拒的重试不得留下记录。
func checkPERRequestRows(t *testing.T, db *sql.DB) {
	t.Helper()
	var total int
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT count(*) FROM hcm_command
	 WHERE tenant_id=$1 AND actor_key=$2 AND request_key=$3`, 1, "U1", "REQ").Scan(&total))
	// 首次受理和另一账套各一条，两类不受限动作各两条，共六条。
	if total != 6 {
		t.Fatalf("受理行数=%d，期望 6", total)
	}
}
