// 实到、亲验、查验尝试和处置决定按原单保留连续事实。
package migrations

import (
	"database/sql"
	"strings"
	"testing"
)

// per0007ArrivalRows 报到日早于补录和亲验日，两条事实共用一次报到键。
const per0007ArrivalRows = `[
 {"id":1,"kind":"REPORT","fact_no":1,"prior_id":null,"member_id":31,"binding_id":31,"actor_key":"arrival-maker","command_id":11,"inspected_at":null},
 {"id":2,"kind":"INSPECT","fact_no":2,"prior_id":1,"member_id":32,"binding_id":32,"actor_key":"arrival-checker","command_id":12,"inspected_at":"2028-02-25T10:00:00+08:00"}
]`

// per0007ArrivalInsert 以绑定 JSON 写入全部报到事实字段。
const per0007ArrivalInsert = `INSERT INTO hcm_per_arrival
 (id,tenant_id,book_id,case_id,revision_id,prior_id,episode_key,fact_no,member_id,binding_id,
 actor_key,principal_key,command_id,kind,actual_day,inspected_at,proof_ref,basis_digest,lock_id,reason_ref,created_at)
 SELECT v.id,$2,$3,$4,$5,v.prior_id,$6,v.fact_no,v.member_id,v.binding_id,v.actor_key,$7,v.command_id,
 v.kind,$8,v.inspected_at,$9,$10,NULL,NULL,$11 FROM jsonb_to_recordset($1::jsonb)
 AS v(id bigint,kind text,fact_no bigint,prior_id bigint,member_id bigint,binding_id bigint,actor_key text,command_id bigint,inspected_at timestamptz)`

// per0007ArrivalCheckInsert 每次查验按键和版本追加，原执行与改动执行分别保存。
const per0007ArrivalCheckInsert = `INSERT INTO hcm_per_arrival_check
 (id,tenant_id,book_id,case_id,revision_id,arrival_id,inspection_id,try_key,change_revision_id,
 entry_exec_id,change_exec_id,edition,state,blocks,command_id)
 SELECT v.id,$2,$3,$4,$5,$6,v.inspection_id,$7,v.change_revision_id,$8,v.change_exec_id,
 v.edition,$9,v.blocks,v.command_id FROM jsonb_to_record($1::jsonb)
 AS v(id bigint,inspection_id bigint,change_revision_id bigint,change_exec_id bigint,edition bigint,blocks jsonb,command_id bigint)`

// per0007DecisionInsert 双人取消显式等待，经办和复核身份分别记录。
const per0007DecisionInsert = `INSERT INTO hcm_per_decision
 (id,tenant_id,book_id,revision_id,execution_id,kind,execution_version,instruction_generation,block_id,
 basis_digest,state,member_id,binding_id,actor_key,principal_key,command_id,reason_ref,check_member_id,
 check_binding_id,check_actor_key,check_principal_key,check_command_id,evidence_ref,decided_at)
 SELECT v.id,$2,$3,$4,$5,$6,$7,$8,NULL,$9,$10,31,31,'decision-maker',NULL,v.command_id,NULL,
 32,32,'decision-checker',NULL,v.command_id+100,'evidence-cancel',NULL
 FROM jsonb_to_record($1::jsonb) AS v(id bigint,command_id bigint)`

// per0007IndexExpectations 锁定三表显式唯一键、反查列序和等待谓词。
const per0007IndexExpectations = `[
 {"name":"ux_per_arrival_command","columns":"%(tenant_id, book_id, command_id, kind, case_id)%","unique":true,"waiting":false},
 {"name":"ix_per_arrival_case","columns":"%(tenant_id, book_id, case_id, id)%","unique":false,"waiting":false},
 {"name":"ux_per_arrival_check_try","columns":"%(tenant_id, book_id, try_key, edition)%","unique":true,"waiting":false},
 {"name":"ix_per_arrival_check_case","columns":"%(tenant_id, book_id, case_id, arrival_id, id)%","unique":false,"waiting":false},
 {"name":"ux_per_decision_wait","columns":"%(tenant_id, book_id, revision_id, kind)%","unique":true,"waiting":true},
 {"name":"ux_per_decision_command","columns":"%(tenant_id, book_id, command_id, revision_id, kind)%","unique":true,"waiting":false},
 {"name":"ix_per_decision_execution","columns":"%(tenant_id, book_id, execution_id, execution_version, kind)%","unique":false,"waiting":false}
]`

// TestPER0007ArrivalCheck 在真实 PostgreSQL 中验证跨日报到、版本查验和双人取消。
func TestPER0007ArrivalCheck(t *testing.T) {
	db := orgDB(t)
	seedPER0007ArrivalChain(t, db)
	requirePER0007ArrivalFacts(t, db)
	requirePER0007CheckVersions(t, db)
	requirePER0007DecisionWaiting(t, db)
	requirePER0007ArrivalIndexes(t, db)
}

