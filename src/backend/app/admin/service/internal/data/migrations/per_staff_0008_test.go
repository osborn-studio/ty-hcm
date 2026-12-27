// 旧名册、永久号主、现行主号和真实受理序只读对账。
package migrations

import (
	"database/sql"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"reflect"
	"testing"
)

// TestPER0008StaffReconcile 按企业集合核对缺项和冲突，不改写永久号主。
func TestPER0008StaffReconcile(t *testing.T) {
	db := perSupportDB(t)
	seedPERAudit(t, db)
	seedPERBatches(t, db)
	seedHistoricFiles5(t, db)
	seedStaffGapBase8(t, db)
	seedStaffGapRows8(t, db)
	tx, err := db.BeginTx(t.Context(), &sql.TxOptions{ReadOnly: true})
	checkOK(t, err)
	defer cleanup.Finish(tx.Rollback)
	requireStaffGaps8(t, tx)
}

// requireStaffGaps8 分别断言差异企业和空企业的完整返回集合。
func requireStaffGaps8(t *testing.T, tx *sql.Tx) {
	t.Helper()
	got, err := staffGaps8(t.Context(), tx, 1)
	checkOK(t, err)
	want := map[string]int64{"ROSTER": 1, "STAFF_OWNER": 2, "STAFF_USE": 1, "ACCEPT_ORDER": 2}
	// 每类只报告自己的缺项或冲突，健康合并链和跨公司同号不计差异。
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("差异分类不符：得到 %v，期望 %v", got, want)
	}
	empty, err := staffGaps8(t.Context(), tx, 2)
	checkOK(t, err)
	// 空企业返回空集合，不制造零值分类。
	if len(empty) != 0 {
		t.Fatalf("空企业出现差异：%v", empty)
	}
}

// seedStaffGapBase8 建立六个公司号段、原册项目及历史根合并事实。
func seedStaffGapBase8(t *testing.T, db *sql.DB) {
	t.Helper()
	mustExec(t, db, `UPDATE hcm_per_person SET state='MERGED',canonical_id=11 WHERE tenant_id=1 AND id=12`)
	mustExec(t, db, perInsertPerson+`(13,1,2,2,'P3','0010','合成丙','ACTIVE','E3')`)
	// 使用既有合成政策建立号段，原企业的同号独立保留。
	seedPERSeries(t, db)
	mustExec(t, db, `INSERT INTO hcm_per_counter(id,tenant_id,series_key,policy_id,next_value) VALUES
 (11,1,'c1',81,100),(12,1,'c2',81,100),(13,1,'c4',81,100),
 (14,1,'c5',81,100),(15,1,'c6',81,100);
 INSERT INTO hcm_per_series
 (id,tenant_id,company_key,prefix,counter_id,verified_max,policy_id,checked_at,state,generation,check_revision_id,max_issued) VALUES
 (11,1,'C1','CA',11,99,81,now(),'NORMAL',1,1,0),(12,1,'C2','CB',12,99,81,now(),'NORMAL',1,1,0),
 (13,1,'C4','CC',13,99,81,now(),'NORMAL',1,1,0),(14,1,'C5','CD',14,99,81,now(),'NORMAL',1,1,0),
 (15,1,'C6','CE',15,99,81,now(),'NORMAL',1,1,0)`)
	seedStaffGapItems8(t, db)
}

// seedStaffGapItems8 为每行原册保留独立、不可变的来源项目。
func seedStaffGapItems8(t *testing.T, db *sql.DB) {
	t.Helper()
	mustExec(t, db, `INSERT INTO hcm_per_item
 (id,tenant_id,book_id,group_id,source_system,source_kind,source_key,source_version,sheet_key,row_no,digest,data_ref,issues)
 SELECT 90+n,1,1,75,'IMPORT','ENTRY','row-'||n,'v1','sheet-1',n+1,repeat('a',64),'sealed-'||n,'[]'
 FROM generate_series(2,8) n`)
}

