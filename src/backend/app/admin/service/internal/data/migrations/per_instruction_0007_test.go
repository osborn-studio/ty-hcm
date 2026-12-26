// 指令代次、访问授权来源和离职截止沿同一任职连成一条业务链，在真实 PostgreSQL 中核对唯一未封、封旧续代与截止换代。
package migrations

import (
	"database/sql"
	"testing"
)

// per0007Digest 合成输入摘要，固定 64 字符，不代表任何真实内容。
const per0007Digest = "0000000000000000000000000000000000000000000000000000000000000001"

// per0007Basis 合成依据摘要，与输入摘要不同，用于区分原批准和改期依据。
const per0007Basis = "0000000000000000000000000000000000000000000000000000000000000002"

// per0007RevisionWrite 改期和截止变更各自在同根原单上追加修订，供改动执行和截止换代引用。
const per0007RevisionWrite = `INSERT INTO hcm_revision
 (id,tenant_id,book_id,case_id,revision_no,previous_id,owner_member_id,owner_binding_id,form_key,form_version,payload)
 VALUES($1,1,1,1,$2,$3,1,1,'entry','v1','{}')`

// per0007ExecutionWrite 原执行和改期执行各占一个修订，处理方固定为人事入口。
const per0007ExecutionWrite = `INSERT INTO hcm_execution
 (id,tenant_id,book_id,revision_id,initiator_binding_id,executor_key,due_at,owner_member_id,handler_code,
 input_digest,instruction_key,effect_key) VALUES($1,1,1,$2,1,'worker',$3,1,'PER_ENTRY',$4,$5,$6)`

// per0007AccessLinkWrite 工作型授权先登记雇佣授权关联，授权依据再引用这条链接。
const per0007AccessLinkWrite = `INSERT INTO hcm_per_access_link
 (id,tenant_id,book_id,employment_id,kind,grant_row_id,command_id,proof_ref) VALUES($1,1,1,31,'ASSIGNMENT',$2,1,$3)`

// per0007SeedChain 在三类授权夹具之上追加修订、执行和雇佣授权关联，原授权行取账套一已有的真实合成行。
func per0007SeedChain(t *testing.T, db *sql.DB) {
	t.Helper()
	// 两个修订同属原单，版本号依次递增。
	checkOK(t, execPER0004(t, db, per0007RevisionWrite, 7, 2, 1))
	checkOK(t, execPER0004(t, db, per0007RevisionWrite, 9, 3, 7))
	// 原执行 7 对应首版修订，改期执行 8 对应改期修订 7。
	checkOK(t, execPER0004(t, db, per0007ExecutionWrite, 7, 1, "2028-02-25 09:00:00+00", per0007Digest, "PF7-original-7", "PF7-effect-7"))
	checkOK(t, execPER0004(t, db, per0007ExecutionWrite, 8, 7, "2028-03-01 09:00:00+00", per0007Digest, "PF7-amend-8", "PF7-effect-8"))
	// 授权关联指向同账套已有的角色分配原行 1。
	checkOK(t, execPER0004(t, db, per0007AccessLinkWrite, 81, 1, "PF7-grant-1"))
}

// per0007InstructionWrite 批准时为执行立一代指令，未封代次沿用所属地有效日。
const per0007InstructionWrite = `INSERT INTO hcm_per_instruction
 (id,tenant_id,book_id,execution_id,generation,amend_id,effective_day,due_at,inspection_id,
 input_digest,basis_digest,current_block_id,sealed_at) VALUES($1,1,1,$2,$3,$4,$5,$6,NULL,$7,$8,NULL,NULL)`

// per0007InstructionSeal 只在同根改期落实后封存旧代，旧日和旧尝试不再驱动执行。
const per0007InstructionSeal = `UPDATE hcm_per_instruction SET sealed_at=$1
 WHERE tenant_id=1 AND book_id=1 AND id=$2 AND sealed_at IS NULL`

// per0007WriteInstructions 同一执行仅一条未封，首代封存后下一代才承接改期执行。
func per0007WriteInstructions(t *testing.T, db *sql.DB) {
	t.Helper()
	// 首代即原指令，不带改动执行。
	checkOK(t, execPER0004(t, db, per0007InstructionWrite, 71, 7, 1, nil, "2028-02-25", "2028-02-25 09:00:00+00", per0007Digest, per0007Basis))
	// 同一执行同一代次只能有一条。
	requirePER0004SQLState(t, execPER0004(t, db, per0007InstructionWrite, 73, 7, 1, nil, "2028-02-25", "2028-02-26 09:00:00+00", per0007Digest, per0007Basis), "23505")
	// 首代未封时不得另立未封代次。
	requirePER0004SQLState(t, execPER0004(t, db, per0007InstructionWrite, 73, 7, 2, nil, "2028-03-01", "2028-03-01 09:00:00+00", per0007Digest, per0007Basis), "23505")
	// 封旧之后新立下一代，原执行不变，改动执行单独记在 amend_id。
	checkOK(t, execPER0004(t, db, per0007InstructionSeal, "2028-02-24 09:00:00+00", 71))
	checkOK(t, execPER0004(t, db, per0007InstructionWrite, 72, 7, 2, 8, "2028-03-01", "2028-03-01 09:00:00+00", per0007Digest, per0007Basis))
	requirePER0004SQLState(t, execPER0004(t, db, per0007InstructionWrite, 73, 7, 3, 8, "2028-03-05", "2028-03-05 09:00:00+00", per0007Digest, per0007Basis), "23505")
}

