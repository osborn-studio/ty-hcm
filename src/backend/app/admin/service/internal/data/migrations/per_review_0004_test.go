// 0004 独立核对的候选池：池项按核验代次唯一，核验记录按代次绑定并指向逐版证据。
package migrations

import (
	"database/sql"
	"slices"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/cleanup"
)

// 核验类别和状态只用同名核对、已失效两个受控值，不断言其余枚举；证据按同名核对事件逐版追加。
const (
	per0004ReviewKind  = "NAME"
	per0004ReviewState = "INVALID"
)

// per0004TenantWrite 企业守卫行按需补齐，缺行不能被误判为约束拦截。
const per0004TenantWrite = `INSERT INTO hcm_tenant_guard(tenant_id) VALUES($1) ON CONFLICT DO NOTHING`

// per0004CandidateWrite 候选人是首修订建立的真实人员，只用合成姓名和编号。
const per0004CandidateWrite = `INSERT INTO hcm_per_person
 (id,tenant_id,origin_book_id,revision_id,person_key,person_no,display_name,state,proof_ref)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`

// per0004EvidenceWrite 逐版证据先于核验记录写入，经办沿用原命令，正文只留合成摘要。
const per0004EvidenceWrite = `INSERT INTO hcm_per_evidence(tenant_id,book_id,member_id,binding_id,actor_key,
 command_id,revision_id,event_key,edition,basis,digest)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`

// per0004ReviewWrite 同名核验记录按代次追加，候选、组代、集合摘要及证据指针齐备。
const per0004ReviewWrite = `INSERT INTO hcm_per_review(tenant_id,book_id,member_id,binding_id,actor_key,
 command_id,revision_id,kind,object_key,candidate_id,match_epoch,set_digest,proof_id,basis_digest,generation,state)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16) RETURNING id`

// per0004PoolWrite 核对人认领池项，目标、代次和来源全部使用绑定参数，空目标写入 NULL。
const per0004PoolWrite = `INSERT INTO hcm_per_task_pool(tenant_id,book_id,task_id,review_id,generation,
 member_id,binding_id,actor_key,principal_key,source_key,basis_digest)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`

// per0004FlowTaskRead 原审批为首修订建立的任务号，供“任务与核验都填”的反例引用。
const per0004FlowTaskRead = `SELECT id FROM hcm_task WHERE tenant_id=$1 AND book_id=$2 AND revision_id=$3`

// per0004BoundRead 从池项经核验记录查到证据，只读取需要逐字段对照的列。
const per0004BoundRead = `SELECT p.generation,r.generation,r.revision_id,r.kind,r.state,e.revision_id,e.edition
 FROM hcm_per_task_pool p
 JOIN hcm_per_review r ON r.tenant_id=p.tenant_id AND r.book_id=p.book_id AND r.id=p.review_id
 JOIN hcm_per_evidence e ON e.tenant_id=r.tenant_id AND e.book_id=r.book_id AND e.id=r.proof_id
 WHERE p.tenant_id=$1 AND p.book_id=$2 ORDER BY p.generation`

// per0004PoolItem 一条池项的合成认领：同一核对人、绑定和直接授权来源，目标恰填其一。
type per0004PoolItem struct {
	task       any   // 平台任务号，认领核验记录时为空
	review     any   // 核验记录号，认领平台任务时为空
	generation int64 // 核验代次
}

// per0004Bound 一代池项回读的七个字段，逐字段对照代次、修订、类别、状态和证据版本。
type per0004Bound struct {
	pool          int64  // 池项代次
	review        int64  // 核验记录代次
	revision      int64  // 核验记录所属修订
	kind          string // 核验类别
	state         string // 核验状态
	proofRevision int64  // 证据所属修订
	edition       int64  // 本代证据版本
}

// TestPER0004ReviewPool 独立核对由 review 持任务：同代池项唯一、异代独立，核验记录按代次绑定并指向证据。
func TestPER0004ReviewPool(t *testing.T) {
	db := orgDB(t)
	seedBook(t, db)
	verifyFlow(t, db)
	// 候选人是真实人员；两代核验记录均按已失效历史写入，各指向本版证据。
	candidate := per0004Candidate(t, db)
	first := per0004NewGeneration(t, db, candidate, 1)
	second := per0004NewGeneration(t, db, candidate, 2)
	// 同代同来源重复认领必须被唯一约束拒绝。
	checkOK(t, per0004PoolInsert(t, db, per0004PoolItem{review: first, generation: 1}))
	requirePER0004SQLState(t, per0004PoolInsert(t, db, per0004PoolItem{review: first, generation: 1}), "23505")
	// 异代按核验目标独立存放，不与旧代合并。
	checkOK(t, per0004PoolInsert(t, db, per0004PoolItem{review: second, generation: 2}))
	// task 与 review 恰有一个，其余组合一律被检查约束拒绝。
	per0004RequirePoolTarget(t, db, first)
	// 池项、核验记录与证据按代次一一对应。
	per0004RequirePoolBound(t, db)
}

// per0004Candidate 补齐企业守卫行，并在首修订下建立合成候选人，返回其人员号。
func per0004Candidate(t *testing.T, db *sql.DB) int64 {
	t.Helper()
	_, err := db.ExecContext(t.Context(), per0004TenantWrite, 1)
	checkOK(t, err)
	// 编号沿用既有人员用例的合成取值，姓名只是占位标记。
	var id int64
	err = db.QueryRowContext(t.Context(), per0004CandidateWrite, 11, 1, 1, 1, "P1", "0007", "合成候选人", "ACTIVE", "E1").Scan(&id)
	checkOK(t, err)
	return id
}

