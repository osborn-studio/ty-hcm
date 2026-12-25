// 按企业核对升级前账实和恢复副本，仅使用随机隔离模式及合成样本。
package migrations

import (
	"reflect"
	"testing"
)

// TestPER0003TenantSnapshot 同号跨企业独立盘点，原地更新也不能冒充已核快照。
func TestPER0003TenantSnapshot(t *testing.T) {
	db := perPeople(t)
	before, err := CapturePER(t.Context(), db)
	checkOK(t, err)
	if len(before.Tenants) != 2 || before.Tenants[0].People != 2 || before.Tenants[1].People != 1 {
		t.Fatal("企业盘点串账或人数遗漏")
	}
	for i, row := range before.Tenants {
		if row.Tenant != int64(i+1) || row.Fingerprint != before.Fingerprint || row.Watermark != int64(12+i*9) || len(row.Digest) != 64 {
			t.Fatal("结构、事实摘要或人员水位不符")
		}
	}
	checkPERDrift(t, before)
}

// checkPERDrift 清单必须精确定位新增、缺失或值差异所在的企业。
func checkPERDrift(t *testing.T, before PERInventory) {
	t.Helper()
	copyOf := before
	copyOf.Tenants = append([]PERTenantInventory{}, before.Tenants...)
	if len(PERDrift(before, copyOf)) != 0 {
		t.Fatal("同版账实不应有差异")
	}
	// 只改变一个企业，确保差异定位不波及其余企业。
	copyOf.Tenants[0].Digest = before.Tenants[1].Digest
	if !reflect.DeepEqual(PERDrift(before, copyOf), []int64{1}) {
		t.Fatal("未识别单企业账实差")
	}
	copyOf.Tenants = copyOf.Tenants[:1]
	if !reflect.DeepEqual(PERDrift(copyOf, before), []int64{1, 2}) || !reflect.DeepEqual(PERDrift(before, copyOf), []int64{1, 2}) {
		t.Fatal("新增或缺失企业未被拦截")
	}
}

// TestPER0003ActualLease 验证在途与过期未核的租约均不可被清单覆盖。
func TestPER0003ActualLease(t *testing.T) {
	db := batchDB(t)
	before, err := CapturePER(t.Context(), db)
	checkOK(t, err)
	mustExec(t, db, "UPDATE hcm_per_batch SET state='PROCESSING',lease_until=now()+interval '1 hour',version=2 WHERE id=71")
	now, err := CapturePER(t.Context(), db)
	checkOK(t, err)
	if now.Tenants[0].Leases != 1 || before.Tenants[0].Leases != 0 || now.Fingerprint != before.Fingerprint || now.Tenants[0].Digest == before.Tenants[0].Digest {
		t.Fatal("实际租约变化必须独立于结构指纹并改变企业事实摘要")
	}
}