// per0007InstructionState 原指令封存后保留原到期时刻，下一代承接改期执行，同一执行仅一条未封。
const per0007InstructionState = `SELECT
 (SELECT count(*) FROM hcm_per_instruction WHERE tenant_id=1 AND execution_id=7 AND sealed_at IS NULL),
 (SELECT generation::text FROM hcm_per_instruction WHERE tenant_id=1 AND execution_id=7 AND sealed_at IS NULL),
 (SELECT amend_id::text FROM hcm_per_instruction WHERE tenant_id=1 AND execution_id=7 AND sealed_at IS NULL),
 (SELECT (sealed_at IS NOT NULL)::text FROM hcm_per_instruction WHERE tenant_id=1 AND id=71),
 (SELECT (amend_id IS NULL AND due_at='2028-02-25 09:00:00+00'::timestamptz)::text
  FROM hcm_per_instruction WHERE tenant_id=1 AND id=71),
 (SELECT count(*) FROM hcm_per_instruction WHERE tenant_id=1 AND execution_id=7)`

// per0007VerifyInstructions 未封只剩第二代，首代已封且不带改期执行。
func per0007VerifyInstructions(t *testing.T, db *sql.DB) {
	t.Helper()
	var open, total int
	var generation, amend, sealed, original sql.NullString
	checkOK(t, db.QueryRowContext(t.Context(), per0007InstructionState).Scan(
		&open, &generation, &amend, &sealed, &original, &total))
	// 任一偏差说明封旧续代没有按执行分开原指令和改动执行。
	if open != 1 || total != 2 || generation.String != "2" || amend.String != "8" ||
		sealed.String != "true" || original.String != "true" {
		t.Fatalf("指令代次 未封=%d 总数=%d 未封代次=%s 改动执行=%s 首代已封=%s 首代原值=%s",
			open, total, generation.String, amend.String, sealed.String, original.String)
	}
}

// per0007GrantWrite 授权依据在原授权账套记载来源、绑定、授权链接和有效区间。
const per0007GrantWrite = `INSERT INTO hcm_per_grant_basis
 (id,tenant_id,book_id,kind,grant_row_id,source_key,binding_id,access_link_id,proof_ref,start_at,end_at,state)
 VALUES($1,1,1,$2,$3,$4,$5,$6,$7,$8,NULL,$9)`

// per0007WriteGrants 工作型来源引用授权链接，独立来源不带链接，同一授权同一开始时刻只记一条。
func per0007WriteGrants(t *testing.T, db *sql.DB) {
	t.Helper()
	// 工作型来源绑定本人身份，引用角色分配原行 1 的雇佣授权关联。
	checkOK(t, execPER0004(t, db, per0007GrantWrite, 91, "WORK", 1, "ASSIGNMENT", 1, 81, "PF7-grant-1", "2028-02-01 09:00:00+00", "WORK"))
	// 同一原授权、来源键和开始时刻不得重复登记。
	requirePER0004SQLState(t, execPER0004(t, db, per0007GrantWrite, 92, "WORK", 1, "ASSIGNMENT", 1, 81, "PF7-grant-1", "2028-02-01 09:00:00+00", "WORK"), "23505")
	// 独立来源指向直授原行 1 并正面证明，不造工作链接。
	checkOK(t, execPER0004(t, db, per0007GrantWrite, 92, "INDEPENDENT", 1, "DIRECT_GRANT", 1, nil, "PF7-independent-1", "2028-02-01 09:00:00+00", "INDEPENDENT"))
	// 授权依据必须落到已核实的绑定，其余引用保持真实且不触发唯一。
	requirePER0004SQLState(t, execPER0004(t, db, per0007GrantWrite, 93, "WORK", 1, "ASSIGNMENT", nil, 81, "PF7-grant-1", "2028-02-02 09:00:00+00", "WORK"), "23502")
}

// per0007ExitWrite 审批通过即为雇佣立一条截止，未关闭行按企业唯一，换代时前件留在本表。
const per0007ExitWrite = `INSERT INTO hcm_per_exit_current
 (id,tenant_id,book_id,employment_id,revision_id,approval_id,prior_id,last_day,submit_binding_id,
 cut_at,state,closed_at,cutoff_epoch,cut_key)
 VALUES($1,1,1,31,$2,$3,$4,$5,1,NULL,$6,$7,$8,$9)`