// per0004NewEvidence 为首修订追加一版同名核对证据，返回证据号。
func per0004NewEvidence(t *testing.T, db *sql.DB, edition int64) int64 {
	t.Helper()
	var id int64
	err := db.QueryRowContext(t.Context(), per0004EvidenceWrite, 1, 1, 1, 1, "holder", 1, 1,
		per0004ReviewKind, edition, "{}", strings.Repeat("a", 64)).Scan(&id)
	checkOK(t, err)
	return id
}

// per0004NewGeneration 为候选人追加一代同名核验记录，指向本代证据，返回核验记录号。
func per0004NewGeneration(t *testing.T, db *sql.DB, candidate, generation int64) int64 {
	t.Helper()
	// 每代各有一版证据，核验记录的代次与证据版本一致。
	proof := per0004NewEvidence(t, db, generation)
	var id int64
	err := db.QueryRowContext(t.Context(), per0004ReviewWrite, 1, 1, 1, 1, "holder", 1, 1, per0004ReviewKind,
		"display_name", candidate, 1, strings.Repeat("b", 64), proof, strings.Repeat("c", 64), generation,
		per0004ReviewState).Scan(&id)
	checkOK(t, err)
	return id
}

// per0004PoolInsert 核对人以直接来源认领指定目标，空目标写入 NULL，错误原样返回供断言。
func per0004PoolInsert(t *testing.T, db *sql.DB, item per0004PoolItem) error {
	t.Helper()
	_, err := db.ExecContext(t.Context(), per0004PoolWrite, 1, 1, item.task, item.review, item.generation,
		2, 2, "checker", nil, "grant-1", strings.Repeat("d", 64))
	return err
}

// per0004RequirePoolTarget task 与 review 恰有一个：都空或都填均被检查约束拒绝。
func per0004RequirePoolTarget(t *testing.T, db *sql.DB, review int64) {
	t.Helper()
	var task int64
	// 引用原审批已建的真实任务号，避免把外键缺行误判为检查约束拦截。
	checkOK(t, db.QueryRowContext(t.Context(), per0004FlowTaskRead, 1, 1, 1).Scan(&task))
	// 目标都空：无任务也无核验记录的池项不得入库。
	requirePER0004SQLState(t, per0004PoolInsert(t, db, per0004PoolItem{generation: 1}), "23514")
	// 目标都填：同一池项不能同时挂在任务和核验记录上。
	requirePER0004SQLState(t, per0004PoolInsert(t, db, per0004PoolItem{task: task, review: review, generation: 1}), "23514")
}

// per0004ReadBound 一条查询回读全部池项的绑定字段，不在循环内逐条查库。
func per0004ReadBound(t *testing.T, db *sql.DB) []per0004Bound {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), per0004BoundRead, 1, 1)
	checkOK(t, err)
	defer cleanup.Finish(rows.Close)
	got := make([]per0004Bound, 0, 2)
	// 预期只有两代，逐行读出后整体比对。
	for rows.Next() {
		var row per0004Bound
		checkOK(t, rows.Scan(&row.pool, &row.review, &row.revision, &row.kind, &row.state, &row.proofRevision, &row.edition))
		got = append(got, row)
	}
	checkOK(t, rows.Err())
	return got
}

// per0004RequirePoolBound 每条池项只绑定同代核验记录，并由它查到同一修订的本版证据。
func per0004RequirePoolBound(t *testing.T, db *sql.DB) {
	t.Helper()
	kind, state := per0004ReviewKind, per0004ReviewState
	want := []per0004Bound{
		{pool: 1, review: 1, revision: 1, kind: kind, state: state, proofRevision: 1, edition: 1},
		{pool: 2, review: 2, revision: 1, kind: kind, state: state, proofRevision: 1, edition: 2},
	}
	// 两代各一条且逐字段一致，任一字段偏离都说明代次或证据串代。
	if got := per0004ReadBound(t, db); !slices.Equal(got, want) {
		t.Fatal("池项、核验记录与证据未按代次绑定")
	}
}

// TestPER0004CurrentCandidate 当前候选不得跨代重复，原代失效后允许重核，旧证据仍保留。
func TestPER0004CurrentCandidate(t *testing.T) {
	db := orgDB(t)
	seedBook(t, db)
	verifyFlow(t, db)
	seed0004Memberships(t, db)
	mustExec(t, db, perDocketReferences)
	candidate := per0004Candidate(t, db)
	first := per0004NewGeneration(t, db, candidate, 1)
	second := per0004NewGeneration(t, db, candidate, 2)
	// 非空候选的有效行只能有一个，不能借另一代规避。
	const live = "UPDATE hcm_per_review SET state='PENDING' WHERE id=$1"
	checkOK(t, execPER0004(t, db, live, first))
	requirePER0004SQLState(t, execPER0004(t, db, live, second), "23505")
	mustExec(t, db, "UPDATE hcm_per_review SET state='INVALID'")
	checkOK(t, execPER0004(t, db, live, second))
	expectState(t, db, "UPDATE hcm_per_review SET match_epoch=NULL WHERE state='PENDING'", "23514")
	expectState(t, db, "UPDATE hcm_per_evidence SET edition=1 WHERE edition=2", "23505")
}
