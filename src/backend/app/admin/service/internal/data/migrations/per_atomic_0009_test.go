// 核准与前版收口必须同成败。不能用新插入的终态绕开审批。
package migrations

import (
	"strings"
	"testing"
)

// TestPER0009PolicyAtomic 拒绝独立收口、单独作废、伪造终态和删除历史。
func TestPER0009PolicyAtomic(t *testing.T) {
	db := orgDB(t)
	checkOK(t, applyPERGuard(t.Context(), db))
	preparePER0009(t, db)
	insertPER0009(t, db, perPolicy0009{id: 11, key: "independent", from: "2028-01-01", state: "REQUESTED"})
	confirmPER0009(t, db, 11)
	insertPER0009(t, db, perPolicy0009{id: 12, key: "independent", from: "2028-02-01", state: "REQUESTED"})
	// 任何单独提交都会留下缺口，逐一核验拒绝码。
	policyCheck9{t, db}.expectState(closePolicy9, "23514", "2028-02-01", 12, 1, 11)
	policyCheck9{t, db}.expectState(perVoid0009, "23514", "VOIDED", "2028-01-20", 1, 11)
	policyCheck9{t, db}.expectState("DELETE FROM hcm_per_policy WHERE tenant_id=$1 AND id=$2", "23514", 1, 11)
	const forge = `INSERT INTO hcm_per_policy(tenant_id,id,kind,policy_key,revision_no,spec,approval_ref,digest,valid_from,state)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`
	policyCheck9{t, db}.expectState(forge, "23514", 1, 19, "NUMBER", "new-rule", 1, `{"prefix":"P"}`, "ref", strings.Repeat("a", 64), "2028-01-01", "CONFIRMED")
}

// closePolicy9 是合法收口和仅提交半笔两个分支的共同语句。
const closePolicy9 = `UPDATE hcm_per_policy SET valid_until=$1,closed_by=$2,version=version+1
 WHERE tenant_id=$3 AND id=$4`