// seedStaffGapRows8 一次写入永久号主、现行主号、受理记录和原册差异。
func seedStaffGapRows8(t *testing.T, db *sql.DB) {
	t.Helper()
	seedStaffGapOwners8(t, db)
	seedStaffGapUses8(t, db)
	seedStaffGapHolds8(t, db)
	// 每行只以自己的表页行号关联原册。
	mustExec(t, db, `INSERT INTO hcm_per_import_line
 (id,tenant_id,attempt_key,subject_key,company_key,staff_no,batch_id,group_id,item_id,row_no,book_id,source_book_id,case_id,revision_id,state) VALUES
 (1,1,'a1','P2','C1','C1-0001',71,75,91,2,1,1,1,1,'ADOPTED'),
 (2,1,'a2','P1','C2','C1-0001',71,75,92,3,1,1,1,1,'ADOPTED'),
 (3,1,'a3','P1','CX',NULL,71,75,93,4,1,1,1,1,'ADOPTED'),
 (4,1,'a4','P3','C1','C1-0001',71,75,94,5,1,1,1,1,'ADOPTED'),
 (5,1,'a5','P1','C3','C3-0001',71,75,95,6,1,1,1,1,'ADOPTED'),
 (6,1,'a6','P1','C4','C4-0001',71,75,96,7,1,1,1,1,'ADOPTED'),
 (7,1,'a7','P1','C5','C5-0001',71,75,97,8,1,1,1,1,'ADOPTED'),
 (8,1,'a8','P1','C6','C6-0001',71,75,98,9,1,1,1,1,'ADOPTED')`)
}

// seedStaffGapOwners8 保留 P2 原号主，不以合并后的 P1 覆盖历史。
func seedStaffGapOwners8(t *testing.T, db *sql.DB) {
	t.Helper()
	mustExec(t, db, `INSERT INTO hcm_per_staff_owner
 (id,tenant_id,company_key,staff_no,subject_key,proof_key,revision_id) VALUES
 (101,1,'C1','C1-0001','P2','proof-1',1),(102,1,'C2','C1-0001','P1','proof-2',1),
 (104,1,'C4','C4-0001','P1','proof-4',1),(105,1,'C5','C5-0001','P1','proof-5',1),
 (106,1,'C6','C6-0001','P1','proof-6',1),(107,2,'C1','C1-0001','P1','other',3)`)
}

// seedStaffGapUses8 当前根指向 P1；C4 故意缺少现行主号。
func seedStaffGapUses8(t *testing.T, db *sql.DB) {
	t.Helper()
	mustExec(t, db, `INSERT INTO hcm_per_staff_use
 (id,tenant_id,company_key,person_id,employment_id,owner_id,role,valid_from,valid_until,origin_book_id,revision_id) VALUES
 (201,1,'C1',11,31,101,'WORK','2028-02-01','2028-03-01',1,1),
 (202,1,'C2',11,NULL,102,'COMPANY','2028-02-01',NULL,1,1),
 (205,1,'C5',11,NULL,105,'COMPANY','2028-02-01',NULL,1,1),
 (206,1,'C6',11,NULL,106,'COMPANY','2028-02-01',NULL,1,1),
 -- 支援夹具另有两份主职，公司主号与工作主号独立。
 (208,1,'C1',11,NULL,101,'COMPANY','2028-02-01',NULL,1,1),
 (209,1,'C1',11,32,101,'WORK','2028-02-01','2028-03-01',2,2),
 (210,2,'C1',21,33,107,'WORK','2028-02-01','2028-03-01',3,3),
 (211,2,'C1',21,NULL,107,'COMPANY','2028-02-01',NULL,3,3)`)
}

// seedStaffGapHolds8 C5 次序跳空，C6 没有可证明的受理记录。
func seedStaffGapHolds8(t *testing.T, db *sql.DB) {
	t.Helper()
	mustExec(t, db, `INSERT INTO hcm_per_number_hold
 (id,tenant_id,case_id,series_id,revision_id,accept_no,accepted_at,accept_seq,generation,state,owner_id,ended_at) VALUES
 (301,1,1,11,1,'A-1','2028-01-01 10:00Z',1,1,'USED',101,'2028-01-01 11:00Z'),
 (302,1,1,12,1,'A-1','2028-01-01 10:00Z',1,1,'USED',102,'2028-01-01 11:00Z'),
 (304,1,1,13,1,'A-4','2028-01-01 10:00Z',1,1,'USED',104,'2028-01-01 11:00Z'),
 (305,1,1,14,1,'A-5','2028-01-01 10:00Z',2,1,'USED',105,'2028-01-01 11:00Z');
 UPDATE hcm_per_series s SET last_seq=h.latest FROM
 (SELECT series_id,max(accept_seq) latest FROM hcm_per_number_hold WHERE tenant_id=1 GROUP BY series_id) h
 WHERE s.tenant_id=1 AND s.id=h.series_id`)
}
