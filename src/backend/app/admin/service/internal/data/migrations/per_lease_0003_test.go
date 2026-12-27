// 各代兼容目录只能统计已经安装的任务表。未核实的过期租约也不算已停写。
package migrations

import (
	"database/sql"
	"testing"
)

// recognitionLease3 使用真实原件关联，不依赖导入导出批次。
const recognitionLease3 = `INSERT INTO hcm_per_secret(id,tenant_id,uid,item,person_id,object_key,key_version,digest)
 VALUES(91,1,'uid-91','ASSET',11,'private-91',1,repeat('a',64));
 INSERT INTO hcm_per_asset(id,tenant_id,secret_id,category,seq,edition,field_set,size_bytes,first_at)
 VALUES(90,1,91,'ID',1,1,'{"version":1}',64,now());
 INSERT INTO hcm_per_recognition(id,tenant_id,asset_id,field_code,engine_version,basis_digest,state,lease_until)
 VALUES(89,1,90,'ID','v1',repeat('b',64),'PROCESSING',now()+interval '1 hour')`

// requireLeaseCount3 即使恢复副本和冻结快照逐字一致，只要尚有租约就不得通过。
func requireLeaseCount3(t *testing.T, db *sql.DB, want int64) {
	t.Helper()
	inv := captureTrial8(t, db)
	if len(inv.Tenants) != 2 || inv.Tenants[0].Tenant != 1 || inv.Tenants[1].Leases != 0 {
		t.Fatal("租约盘点跨企业")
	}
	if got := inv.Tenants[0].Leases; got != want {
		t.Errorf("实有未清租约 %d，盘点得到 %d", want, got)
	}
	p := PERPermit{Before: inv, Restored: inv}
	if p.matches(p.Restored) != (want == 0) {
		t.Error("未按未清租约拒绝相同副本")
	}
}

// TestPER0003RecognitionLease 0005 已有识别但尚无投递表，过期未结仍然计入。
func TestPER0003RecognitionLease(t *testing.T) {
	db := priorPeriod6(t)
	requireLeaseCount3(t, db, 0)
	mustExec(t, db, recognitionLease3)
	requireLeaseCount3(t, db, 1)
	mustExec(t, db, `UPDATE hcm_per_recognition SET lease_until=now()-interval '1 day' WHERE id=89`)
	requireLeaseCount3(t, db, 1)
	mustExec(t, db, `UPDATE hcm_per_recognition SET state='FAILED',lease_until=NULL WHERE id=89`)
	requireLeaseCount3(t, db, 0)
}

// TestPER0003DeliveryLease 独立领取投递和三类同时未清时，盘点不漏项也不重复计数。
func TestPER0003DeliveryLease(t *testing.T) {
	db := batchDB(t)
	row := firstWork7()
	row[10], row[12] = "PENDING", nil
	checkOK(t, execPER0004(t, db, followup7, workItem7(71, 1, nil, 91)...))
	checkOK(t, execPER0004(t, db, workInsert7, row...))
	checkOK(t, execPER0004(t, db, delivery7, deliveryRow7(81, "PF7.71", 71, nil)...))
	requireLeaseCount3(t, db, 0)
	// 超时待核也须停止切换。另有独立的识别和批次租约时取三者之和。
	mustExec(t, db, `UPDATE hcm_per_delivery SET state='SENDING',attempt=1,lease_until=now()-interval '1 hour' WHERE id=81`)
	requireLeaseCount3(t, db, 1)
	mustExec(t, db, recognitionLease3)
	mustExec(t, db, `UPDATE hcm_per_batch SET state='PROCESSING',lease_until=now()+interval '1 hour',version=2 WHERE id=71`)
	requireLeaseCount3(t, db, 3)
}
