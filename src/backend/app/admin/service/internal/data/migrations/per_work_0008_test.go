// 冻结窗口按企业核对旧值来源链与现行记录，只回传每类差异计数。
package migrations

import (
	"database/sql"
	"testing"
)

// TestPER0008WorkReconcile 空企业无差异，完整链无差异，六类缺项各按类计数。
func TestPER0008WorkReconcile(t *testing.T) {
	db := perAccessDB(t)
	// 没有任何人事记录的企业不得产生差异键。
	requireWorkGaps8(t, db, 2, nil)
	seedWorkChain8(t, db)
	// 来源链与现行记录齐全时同样没有差异键。
	requireWorkGaps8(t, db, 1, nil)
	breakWorkAccess8(t, db)
	breakWorkChain8(t, db)
	breakWorkRecord8(t, db)
}

// workGapTx8 在只读事务内调用核对函数，读完即回滚，不提交。
func workGapTx8(t *testing.T, db *sql.DB, tenant int64) map[string]int64 {
	t.Helper()
	tx, err := db.BeginTx(t.Context(), &sql.TxOptions{ReadOnly: true})
	checkOK(t, err)
	// 核对只读，回滚保证夹具不因核对而变化，内部提交会被回滚失败暴露。
	gaps, err := workGaps8(t.Context(), tx, tenant)
	checkOK(t, err)
	checkOK(t, tx.Rollback())
	return gaps
}

// requireWorkGaps8 逐键比对差异计数，零值键和多余键都算不符。
func requireWorkGaps8(t *testing.T, db *sql.DB, tenant int64, want map[string]int64) {
	t.Helper()
	gaps := workGapTx8(t, db, tenant)
	if len(gaps) != len(want) {
		t.Fatalf("企业 %d 差异键数 %d，期望 %d", tenant, len(gaps), len(want))
	}
	// 每个期望键必须为正计数，缺项不得被省略或抵消。
	for key, n := range want {
		if n <= 0 || gaps[key] != n {
			t.Fatalf("企业 %d 类别 %s 计数 %d，期望 %d", tenant, key, gaps[key], n)
		}
	}
}

// seedWorkChain8 装入六类齐全的合成链，全部复用既有真实夹具与写法。
func seedWorkChain8(t *testing.T, db *sql.DB) {
	t.Helper()
	// 三类授权链接各配一条工作依据，依据与链接一一对应。
	mustExec(t, db, perAccessRow+`(1,1,1,31,'ASSIGNMENT',1,1,'A'),(2,1,1,31,'DIRECT_GRANT',1,1,'B'),
 (3,1,1,31,'DELEGATION',1,1,'C')`)
	checkOK(t, execPER0004(t, db, per0007GrantWrite, 91, "WORK", 1, "ASSIGNMENT", 1, 1, "PF8-gap-1", "2028-02-01 09:00:00+00", "WORK"))
	checkOK(t, execPER0004(t, db, per0007GrantWrite, 92, "WORK", 1, "DIRECT_GRANT", 1, 2, "PF8-gap-2", "2028-02-01 09:05:00+00", "WORK"))
	checkOK(t, execPER0004(t, db, per0007GrantWrite, 93, "WORK", 1, "DELEGATION", 1, 3, "PF8-gap-3", "2028-02-01 09:10:00+00", "WORK"))
	// 号段与一条上界内的保留数。
	seedPER0006Series(t, db, 81, 1)
	checkOK(t, execPER0004(t, db, `UPDATE hcm_per_series SET last_seq=$1 WHERE id=$2`, 1, 11))
	checkOK(t, execPER0004(t, db, per0006HoldInsert, 101, 1, 1, 11, 1, "accept-1", 1, "RESERVED"))
	// 现行岗位版本与编制覆盖两段现行任职段。
	mustExec(t, db, workPost8)
	mustExec(t, db, workCapacity8)
	writeWorkDaily8(t, db)
}

// workPost8 两个现行岗位版本与任职段 41、42 的期间一致。
const workPost8 = `INSERT INTO hcm_per_post_version
 (id,tenant_id,policy_id,company_key,employer_key,book_id,org_id,org_version_id,department_id,position_key,
 position_id,location_key,quota_key,valid_from,valid_until) VALUES
 (1,1,81,'C1','C1',1,11,11,11,'P11',11,'W11','Q1','2028-02-01','2028-02-16'),
 (2,1,81,'C1','C1',1,12,12,12,'P12',12,'W12','Q1','2028-02-16','2028-03-01')`

