// 真实原单 A 的主岗与另一张单 B 的兼岗同属一份工作，按同一冻结清单重切。
package migrations

import (
	"database/sql"
	"strings"
	"testing"
)

// multiDB9 原单 6 独立核准兼岗、任职依据与职级，原单 1 仍为更正锚点。
func multiDB9(t *testing.T) *sql.DB {
	t.Helper()
	db := seatBoundaryDB9(t)
	seedPERAudit(t, db)
	seed0004Memberships(t, db)
	perApproveBasis(t, db)
	tx := seatTx9(t, db)
	seatWrite9(t, tx, `INSERT INTO hcm_case(id,tenant_id,book_id,business_code,object_key,company_key)
 VALUES (6,1,1,'PER','part-time','one')`)
	seatWrite9(t, tx, `INSERT INTO hcm_revision(id,tenant_id,book_id,case_id,revision_no,owner_member_id,owner_binding_id,
 form_key,form_version,payload,approval_state,submitted_at,snapshot,flow_rule_id,submitter_binding_id,accept_no)
 VALUES(6,1,1,6,1,1,1,'entry','v1','{}','APPROVED',now(),'{}',10,1,'R-6')`)
	// 兼岗与主岗同时生效，独立占用另一单位。
	multiSegment9(t, tx, 46, 6)
	multiFacts9(t, tx, 46, 6)
	multiSeat9(t, tx, 76, 46)
	checkOK(t, tx.Commit())
	return db
}

// multiSegment9 新段另立，原段身份不变。
func multiSegment9(t *testing.T, tx *sql.Tx, id, revision int64) {
	t.Helper()
	seatWrite9(t, tx, perInsertSegment+`($1,1,1,$2,'S'||$1::bigint::text,31,'PART_TIME',11,'W11','Asia/Shanghai','P12',
 'B','1','Q1','O2','G1','C1','CNY','R6','2028-02-01','2028-02-16')`, id, revision)
}

// multiFacts9 同一雇佣及任职段的依据和任职属性。
func multiFacts9(t *testing.T, tx *sql.Tx, id, revision int64) {
	t.Helper()
	seatWrite9(t, tx, perInsertBasis+`($1,1,1,$2,$3,'POSITION','PLATFORM','P12',1,
 'A6','{"positionId":12,"version":1}',repeat('b',64),'2028-02-01','2028-02-16')`, id+10, revision, id)
	seatWrite9(t, tx, perInsertTerm+`($1,1,1,$2,31,'GRADE','G1','R6','2028-02-01','2028-02-16')`, id+20, revision)
}

// multiSeat9 兼岗只用第二单位，不更改原实占的任何凭据。
func multiSeat9(t *testing.T, tx *sql.Tx, id, segment int64) {
	t.Helper()
	revision := 6
	if id == 77 {
		revision = 5
	}
	seatWrite9(t, tx, `INSERT INTO hcm_per_seat(id,tenant_id,origin_book_id,revision_id,segment_no,quota_key,unit_key,
 occupancy_key,share_key,amount,state,segment_id,valid_from,valid_until)
 VALUES ($1,1,1,$2,'S'||$3::bigint::text,'Q1','U2','O2','B','1','USED',$3,'2028-02-01','2028-02-16')`, id, revision, segment)
}

// multiPlan9 兼岗可以只重切席位，也可以按清单同步更正不同来源的依附事实。
func multiPlan9(t *testing.T, db *sql.DB, facts bool) string {
	t.Helper()
	var plan string
	const query = `SELECT ($1::jsonb || jsonb_build_object('76',jsonb_build_object(
  'before',per_seat_image(u,1),'after',jsonb_build_object('77',per_seat_image(u,1)||
   jsonb_build_object('revisionId','5','segmentId',$2::text))) || $3::jsonb))::text FROM hcm_per_seat u WHERE u.id=76`
	segment, extra := "46", "{}"
	if facts {
		segment, extra = "47", multiManifest9()
	}
	checkOK(t, db.QueryRowContext(t.Context(), query, seatPlan9, segment, extra).Scan(&plan))
	return plan
}

// multiManifest9 冻结原表、原行、原版本及替代期间，引用按十进制文本记录。
func multiManifest9() string {
	const item = `"K:OLD":{
 "before":{"revisionId":"6","employmentId":"31","version":"1","validFrom":"2028-02-01","validUntil":"2028-02-16"},
 "after":{"NEW":{"revisionId":"5","employmentId":"31","version":"1","validFrom":"2028-02-01","validUntil":"2028-02-16"}}}`
	return `{"effective":{` + strings.NewReplacer("K", "SEGMENT", "OLD", "46", "NEW", "47").Replace(item) + "," +
		strings.NewReplacer("K", "BASIS", "OLD", "56", "NEW", "57").Replace(item) + "," +
		strings.NewReplacer("K", "TERM", "OLD", "66", "NEW", "67").Replace(item) + "}}"
}

