// 主职时间线按自然日半开区间连续衔接，空档在事务提交时整体拒绝。
package migrations

import (
	"database/sql"
	"errors"
	"testing"
)

// perInsertEmployment 使用既有人员、原单修订和逻辑事件建立合成雇佣。
const perInsertEmployment = `INSERT INTO hcm_per_employment
 (id,tenant_id,origin_book_id,revision_id,employment_no,person_id,employer_key,
 relation_kind,relation_proof,last_event_id,valid_from,valid_until) VALUES `

// perInsertSegment 使用平台组织及受控逻辑键，不建立名额或依据记录。
const perInsertSegment = `INSERT INTO hcm_per_segment
 (id,tenant_id,origin_book_id,revision_id,segment_no,employment_id,kind,org_id,
 worksite_key,site_zone,position_key,share_key,fte,quota_key,occupancy_key,
 pay_group,payor_key,currency,proof_ref,valid_from,valid_until) VALUES `

// perTimeline 在同一事务提交一份雇佣及两个相接主职段，供后续场景复用。
func perTimeline(t *testing.T) *sql.DB {
	t.Helper()
	db := perPeople(t)
	seedPERTimeline(t, db)
	return db
}

// seedPERTimeline 为不同目录版本装入相同合成事实，不改变原夹具顺序。
func seedPERTimeline(t *testing.T, db *sql.DB) {
	t.Helper()
	tx, err := db.BeginTx(t.Context(), nil)
	checkOK(t, err)
	_, err = tx.ExecContext(t.Context(), perInsertEmployment+
		`(31,1,1,1,'E1',11,'C1','LABOR','R1',1,'2028-02-01','2028-03-01')`)
	checkOK(t, err)
	_, err = tx.ExecContext(t.Context(), perInsertSegment+`
	 (41,1,1,1,'S1',31,'PRIMARY',11,'W11','Asia/Shanghai','P11','A','1','Q1','O1','G1','C1','CNY','R1','2028-02-01','2028-02-16'),
	 (42,1,1,1,'S2',31,'PRIMARY',12,'W12','Asia/Shanghai','P12','A','1','Q1','O1','G1','C1','CNY','R1','2028-02-16','2028-03-01')`)
	checkOK(t, err)
	checkOK(t, tx.Commit())
}

// TestPEREmploymentStoreTimeline 相接主职可提交，推迟后段造成空档则提交失败且原段保持。
func TestPEREmploymentStoreTimeline(t *testing.T) {
	db := perTimeline(t)
	checkTimelineRows(t, db)
	tx, err := db.BeginTx(t.Context(), nil)
	checkOK(t, err)
	_, err = tx.ExecContext(t.Context(), "UPDATE hcm_per_segment SET valid_from='2028-02-17' WHERE tenant_id=1 AND id=42")
	checkOK(t, err)
	// 推迟第二段产生一天空档，必须在提交边界以检查约束错误回滚。
	expectCommitState(t, tx, "23514")
	checkTimelineRows(t, db)
}

// expectCommitState 只接受提交阶段返回的指定 SQLSTATE。
func expectCommitState(t *testing.T, tx *sql.Tx, want string) {
	t.Helper()
	err := tx.Commit()
	var state interface{ SQLState() string }
	// 无错误、其他数据库错误或连接故障都不能冒充连续性校验。
	if !errors.As(err, &state) || state.SQLState() != want {
		t.Fatalf("提交期望 SQLSTATE %s，得到 %v", want, err)
	}
}

// checkTimelineRows 核对有效段总数及两个原始半开区间。
func checkTimelineRows(t *testing.T, db *sql.DB) {
	t.Helper()
	const query = `SELECT count(*),count(*) FILTER (WHERE
	 (id=41 AND segment_no='S1' AND org_id=11 AND valid_from='2028-02-01' AND valid_until='2028-02-16') OR
	 (id=42 AND segment_no='S2' AND org_id=12 AND valid_from='2028-02-16' AND valid_until='2028-03-01'))
	 FROM hcm_per_segment WHERE tenant_id=1 AND employment_id=31 AND kind='PRIMARY' AND replaced_by IS NULL`
	var total, preserved int
	checkOK(t, db.QueryRowContext(t.Context(), query).Scan(&total, &preserved))
	// 有效主职必须恰好为两段。
	if total != 2 {
		t.Fatalf("有效主职段数=%d，期望 2", total)
	}
	// 失败事务不得改变任何原始段号、门店或日期边界。
	if preserved != 2 {
		t.Fatalf("保持原区间的主职段数=%d，期望 2", preserved)
	}
}
