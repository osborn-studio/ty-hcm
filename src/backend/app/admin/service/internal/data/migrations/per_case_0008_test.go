// 按企业试算时，任何未核快照和历史引用都不提供自动切换许可。
package migrations

import (
	"database/sql"
	"testing"

	"go-wind-admin/app/admin/service/internal/cleanup"
)

// TestPER0008ImmutableSnapshot 非空不可改快照与未迁出资料按来源分别登记缺项。
func TestPER0008ImmutableSnapshot(t *testing.T) {
	db := batchDB(t)
	before := captureTrial8(t, db)
	seedHistoricFiles5(t, db)
	// 原始内容仅作合成负例，不能改写历史或传出诊断值。
	const q = `UPDATE hcm_revision SET snapshot=$1 WHERE tenant_id=$2 AND id=$3`
	checkOK(t, execPER0004(t, db, q, `{"entry":{"Data":"synthetic-private-body"}}`, 1, 1))
	seeded := captureTrial8(t, db)
	checkArchiveTrial8(t, db)
	after := captureTrial8(t, db)
	if len(PERDrift(seeded, after)) != 0 || len(PERDrift(before, seeded)) == 0 {
		t.Fatal("试算改变历史或遗漏来源")
	}
	verifyHistoricFiles5(t, db)
}

// captureTrial8 只记录核准结构与账面，原文不输出。
func captureTrial8(t *testing.T, db *sql.DB) PERInventory {
	t.Helper()
	inv, err := CapturePER(t.Context(), db)
	checkOK(t, err)
	return inv
}

// checkArchiveTrial8 同一只读快照内检查有冲突企业及空企业。
func checkArchiveTrial8(t *testing.T, db *sql.DB) {
	t.Helper()
	tx, err := db.BeginTx(t.Context(), &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	checkOK(t, err)
	defer cleanup.Finish(tx.Rollback)
	gaps, err := archiveGaps8(t.Context(), tx, 1)
	checkOK(t, err)
	// 各来源必须独立计数，不能以一个汇总数字替代。
	if gaps["IMMUTABLE"] != 1 || gaps["ARTIFACT"] != 2 || gaps["ITEM"] != 1 || gaps["SLICE"] != 1 {
		t.Fatalf("遗漏不可改原件或来源映射 %v", gaps)
	}
	other, err := archiveGaps8(t.Context(), tx, 2)
	checkOK(t, err)
	if len(other) != 0 {
		t.Fatal("混入其他企业差异")
	}
}