// multiAudit9 沿用 closeRow 逐行登记上版和次版引用。
func multiAudit9(t *testing.T, tx *sql.Tx, facts bool) {
	t.Helper()
	seatWrite9(t, tx, `INSERT INTO hcm_per_change(id,tenant_id,book_id,command_id,revision_id,object_kind,object_id,
 object_version,before_ref,after_ref,event_id)
 SELECT n,1,1,1,5,k,i,v,b,format('%s:%s:%s',k,i,v),1 FROM (VALUES
 (4,'SEAT',76,2,'SEAT:76:1'),(5,'SEAT',77,1,NULL),
 (6,'SEGMENT',46,2,'SEGMENT:46:1'),(7,'SEGMENT',47,1,NULL),
 (8,'BASIS',56,2,'BASIS:56:1'),(9,'BASIS',57,1,NULL),
 (10,'TERM',66,2,'TERM:66:1'),(11,'TERM',67,1,NULL)) rows(n,k,i,v,b) WHERE n<=5 OR $1`, facts)
}

// multiWrite9 席位、任职和逐项变更使用同一批准快照和命令，最后才完成执行回执。
func multiWrite9(t *testing.T, db *sql.DB, plan string, facts bool) *sql.Tx {
	t.Helper()
	tx := seatTx9(t, db)
	approvePlan9(t, tx, plan)
	writePieces9(t, tx, "U1")
	recordPlan9(t, tx, "SEAT:71:2", plan)
	seatWrite9(t, tx, seatMark9, 5, 76)
	// 兼岗只换席位时仍沿用原段。
	segment := int64(46)
	if facts {
		segment = 47
		seatWrite9(t, tx, "UPDATE hcm_per_segment SET replaced_by=5,version=version+1 WHERE id=46")
		seatWrite9(t, tx, "UPDATE hcm_per_basis SET replaced_by=5 WHERE id=56")
		seatWrite9(t, tx, "UPDATE hcm_per_term SET replaced_by=5 WHERE id=66")
		multiSegment9(t, tx, 47, 5)
		multiFacts9(t, tx, 47, 5)
	}
	multiSeat9(t, tx, 77, segment)
	multiAudit9(t, tx, facts)
	finishSeats9(t, tx)
	return tx
}

// TestPER0009MultiSeat 不改任职段的多原单替代仍须走逐片核验。
func TestPER0009MultiSeat(t *testing.T) {
	db := multiDB9(t)
	plan := multiPlan9(t, db, false)
	// 清单改成同账其他原单，即使日期、版本及工作都相同也不能通过。
	bad := multiWrite9(t, db, strings.Replace(plan, `"revisionId": "6"`, `"revisionId": "4"`, 1), false)
	expectCommitState(t, bad, "23514")
	// 清单列出全部实占，也不能脱离更正单直指的原件。
	orphan := multiWrite9(t, db, plan, false)
	seatWrite9(t, orphan, "UPDATE hcm_case SET correction_of_id=4 WHERE id=5")
	expectCommitState(t, orphan, "23514")
	checkOK(t, multiWrite9(t, db, plan, false).Commit())
	checkOK(t, Apply(t.Context(), db))
	// 变更另一原单的公司也会破坏已核准的范围。
	policyCheck9{t, db}.expectState(`UPDATE hcm_case SET company_key=$1 WHERE id=$2`, "23514", "other", 6)
}

// TestPER0009MultiFacts 逐表核对新旧版本，清单不许借用、遗漏或错记期间。
func TestPER0009MultiFacts(t *testing.T) {
	db := multiDB9(t)
	plan := multiPlan9(t, db, true)
	// 先验合法清单，区分任职历史的即时拒绝与提交时的逐片核验。
	checkOK(t, multiWrite9(t, db, plan, true).Rollback())
	// 审批列出任职重切却只替代席位，不得部分提交。
	expectCommitState(t, multiWrite9(t, db, plan, false), "23514")
	// 只把被替代的依据版本写错，也不得借用同批其他变更。
	var wrong string
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT jsonb_set($1::jsonb,'{76,effective,BASIS:56,after,57,version}','"2"')::text`, plan).Scan(&wrong))
	if wrong == plan {
		t.Fatal("无法构造错版依据")
	}
	expectCommitState(t, multiWrite9(t, db, wrong, true), "23514")
	tx := multiWrite9(t, db, plan, true)
	checkOK(t, tx.Commit())
	checkOK(t, Apply(t.Context(), db))
	requireStoredBodies9(t, db, PERGuardFingerprint())
	// 不得改动历史或反向恢复旧任职。
	expectState(t, db, "UPDATE hcm_per_term SET replaced_by=NULL WHERE id=66", "23514")
}

// TestPER0009MultiUpgrade 从上代月单发保护目录原样升级，逐行校验在新保护之后运行。
func TestPER0009MultiUpgrade(t *testing.T) {
	db := priorProtection(t)
	previous := incrementGuardDDL + "\n" + releaseGuardDDL + "\n" + relationGuardDDL + "\n" + monthGuardDDL
	mustExec(t, db, perInstallSQL(previous))
	requireStoredBodies9(t, db, perPaidMonthFingerprint)
	checkOK(t, applyPERGuard(t.Context(), db))
	requireStoredBodies9(t, db, PERGuardFingerprint())
}
