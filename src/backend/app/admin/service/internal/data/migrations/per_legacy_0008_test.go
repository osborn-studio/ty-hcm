// 旧月单按已存的逐日登记依据和结清结果核验，按月猜测或补写回执都不合法。
package migrations

import (
	"database/sql"
	"testing"
)

// readyWork8 给原工作补齐号主、工作主号及两段岗位容量，单独观察待核项。
func readyWork8(t *testing.T, db *sql.DB) {
	t.Helper()
	seedPER0006Series(t, db, 81, 1)
	mustExec(t, db, workPost8)
	mustExec(t, db, workCapacity8)
	mustExec(t, db, perInsertID+`(81,1,1,1,11,'STAFF','C1','staff','0007','proof','2028-02-01',NULL)`)
	// 公司主号和同一人的工作主号有独立的期间。
	mustExec(t, db, `UPDATE hcm_per_series SET company_key='C1',last_seq=1 WHERE id=11;
 INSERT INTO hcm_per_staff_owner(id,tenant_id,company_key,staff_no,subject_key,proof_key,revision_id)
 VALUES(101,1,'C1','0007','P1','proof',1);
 INSERT INTO hcm_per_number_hold(tenant_id,case_id,series_id,revision_id,accept_no,accepted_at,accept_seq,generation,state,owner_id,ended_at)
 VALUES(1,1,11,1,'seq','2028-01-20',1,1,'USED',101,'2028-02-01');
 INSERT INTO hcm_per_staff_use(id,tenant_id,company_key,person_id,employment_id,owner_id,identifier_id,role,valid_from,valid_until,origin_book_id,revision_id)
 VALUES (201,1,'C1',11,31,101,81,'WORK','2028-02-01','2028-03-01',1,1),
 (202,1,'C1',11,NULL,101,NULL,'COMPANY','2028-02-01',NULL,1,1)`)
}

// legacyDaily8 旧月件当时尚有差额，逐日交接各自持有结清凭据，最后一天先留在途。
const legacyDaily8 = `INSERT INTO hcm_per_followup(id,tenant_id,book_id,case_id,revision_id,episode_key,
 company_key,subject_key,from_day,until_day,edition,routing,origin_line_key,employment_id,
 kind,item_key,owner_member,proof_ref,status,closed_at,handoff_id)
 SELECT n,1,1,1,1,'WORK.31','C1','P1','2028-01-31'::date+n,'2028-02-01'::date+n,1,'WORK','ITEM',31,
 'PAID',encode(sha256('1'::bytea||decode('00','hex')||'WORK.31'::bytea||decode('00','hex')||'PAID'::bytea
 ||decode('00','hex')||'ITEM'::bytea),'hex'),11,'approved',CASE WHEN n=29 THEN 'ACCEPTED' ELSE 'CLOSED' END,
 CASE WHEN n<29 THEN now() END,n+100 FROM generate_series(1,29) n;
 INSERT INTO hcm_per_handoff(id,tenant_id,book_id,revision_id,employment_id,kind,source_item,
 period_key,owner_key,instruction_key,state,payload_ref,receipt_ref,format_code,followup_id)
 SELECT handoff_id,1,1,1,31,'PAID','FR7.'||id,to_char(from_day,'"D"YYYYMMDD'),'11','PF7.'||id,
 'CONFIRMED','diff-'||id,'ack-'||id,'PER_DAY',id FROM hcm_per_followup`

// legacyRegistration8 使用 0038 登记时保留的原月件、实际回执和当日差额，闰日的核实证据单独补齐。
const legacyRegistration8 = `INSERT INTO hcm_per_evidence(tenant_id,book_id,member_id,binding_id,actor_key,
 command_id,revision_id,event_key,edition,basis,digest,followup_id,proof_kind,proof_key)
 SELECT 1,1,11,1,'A',4,1,h.instruction_key,1,jsonb_build_object('source',h.source_item,'instruction',h.instruction_key,
 'item',f.item_key,'day',h.period_key,'edition',1,'legacy',jsonb_build_object('handoff',1,'receipt','monthly-ack',
 'proof','verified-'||f.id,'state','OPEN','difference',h.payload_ref),'change',null,'proof',f.proof_ref,
 'target','payroll','revision',1,'work',31,'arrival',0),d.payload_digest,f.id,'REGISTER',h.instruction_key
 FROM hcm_per_followup f JOIN hcm_per_handoff h ON f.id=h.followup_id JOIN hcm_per_delivery d ON d.followup_id=f.id
 WHERE f.id BETWEEN $1 AND $2`

// TestPER0008LegacyCoverage 缺闰日、仅承接未结清、全部结清和回执错配依次核对。
func TestPER0008LegacyCoverage(t *testing.T) {
	db := perAccessDB(t)
	readyWork8(t, db)
	seedOtherProofs8(t, db)
	seedRoleProof8(t, db)
	mustExec(t, db, perCommandInsert+"(4,1,1,'A','PER_REGISTER','work'"+perRequestTail)
	seedLegacy8(t, db)
	gap := map[string]int64{"LEGACY_RECEIPT": 1}
	checkOK(t, execPER0004(t, db, legacyRegistration8, 1, 28))
	checkCutover8(t, db, gap)
	checkOK(t, execPER0004(t, db, legacyRegistration8, 29, 29))
	checkCutover8(t, db, gap)
	// 全部结清后只能用原交接回执。错配的引用不能被其他日期补足。
	mustExec(t, db, `UPDATE hcm_per_followup SET status='CLOSED',closed_at=now(),version=version+1 WHERE id=29`)
	checkCutover8(t, db, nil)
	mustExec(t, db, `UPDATE hcm_per_evidence SET basis=jsonb_set(basis,'{legacy,receipt}','"other"') WHERE followup_id=1`)
	checkCutover8(t, db, gap)
}

// seedLegacy8 交接和对应投递的原指令、回执引用与登记证据必须能一一核对。
func seedLegacy8(t *testing.T, db *sql.DB) {
	t.Helper()
	mustExec(t, db, perHandoffRow+`(1,1,1,1,31,'PAID','ITEM','2028-02','11','month','PENDING','old',NULL);
 UPDATE hcm_per_handoff SET state='CONFIRMED',receipt_ref='monthly-ack',version=2 WHERE id=1`)
	mustExec(t, db, legacyDaily8)
	mustExec(t, db, `INSERT INTO hcm_per_delivery(tenant_id,book_id,revision_id,command_id,instruction_key,followup_id,
 receipt_key,receipt_ref,kind,target_ref,payload_digest,state,next_at)
 SELECT 1,1,1,4,instruction_key,followup_id,receipt_ref,receipt_ref,'HANDOFF','payroll',
 encode(sha256(convert_to(instruction_key,'UTF8')),'hex'),'SUCCESS',now() FROM hcm_per_handoff WHERE format_code='PER_DAY'`)
}
