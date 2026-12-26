// 政策版本及期间增量在切换前保持只增列和反查索引。
package migrations

import (
	"strings"
	"testing"
)

// TestPER0006CompatibilityKeys 保留席位原键；只有待核同键政策需新增条件唯一。
func TestPER0006CompatibilityKeys(t *testing.T) {
	got := actualKeys5(t)
	// 兼容期不得提前更换席位键。
	if !got["seat/!tenant_id,revision_id,segment_no"] || got["seat/!tenant_id,revision_id,segment_no,slice_no"] {
		t.Fatal("兼容期不得切换席位唯一键")
	}
	// 企业下的每个显式关联都应能反查。
	for table, fields := range map[string]string{
		"policy": "closed_by maker_binding_id checker_binding_id",
		"seat":   "superseded_by", "segment": "department_id supervisor_id exempt_ref",
		"identifier": "kind,namespace,value_key",
	} {
		checkPeriodKeys6(t, got, table+"/tenant_id,", fields)
	}
	checkRequested6(t, got)
}

// checkRequested6 要求真实的待核条件，历史版本不得被唯一谓词误伤。
func checkRequested6(t *testing.T, got map[string]bool) {
	t.Helper()
	// 同键唯一仅限待核政策。
	if !got["policy/!tenant_id,kind,policy_key?state::text_=_'requested'::text"] {
		t.Fatal("缺少同类同键待核唯一索引")
	}
}

// checkPeriodKeys6 只接受真实普通索引，条件索引不能替代全部历史的反查路径。
func checkPeriodKeys6(t *testing.T, got map[string]bool, prefix, fields string) {
	t.Helper()
	// 单列与复合列序均须准确匹配。
	for _, column := range strings.Fields(fields) {
		key := prefix + column
		// 有缺项时继续核对剩余列。
		if !got[key] {
			t.Error("缺少或不匹配的历史反查", key)
		}
	}
}
