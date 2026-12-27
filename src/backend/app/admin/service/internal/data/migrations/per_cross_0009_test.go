// 逆向变更不得留下进入保护后又无法重启的历史。
package migrations

import (
	"errors"
	"testing"
)

// TestPER0009SeatOrigin 替代已经完成不能将其改为另一公司或抽掉更正关系。
func TestPER0009SeatOrigin(t *testing.T) {
	db := seatBoundaryDB9(t)
	seedPERAudit(t, db)
	seed0004Memberships(t, db)
	perApproveBasis(t, db)
	approveSeats9(t, db)
	applySeats9(t, db)
	policyCheck9{t, db}.expectState(`UPDATE hcm_case SET company_key=$1 WHERE id=$2`, "23514", "other", 1)
	policyCheck9{t, db}.expectState(`UPDATE hcm_case SET correction_of_id=NULL WHERE id=$1`, "23514", 5)
}

// TestPER0009SequenceReverse 正常推进两项水位在同一事务完成，不能只推进计数器。
func TestPER0009SequenceReverse(t *testing.T) {
	db := policyReferences9(t)
	const advance = `UPDATE hcm_per_counter SET next_value=$1 WHERE policy_id=$2`
	policyCheck9{t, db}.expectState(advance, "23514", 8, 81)
	tx := seatTx9(t, db)
	seatWrite9(t, tx, advance, 8, 81)
	seatWrite9(t, tx, `UPDATE hcm_per_series SET verified_max=$1,max_issued=$1 WHERE id=$2`, 7, 11)
	checkOK(t, tx.Commit())
	checkOK(t, Apply(t.Context(), db))
}

// TestPER0009ProofReverse 工作主号和待遇被签发片引用后，不能把结束日期改到片内。
func TestPER0009ProofReverse(t *testing.T) {
	db := batchDB(t)
	seed0004Memberships(t, db)
	seedPERSeries(t, db)
	seedHistoricFiles5(t, db)
	per0006SeedPolicies(t, db)
	checkOK(t, execPER0004(t, db, per0006HistoryOwnerInsert, 1, "C1", "P2", 1, per0006HistoryOwnerFixture))
	checkOK(t, execPER0004(t, db, per0006HistoryUseInsert, 1, "C1", 11, 1, 1, per0006HistoryUseFixture))
	// 只使用合成的金额引用和依据摘要。
	checkOK(t, execPER0004(t, db, per0006SecretWrite, 71, "proof-71", "sealed-71", seatDigest9))
	checkOK(t, execPER0004(t, db, per0006PayWrite, 91, 1, 71, "2028-02-01", nil))
	checkOK(t, applyPERGuard(t.Context(), db))
	checkOK(t, execPER0004(t, db, per0006HistoryProofInsert, 1, 1, 78, 91, 151, 1, `{"segment":41}`, seatDigest9))
	policyCheck9{t, db}.expectState(`UPDATE hcm_per_pay SET valid_until=$1 WHERE id=$2`, "23514", "2028-02-10", 91)
	policyCheck9{t, db}.expectState(`UPDATE hcm_per_staff_use SET valid_until=$1 WHERE id=$2`, "23514", "2028-02-10", 151)
}

// TestPER0009LostMarkers 保护入口原先识别的触发器、函数、约束同时缺失，不能退回兼容路径。
func TestPER0009LostMarkers(t *testing.T) {
	db := orgDB(t)
	checkOK(t, applyPERGuard(t.Context(), db))
	mustExec(t, db, `DROP TRIGGER per_pool_revision ON hcm_task;
 DROP TRIGGER tr_per_policy_continuity ON hcm_per_policy;
 DROP FUNCTION per_policy_continuity(),per_policy_transition(hcm_per_policy,hcm_per_policy),
 per_seat_replacement(hcm_per_seat),per_seat_owned(bigint,text);
 ALTER TABLE hcm_per_docket DROP CONSTRAINT fk_per_docket_parent;
 ALTER TABLE hcm_per_secret DROP CONSTRAINT fk_per_secret_person_id;
 ALTER TABLE hcm_per_policy DROP CONSTRAINT fk_per_policy_closed;
 ALTER TABLE hcm_per_decision DROP CONSTRAINT ck_decision_roles`)
	// 先保存受损目录指纹，拒绝安装后再核对已有结构未被改写。
	before := requirePER0003Inventory(t, db, "PARTIAL")
	if err := Apply(t.Context(), db); !errors.Is(err, errPERGate) {
		t.Errorf("标识损坏仍允许安装，得到 %v", err)
	}
	requirePER0003SameFingerprint(t, before.Fingerprint, requirePER0003Inventory(t, db, "PARTIAL").Fingerprint)
}