// workPostFix8 为新任职段补齐岗位版本，证明补齐后岗位差异消失。
const workPostFix8 = `INSERT INTO hcm_per_post_version
 (id,tenant_id,policy_id,company_key,employer_key,book_id,org_id,org_version_id,department_id,position_key,
 position_id,location_key,quota_key,valid_from,valid_until) VALUES
 (3,1,81,'C1','C1',1,11,11,11,'P13',13,'W13','Q1','2028-02-01','2028-03-01')`

// workCapacity8 两个岗位各有一条现行编制，长期末段不填失效日。
const workCapacity8 = `INSERT INTO hcm_per_capacity
 (id,tenant_id,company_key,org_id,position_key,quota_key,limit_count,policy_id,valid_from,valid_until) VALUES
 (81,1,'C1',11,'P11','Q1',3,81,'2028-02-01',NULL),(82,1,'C1',12,'P12','Q1',2,81,'2028-02-01',NULL)`

// workReceipt8 下游回执已成功。
func workReceipt8(id int, key string, item any, receipt any) []any {
	row := deliveryRow7(id, key, item, receipt)
	row[11] = "SUCCESS"
	return row
}

// writeWorkDaily8 在同一事务写入事项、逐日交接与成功回执。
func writeWorkDaily8(t *testing.T, db *sql.DB) {
	t.Helper()
	tx, err := db.BeginTx(t.Context(), nil)
	checkOK(t, err)
	_, err = tx.ExecContext(t.Context(), followup7, workItem7(71, 1, nil, 91)...)
	checkOK(t, err)
	_, err = tx.ExecContext(t.Context(), workInsert7, firstWork7()...)
	checkOK(t, err)
	_, err = tx.ExecContext(t.Context(), delivery7, workReceipt8(191, "PF7.71", 71, "ack1")...)
	checkOK(t, err)
	checkOK(t, tx.Commit())
}

// breakWorkAccess8 先后制造依据超出链接、原权限缺失两类授权差异。
func breakWorkAccess8(t *testing.T, db *sql.DB) {
	t.Helper()
	// 链接已结束而依据仍未结束。
	mustExec(t, db, `UPDATE hcm_per_access_link SET ended_at=now(),version=2 WHERE id=2 AND version=1`)
	requireWorkGaps8(t, db, 1, map[string]int64{"ACCESS": 1})
	// 原授权行被移除，仍在有效的链接失去原权限。
	mustExec(t, db, `DELETE FROM hcm_assignment WHERE tenant_id=1 AND id=1`)
	requireWorkGaps8(t, db, 1, map[string]int64{"ACCESS": 2})
}

// workApprove8 按既有写法批准账套二的修订 2，不写任何参与记录。
const workApprove8 = `INSERT INTO hcm_flow_rule
 (id,tenant_id,book_id,rule_key,revision_no,company_key,business_code,form_key,scope_spec,nodes,published_by,valid_from,valid_until)
 VALUES (10,1,2,'review',1,'two','PER','entry','{}','[{}]',1,'2028-01-01','2029-01-01');
 UPDATE hcm_revision SET approval_state='APPROVED',submitted_at='2028-02-01',snapshot='{}',flow_rule_id=10,
 submitter_binding_id=1,accept_no='R-2' WHERE id=2`

// workInvolvement8 参与记录把根单指向另一企业的无关原单。
const workInvolvement8 = `INSERT INTO hcm_per_involvement(tenant_id,book_id,case_id,revision_id,root_case_id,role_code,
 member_id,binding_id,actor_key,principal_key,command_id,role_binding_id,role_member_id,
 role_person_key,role_principal_key,owner_epoch,basis_digest)
 VALUES(1,1,1,1,3,'TAKEOVER',11,1,'actor',NULL,1,1,11,'person',NULL,1,repeat('d',64))`

// breakWorkChain8 先后制造批准修订缺参与证据、参与根单错链与保留越界。
func breakWorkChain8(t *testing.T, db *sql.DB) {
	t.Helper()
	// 另一账套修订已批准，却没有留下任何参与证据。
	mustExec(t, db, workApprove8)
	requireWorkGaps8(t, db, 1, map[string]int64{"ACCESS": 2, "PARTICIPANT": 1})
	// 参与记录的根单不在原单的更正链上。
	checkOK(t, execPER0004(t, db, workInvolvement8))
	requireWorkGaps8(t, db, 1, map[string]int64{"ACCESS": 2, "PARTICIPANT": 2})
	// 保留序号超出号段已核上界，预约占用与余量对不上。
	checkOK(t, execPER0004(t, db, per0006HoldInsert, 102, 1, 2, 11, 2, "accept-5", 5, "RESERVED"))
	requireWorkGaps8(t, db, 1, map[string]int64{"ACCESS": 2, "PARTICIPANT": 2, "RESERVATION": 1})
}