// per0007ExitClose 截止日变更获批后先关闭前件，历次截止日保留。
const per0007ExitClose = `UPDATE hcm_per_exit_current SET state='SUPERSEDED',closed_at=$1
 WHERE tenant_id=1 AND id=$2 AND closed_at IS NULL`

// per0007WriteExit 同一雇佣只能有一条待确认截止，关闭前件后新截止升代并引用前件。
func per0007WriteExit(t *testing.T, db *sql.DB) {
	t.Helper()
	// 首条截止待确认且未关闭，截止代次为 1。
	checkOK(t, execPER0004(t, db, per0007ExitWrite, 101, 1, 1, nil, "2028-02-20", "PENDING", nil, 1, nil))
	// 前件未关闭时不得再立截止，即使修订和截止日不同。
	requirePER0004SQLState(t, execPER0004(t, db, per0007ExitWrite, 102, 9, 9, nil, "2028-02-25", "PENDING", nil, 1, nil), "23505")
	// 关闭前件后，新截止按新的批准修订升代并指回前件。
	checkOK(t, execPER0004(t, db, per0007ExitClose, "2028-02-10 09:00:00+00", 101))
	checkOK(t, execPER0004(t, db, per0007ExitWrite, 102, 9, 9, 101, "2028-02-25", "PENDING", nil, 2, "PF7-cut-2"))
}

// per0007ExitState 同一雇佣仅一条未关闭截止，前件保留原截止日和关闭时刻。
const per0007ExitState = `SELECT
 (SELECT count(*) FROM hcm_per_exit_current WHERE tenant_id=1 AND employment_id=31 AND closed_at IS NULL),
 (SELECT id::text||':'||cutoff_epoch::text||':'||prior_id::text||':'||last_day::text FROM hcm_per_exit_current
  WHERE tenant_id=1 AND employment_id=31 AND closed_at IS NULL),
 (SELECT (closed_at IS NOT NULL)::text||':'||last_day::text||':'||state FROM hcm_per_exit_current WHERE tenant_id=1 AND id=101),
 (SELECT count(*) FROM hcm_per_exit_current WHERE tenant_id=1 AND employment_id=31)`

// per0007VerifyExit 未关闭截止升到第二代并指回前件，前件的原截止日留在历史。
func per0007VerifyExit(t *testing.T, db *sql.DB) {
	t.Helper()
	var open, total int
	var current, prior sql.NullString
	checkOK(t, db.QueryRowContext(t.Context(), per0007ExitState).Scan(&open, &current, &prior, &total))
	// 未关闭只剩新截止，前件已关闭且保留原截止日。
	if open != 1 || total != 2 || current.String != "102:2:101:2028-02-25" || prior.String != "true:2028-02-20:SUPERSEDED" {
		t.Fatalf("离职截止 未关闭=%d 总数=%d 现行=%s 前件=%s", open, total, current.String, prior.String)
	}
}

// per0007UniqueQuery 以系统目录核对唯一键的列序和谓词，一次返回全部缺口。
const per0007UniqueQuery = `WITH expected(table_name,column_list,predicate) AS (VALUES
 ('hcm_per_instruction'::text,'tenant_id, book_id, execution_id, generation'::text,NULL::text),
 ('hcm_per_instruction'::text,'tenant_id, book_id, execution_id'::text,'(sealed_at IS NULL)'::text),
 ('hcm_per_grant_basis'::text,'tenant_id, book_id, kind, grant_row_id, source_key, start_at'::text,NULL::text),
 ('hcm_per_exit_current'::text,'tenant_id, employment_id'::text,'((state)::text = ''PENDING''::text)'::text),
 ('hcm_per_exit_current'::text,'tenant_id, book_id, revision_id'::text,NULL::text)),
 scoped AS MATERIALIZED (
  -- 只反解当前模式内已就绪的有效唯一索引。
  SELECT c.relname,i.indrelid,i.indexrelid,i.indpred,i.indnkeyatts
  FROM pg_index i JOIN pg_class c ON c.oid=i.indrelid JOIN pg_namespace n ON n.oid=c.relnamespace
  WHERE n.nspname=current_schema() AND i.indisvalid AND i.indisready AND i.indisunique)
 SELECT string_agg(e.table_name||'('||e.column_list||')',',' ORDER BY e.table_name,e.column_list) FROM expected e
 WHERE NOT EXISTS (
  SELECT FROM scoped i WHERE i.relname=e.table_name
  AND pg_get_expr(i.indpred,i.indrelid) IS NOT DISTINCT FROM e.predicate
  AND (SELECT string_agg(pg_get_indexdef(i.indexrelid,n,true),', ' ORDER BY n)
   FROM generate_series(1,i.indnkeyatts) AS n)=e.column_list)`