// seedPER0007ArrivalChain 建立同单原执行、改期执行和两条跨日报到事实。
func seedPER0007ArrivalChain(t *testing.T, db *sql.DB) {
	t.Helper()
	seedPERRevisions(t, db)
	seedPER0007Commands(t, db)
	checkOK(t, execPER0004(t, db, `INSERT INTO hcm_revision
 (id,tenant_id,book_id,case_id,revision_no,owner_member_id,owner_binding_id,form_key,form_version,payload,previous_id)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, 4, 1, 1, 1, 2, 1, 1, "entry", "v2", `{}`, 1))
	seedPER0007Executions(t, db)
	checkOK(t, execPER0004(t, db, per0007ArrivalInsert, per0007ArrivalRows, 1, 1, 1, 1,
		"EPISODE-7", "principal-a", "2028-02-24", "proof-arrival", strings.Repeat("a", 64), "2028-02-25T09:00:00+08:00"))
}

// seedPER0007Commands 为报到、亲验、查验及两个取消命令保留独立受理号。
func seedPER0007Commands(t *testing.T, db *sql.DB) {
	t.Helper()
	checkOK(t, execPER0004(t, db, `INSERT INTO hcm_command
 (id,tenant_id,book_id,actor_key,action_code,object_key,request_key,request_digest,trace_id,outcome,result_ref)
 SELECT v.id,$2,$3,v.actor_key,'PER_ARRIVAL','case-1','request-'||v.id,$4,'trace-'||v.id,'COMPLETED','result-'||v.id
 FROM jsonb_to_recordset($1::jsonb) AS v(id bigint,actor_key text)`,
		`[{"id":11,"actor_key":"a"},{"id":12,"actor_key":"b"},{"id":13,"actor_key":"c"},{"id":14,"actor_key":"d"},{"id":15,"actor_key":"e"},{"id":16,"actor_key":"f"}]`,
		1, 1, strings.Repeat("b", 64)))
}

// seedPER0007Executions 原入职和改期分别绑定各自修订及执行号。
func seedPER0007Executions(t *testing.T, db *sql.DB) {
	t.Helper()
	checkOK(t, execPER0004(t, db, `INSERT INTO hcm_execution
 (id,tenant_id,book_id,revision_id,initiator_binding_id,executor_key,due_at,owner_member_id,handler_code,input_digest,instruction_key,effect_key)
 SELECT v.id,$2,$3,v.revision_id,$4,v.executor_key,'2028-02-26T00:00:00Z',$4,'PER_ENTRY',$5,
 'instruction-'||v.id,'effect-'||v.id FROM jsonb_to_recordset($1::jsonb) AS v(id bigint,revision_id bigint,executor_key text)`,
		`[{"id":1,"revision_id":1,"executor_key":"entry"},{"id":2,"revision_id":4,"executor_key":"change"}]`,
		1, 1, 1, strings.Repeat("c", 64)))
}

// requirePER0007ArrivalFacts 核对实际报到日、补录日及次日亲验没有混用。
func requirePER0007ArrivalFacts(t *testing.T, db *sql.DB) {
	t.Helper()
	var ok bool
	err := db.QueryRowContext(t.Context(), `SELECT
 count(*) FILTER (WHERE kind='REPORT' AND actual_day=$1 AND inspected_at IS NULL AND created_at=$2
 AND episode_key=$3 AND fact_no=1 AND actor_key='arrival-maker' AND command_id=11 AND proof_ref=$4 AND basis_digest=$5)=1
 AND count(*) FILTER (WHERE kind='INSPECT' AND actual_day=$1 AND inspected_at=$6
 AND prior_id=1 AND fact_no=2 AND actor_key='arrival-checker' AND command_id=12)=1
 FROM hcm_per_arrival WHERE tenant_id=$7 AND book_id=$8`, "2028-02-24", "2028-02-25T09:00:00+08:00",
		"EPISODE-7", "proof-arrival", strings.Repeat("a", 64), "2028-02-25T10:00:00+08:00", 1, 1).Scan(&ok)
	checkOK(t, err)
	// 任一日期、来源或经办字段不符都拒绝通过。
	if !ok {
		t.Fatal("实际报到、补录和亲验事实不符")
	}
}

// requirePER0007CheckVersions 同一查验可按版追加，同版重复必须拒绝。
func requirePER0007CheckVersions(t *testing.T, db *sql.DB) {
	t.Helper()
	writePER0007Check(t, db, `{"id":11,"inspection_id":501,"change_revision_id":null,"change_exec_id":null,"edition":1,"blocks":[],"command_id":13}`)
	writePER0007Check(t, db, `{"id":12,"inspection_id":502,"change_revision_id":4,"change_exec_id":2,"edition":2,"blocks":[{"code":"DAY"}],"command_id":14}`)
	err := execPER0004(t, db, per0007ArrivalCheckInsert, `{"id":13,"inspection_id":503,"change_revision_id":4,"change_exec_id":2,"edition":2,"blocks":[],"command_id":15}`,
		1, 1, 1, 1, 1, "TRY-7", 1, "WAITING")
	requirePER0004SQLState(t, err, "23505")
	requirePER0007CheckReadback(t, db)
}

// writePER0007Check 用同一绑定语句写入一版合成查验。
func writePER0007Check(t *testing.T, db *sql.DB, row string) {
	t.Helper()
	checkOK(t, execPER0004(t, db, per0007ArrivalCheckInsert, row, 1, 1, 1, 1, 1, "TRY-7", 1, "WAITING"))
}

// requirePER0007CheckReadback 回读两个版本及各自不同的原执行和改动执行。
func requirePER0007CheckReadback(t *testing.T, db *sql.DB) {
	t.Helper()
	var ok bool
	err := db.QueryRowContext(t.Context(), `SELECT count(*)=2
 AND count(*) FILTER (WHERE edition=1 AND inspection_id=501 AND entry_exec_id=1 AND change_exec_id IS NULL AND state='WAITING')=1
 AND count(*) FILTER (WHERE edition=2 AND inspection_id=502 AND entry_exec_id=1 AND change_revision_id=4
 AND change_exec_id=2 AND blocks=$1::jsonb AND command_id=14)=1
 FROM hcm_per_arrival_check WHERE tenant_id=$2 AND try_key=$3`, `[{"code":"DAY"}]`, 1, "TRY-7").Scan(&ok)
	checkOK(t, err)
	if !ok {
		t.Fatal("查验版本、亲验号或原执行与改动执行不符")
	}
}

// requirePER0007DecisionWaiting 同类待核取消唯一，完成后才允许下一项待核。
func requirePER0007DecisionWaiting(t *testing.T, db *sql.DB) {
	t.Helper()
	writePER0007Decision(t, db, `{"id":21,"command_id":14}`)
	err := execPER0004(t, db, per0007DecisionInsert, `{"id":22,"command_id":15}`,
		1, 1, 1, 1, "CANCEL", 1, 1, strings.Repeat("d", 64), "WAITING")
	requirePER0004SQLState(t, err, "23505")
	checkOK(t, execPER0004(t, db, `UPDATE hcm_per_decision SET state=$1,decided_at=$2 WHERE id=$3`, "COMPLETED", "2028-02-25T11:00:00+08:00", 21))
	writePER0007Decision(t, db, `{"id":23,"command_id":16}`)
	requirePER0007DecisionReadback(t, db)
}

// writePER0007Decision 每次处置都显式绑定 WAITING。
func writePER0007Decision(t *testing.T, db *sql.DB, row string) {
	t.Helper()
	checkOK(t, execPER0004(t, db, per0007DecisionInsert, row, 1, 1, 1, 1, "CANCEL", 1, 1, strings.Repeat("d", 64), "WAITING"))
}

// requirePER0007DecisionReadback 保留已完成前件及当前唯一待核双人身份。
func requirePER0007DecisionReadback(t *testing.T, db *sql.DB) {
	t.Helper()
	var ok bool
	err := db.QueryRowContext(t.Context(), `SELECT count(*)=2
 AND count(*) FILTER (WHERE state='COMPLETED' AND decided_at IS NOT NULL)=1
 AND count(*) FILTER (WHERE state='WAITING' AND decided_at IS NULL AND member_id=31 AND check_member_id=32
 AND actor_key='decision-maker' AND check_actor_key='decision-checker' AND actor_key<>check_actor_key
 AND execution_id=1 AND execution_version=1 AND instruction_generation=1)=1
 FROM hcm_per_decision WHERE tenant_id=$1 AND revision_id=$2 AND kind=$3`, 1, 1, "CANCEL").Scan(&ok)
	checkOK(t, err)
	if !ok {
		t.Fatal("双人取消前件、待核唯一或执行版本不符")
	}
}

// requirePER0007ArrivalIndexes 逐项核对索引名称、列序、唯一性及等待谓词。
func requirePER0007ArrivalIndexes(t *testing.T, db *sql.DB) {
	t.Helper()
	var missing int
	err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM jsonb_to_recordset($1::jsonb)
 AS e(name text,columns text,"unique" bool,waiting bool)
 LEFT JOIN pg_indexes i ON i.schemaname=current_schema() AND i.indexname=e.name
 WHERE i.indexname IS NULL OR i.indexdef NOT LIKE e.columns
 OR (i.indexdef LIKE 'CREATE UNIQUE INDEX%')<>e."unique"
 OR (e.waiting AND i.indexdef NOT LIKE '%WAITING%')`, per0007IndexExpectations).Scan(&missing)
	checkOK(t, err)
	if missing != 0 {
		t.Fatalf("报到、查验或决定的显式索引不符 %d 项", missing)
	}
}