// writeWorkSegment8 新雇佣与主职段沿用原夹具写法，段上岗位没有版本。
func writeWorkSegment8(t *testing.T, db *sql.DB) {
	t.Helper()
	tx, err := db.BeginTx(t.Context(), nil)
	checkOK(t, err)
	_, err = tx.ExecContext(t.Context(), perInsertEmployment+
		`(32,1,1,1,'E2',12,'C1','LABOR','R2',1,'2028-02-01','2028-03-01')`)
	checkOK(t, err)
	// 主职段的岗位键 P13 没有任何版本。
	_, err = tx.ExecContext(t.Context(), perInsertSegment+`
 (43,1,1,1,'S3',32,'PRIMARY',11,'W13','Asia/Shanghai','P13','A','1','Q1','O2','G1','C1','CNY','R1','2028-02-01','2028-03-01')`)
	checkOK(t, err)
	checkOK(t, tx.Commit())
}

// breakWorkRecord8 先后制造岗位缺失、编制缺失、回执错配与逐日缺证。
func breakWorkRecord8(t *testing.T, db *sql.DB) {
	t.Helper()
	// 新任职段既没有岗位版本，也没有编制。
	writeWorkSegment8(t, db)
	requireWorkGaps8(t, db, 1, map[string]int64{"ACCESS": 2, "PARTICIPANT": 2, "RESERVATION": 1, "POST": 1, "CAPACITY": 1})
	// 补齐岗位版本后岗位差异消失，编制差异仍在。
	mustExec(t, db, workPostFix8)
	requireWorkGaps8(t, db, 1, map[string]int64{"ACCESS": 2, "PARTICIPANT": 2, "RESERVATION": 1, "CAPACITY": 1})
	breakWorkDaily8(t, db)
}

// breakWorkDaily8 回执键与交接引用错配计一条，声明区间内缺两天各计一条。
func breakWorkDaily8(t *testing.T, db *sql.DB) {
	t.Helper()
	writeWorkReceiptGap8(t, db)
	requireWorkGaps8(t, db, 1, map[string]int64{"ACCESS": 2, "PARTICIPANT": 2, "RESERVATION": 1, "CAPACITY": 1, "DAILY_RECEIPT": 1})
	// 事项声明到 2 月 27 日，25 日、26 日没有任何逐日交接，不得按前后日推断。
	checkOK(t, execPER0004(t, db, workSpan8, "2028-02-27", 1, 71))
	requireWorkGaps8(t, db, 1, map[string]int64{"ACCESS": 2, "PARTICIPANT": 2, "RESERVATION": 1, "CAPACITY": 1, "DAILY_RECEIPT": 3})
}

// writeWorkReceiptGap8 第二条逐日交接已确认，但下游回执键与其引用不一致。
func writeWorkReceiptGap8(t *testing.T, db *sql.DB) {
	t.Helper()
	tx, err := db.BeginTx(t.Context(), nil)
	checkOK(t, err)
	_, err = tx.ExecContext(t.Context(), followup7, workSecondItem8()...)
	checkOK(t, err)
	_, err = tx.ExecContext(t.Context(), workInsert7, workSecondHandoff8()...)
	checkOK(t, err)
	// 下游回执键 ack-x 与交接引用 ack2 不一致。
	_, err = tx.ExecContext(t.Context(), delivery7, workReceipt8(192, "PF7.92", 72, "ack-x")...)
	checkOK(t, err)
	checkOK(t, tx.Commit())
}

// workSecondItem8 同日同工作的另一事项，指向第二条交接。
func workSecondItem8() []any {
	row := dayItem7(72, "2028-02-24", 1, nil)
	row[10], row[15], row[16], row[21] = "WORK", "PAY", "second", 92
	return row
}

// workSecondHandoff8 第二条已确认交接，回执引用为 ack2。
func workSecondHandoff8() []any {
	row := firstWork7()
	row[0], row[6], row[9], row[12], row[15] = 92, "FR7.92", "PF7.92", "ack2", 72
	return row
}

// workSpan8 工作事项声明 2 月 24 日至 27 日的逐日区间，中间两天没有交接。
const workSpan8 = `UPDATE hcm_per_followup SET until_day=$1 WHERE tenant_id=$2 AND id=$3`