// per0007RequireUniques 唯一键的列序和谓词须与设计一致，未封按封存时刻判断，待确认按状态判断。
func per0007RequireUniques(t *testing.T, db *sql.DB) {
	t.Helper()
	var missing sql.NullString
	checkOK(t, db.QueryRowContext(t.Context(), per0007UniqueQuery).Scan(&missing))
	// 缺唯一、键列不符或条件谓词不符都阻断验收。
	if missing.Valid {
		t.Fatal("唯一键缺失、列序错误或谓词不符", missing.String)
	}
}

// per0007ReverseWants 三张表的关联列按企业和账套前缀反查，另含设计规定的到期、来源和截止扫描索引。
var per0007ReverseWants = []per0004ReverseIndexExpectation{
	// 指令：执行、改动执行、亲验和受阻证据均可反查，到期按封存时刻扫描。
	{table: "hcm_per_instruction", columns: "tenant_id, book_id, execution_id"},
	{table: "hcm_per_instruction", columns: "tenant_id, book_id, amend_id"},
	{table: "hcm_per_instruction", columns: "tenant_id, book_id, inspection_id"},
	{table: "hcm_per_instruction", columns: "tenant_id, book_id, current_block_id"},
	{table: "hcm_per_instruction", columns: "tenant_id, book_id, due_at, sealed_at"},
	// 授权依据：绑定和授权链接可反查，区间按绑定和失效时刻扫描。
	{table: "hcm_per_grant_basis", columns: "tenant_id, book_id, grant_row_id"},
	{table: "hcm_per_grant_basis", columns: "tenant_id, book_id, source_key"},
	{table: "hcm_per_grant_basis", columns: "tenant_id, book_id, proof_ref"},
	{table: "hcm_per_grant_basis", columns: "tenant_id, book_id, binding_id"},
	{table: "hcm_per_grant_basis", columns: "tenant_id, book_id, access_link_id"},
	{table: "hcm_per_grant_basis", columns: "tenant_id, book_id, binding_id, end_at"},
	// 离职截止：雇佣、修订、批准、前件和提交绑定可反查，状态按截止日扫描。
	{table: "hcm_per_exit_current", columns: "tenant_id, book_id, cut_key"},
	{table: "hcm_per_exit_current", columns: "tenant_id, book_id, employment_id"},
	{table: "hcm_per_exit_current", columns: "tenant_id, book_id, revision_id"},
	{table: "hcm_per_exit_current", columns: "tenant_id, book_id, approval_id"},
	{table: "hcm_per_exit_current", columns: "tenant_id, book_id, prior_id"},
	{table: "hcm_per_exit_current", columns: "tenant_id, book_id, submit_binding_id"},
	{table: "hcm_per_exit_current", columns: "tenant_id, book_id, state, last_day"},
}

// instructionColumns7 按设计 15.2 的第 95、97、80 行和 15.7 第 488 行逐列列出字段契约，库内检查另由试装处理。
func instructionColumns7() map[string]string {
	return map[string]string{
		// 指令：未封代次驱动执行，摘要绑定原批准与改期依据。
		"instruction": book0004 + version0004 + "execution_id:I generation:I amend_id:I? effective_day:D due_at:Z inspection_id:I? input_digest:K basis_digest:K current_block_id:I? sealed_at:Z?",
		// 授权依据：原授权账套内的来源、绑定、链接和区间。
		"grant_basis": book0004 + version0004 + "kind:S grant_row_id:I source_key:K binding_id:I access_link_id:I? proof_ref:L start_at:Z end_at:Z? state:S",
		// 离职截止：截止代次默认 1，待确认按企业唯一。
		"exit_current": book0004 + version0004 + "employment_id:I revision_id:I approval_id:I prior_id:I? last_day:D submit_binding_id:I cut_at:Z? state:S closed_at:Z? cutoff_epoch:I=1 cut_key:L?",
	}
}

// TestPER0007Instruction 指令同执行唯一未封、封旧后续代并分开原指令和改动执行，授权来源与离职截止沿同一任职留存历史。
func TestPER0007Instruction(t *testing.T) {
	db := perAccessDB(t)
	per0007SeedChain(t, db)
	// 首条新表写入先证明缺表，后续核对只在三张表存在后执行。
	per0007WriteInstructions(t, db)
	per0007VerifyInstructions(t, db)
	per0007WriteGrants(t, db)
	per0007WriteExit(t, db)
	per0007VerifyExit(t, db)
	// 唯一定义、反查索引与逐列契约按设计核对。
	per0007RequireUniques(t, db)
	requirePER0004ReverseIndexes(t, db, per0007ReverseWants)
	checkPERModelColumns(t, instructionColumns7())
}
