// 事项与投递使用企业稳定键，无日事项仍要防重。
package migrations

import (
	"database/sql"
	"testing"
)

// followup7 用同一来源比较有日与无日两种稳定键。
const followup7 = `INSERT INTO hcm_per_followup(id,tenant_id,book_id,case_id,revision_id,episode_key,
 company_key,subject_key,from_day,edition,routing,origin_line_key,correction_key,arrival_id,employment_id,
 kind,item_key,owner_member,proof_ref,prior_id,status,handoff_id)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22)`

// dayItem7 同一明细可经人工版本再到工作投递。
func dayItem7(id int, day any, edition int, proof any) []any {
	return []any{id, 1, 1, 1, 1, "episode", "company", "subject", day, edition, "MANUAL", "source", proof,
		nil, 31, "ATTENDANCE", "attendance", 1, "proof", nil, "PENDING", nil}
}

// delivery7 同一业务指令重试沿用原号。
const delivery7 = `INSERT INTO hcm_per_delivery(id,tenant_id,book_id,revision_id,command_id,instruction_key,followup_id,
 receipt_key,kind,target_ref,payload_digest,state,next_at)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,repeat($11::text,64),$12,now())`

// deliveryRow7 回执按目标逐项去重。
func deliveryRow7(id int, key string, item any, receipt any) []any {
	return []any{id, 1, 1, 1, 1, key, item, receipt, "HANDOFF", "destination", "a", "PENDING"}
}

// TestPER0007ActionKeys 用次日、无日以及同一事项另版核对企业键。
func TestPER0007ActionKeys(t *testing.T) {
	db := perTimeline(t)
	checkOK(t, execPER0004(t, db, followup7, dayItem7(71, nil, 1, nil)...))
	checkOK(t, execPER0004(t, db, followup7, dayItem7(72, "2028-02-24", 1, nil)...))
	// 另账同企业不能重复开同一天的同一事项。
	other := dayItem7(73, "2028-02-24", 1, nil)
	other[2] = 2
	requirePER0004SQLState(t, execPER0004(t, db, followup7, other...), "23505")
	checkOK(t, execPER0004(t, db, followup7, dayItem7(74, "2028-02-25", 1, nil)...))
	checkDelivery7(t, db)
}

// checkDelivery7 逐一冲突指令、事项、目标回执三组键。
func checkDelivery7(t *testing.T, db *sql.DB) {
	checkOK(t, execPER0004(t, db, delivery7, deliveryRow7(81, "PF7.71", 71, "ack")...))
	requirePER0004SQLState(t, execPER0004(t, db, delivery7, deliveryRow7(82, "PF7.71", 72, nil)...), "23505")
	requirePER0004SQLState(t, execPER0004(t, db, delivery7, deliveryRow7(83, "PF7.72", 71, nil)...), "23505")
	requirePER0004SQLState(t, execPER0004(t, db, delivery7, deliveryRow7(84, "PF7.72", 72, "ack")...), "23505")
	checkOK(t, execPER0004(t, db, delivery7, deliveryRow7(85, "PF7.72", 72, nil)...))
	var n int
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT count(*) FROM hcm_per_delivery WHERE attempt=$1`, 0).Scan(&n))
	// 初始尝试数为零，失败行不能落库。
	if n != 2 {
		t.Fatal("指令唯一性或初始尝试数不符")
	}
}
